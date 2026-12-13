/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	sshc "github.com/MottainaiCI/ssh-compose/pkg/executor"
	sshc_core "github.com/MottainaiCI/ssh-compose/pkg/executor/core"
	sshc_log "github.com/MottainaiCI/ssh-compose/pkg/logger"
	sshc_specs "github.com/MottainaiCI/ssh-compose/pkg/specs"

	viper "github.com/spf13/viper"
	"golang.org/x/crypto/ssh"
)

const (
	// Directory (relative to the task directory on the remote) with the
	// secret files of the task.
	sshSecretsDirName = ".mottainai-secrets"
	// File with the process group of the task script on the remote.
	sshPidFileName = ".mottainai-task.pid"
	// Max time waited for the end of the remote command after the stop.
	sshStopTimeout = 15 * time.Second
)

var (
	sshcLoggerOnce sync.Once
	envNameRegex   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	taskIDRegex    = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// SshExecutor executes the tasks on a remote host over SSH through the
// ssh-compose library. The remotes (address, credentials, tunnel chain)
// are defined in the ssh-compose config.yml of the agent; the task selects
// the remote with the field remote.
//
// The files of the task (source, artefacts, decrypted storages and secret
// files) are copied over SFTP under <ssh_build_path>/<task id> (mode 0700)
// and removed at the end of the task. The script and its environment (the
// secrets included) are sent on the stdin of the remote shell: they never
// appear in the command line of the remote processes.
type SshExecutor struct {
	*TaskExecutor
	Executor   *sshc.SshCExecutor
	RemoteName string
	RemoteRoot string

	// Serializes the output of stdout and stderr of the remote command.
	outputMu sync.Mutex
}

// Write adds the output of the remote command to the task output.
func (s *SshExecutor) Write(p []byte) (int, error) {
	s.outputMu.Lock()
	defer s.outputMu.Unlock()
	return s.TaskExecutor.Write(p)
}

func NewSshExecutor(config *setting.Config) *SshExecutor {
	return &SshExecutor{
		TaskExecutor: &TaskExecutor{
			Context: NewExecutorContext(),
			Config:  config,
		},
	}
}

func (e *SshExecutor) Prune() {}

// initSshComposeLogger sets the default logger of ssh-compose (used by the
// library on connection setup).
func initSshComposeLogger() {
	sshcLoggerOnce.Do(func() {
		cfg := sshc_specs.NewSshComposeConfig(viper.New())
		cfg.GetLogging().Color = false
		cfg.GetLogging().EnableEmoji = false
		cfg.GetLogging().Level = "warning"
		sshc_log.NewSshCLogger(cfg).SetAsDefault()
	})
}

// loadSshRemotes reads the remotes of the agent (ssh-compose format, also
// encrypted with ssh_config_key).
func loadSshRemotes(agent *setting.AgentConfig) (*sshc_specs.RemotesConfig, error) {
	file := filepath.Join(agent.SshConfigDir, "config.yml")
	if _, err := os.Stat(file); err != nil {
		return nil, fmt.Errorf("ssh-compose remotes file %s not available: %w", file, err)
	}
	cfg := sshc_specs.NewSshComposeConfig(viper.New())
	cfg.GetSecurity().Key = agent.SshConfigKey
	rc, err := sshc_specs.RemotesConfigFromFile(file, cfg)
	if err != nil {
		return nil, fmt.Errorf("error on load ssh-compose remotes %s: %w", file, err)
	}
	return rc, nil
}

// resolveSshRemote returns the remote of the task: the task field remote,
// the default remote of the agent or the default remote of the config.
func resolveSshRemote(rc *sshc_specs.RemotesConfig, remote, agentDefault string) (string, *sshc_specs.Remote, error) {
	name := remote
	if name == "" {
		name = agentDefault
	}
	if name == "" {
		name = rc.GetDefault()
	}
	if name == "" {
		return "", nil, errors.New("no ssh remote defined for the task (field remote) and no default remote")
	}
	if !rc.HasRemote(name) {
		return "", nil, fmt.Errorf("ssh remote %s not defined on the agent", name)
	}
	r := rc.GetRemote(name)
	if r.GetCiscoDevice() {
		return "", nil, fmt.Errorf("ssh remote %s is a Cisco device: not supported for the tasks", name)
	}
	return name, r, nil
}

// sshRemoteTaskDir returns the directory of the task on the remote.
func sshRemoteTaskDir(base, taskID string) (string, error) {
	base = path.Clean(base)
	if !path.IsAbs(base) || base == "/" {
		return "", fmt.Errorf("invalid task path %q (ssh_build_path or option %s of the remote): it must be an absolute path different from /",
			base, SshRemoteTPathOption)
	}
	if !taskIDRegex.MatchString(taskID) || taskID == "." || taskID == ".." {
		return "", fmt.Errorf("invalid task id %q", taskID)
	}
	return path.Join(base, taskID), nil
}

// SshRemoteTPathOption is the option of a remote of the ssh-compose
// config with the directory of the tasks on the remote: it has the
// priority over agent.ssh_build_path (e.g. remotes with different users
// or disks).
const SshRemoteTPathOption = "mottainai_remote_tpath"

// sshRemoteBase returns the directory of the tasks on the remote: the
// option mottainai_remote_tpath of the remote or ssh_build_path.
func sshRemoteBase(r *sshc_specs.Remote, agentDefault string) string {
	if r != nil {
		if v := strings.TrimSpace(r.GetOption(SshRemoteTPathOption)); v != "" {
			return v
		}
	}
	return agentDefault
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// buildSshScript returns the script sent on the stdin of the remote shell:
// it saves the process group (used to stop the task), moves to the work
// directory, exports the environment and replaces itself with the command
// of the task.
func buildSshScript(workdir, pidFile string, env map[string]string, command []string) (string, []string) {
	var b strings.Builder
	var skipped []string

	b.WriteString("pg=$(ps -o pgid= -p $$ 2>/dev/null | tr -d ' ')\n")
	b.WriteString("echo \"$$ ${pg:-0}\" > " + shellQuote(pidFile) + "\n")
	b.WriteString("cd " + shellQuote(workdir) + " || exit 1\n")

	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !envNameRegex.MatchString(k) {
			skipped = append(skipped, k)
			continue
		}
		b.WriteString("export " + k + "=" + shellQuote(env[k]) + "\n")
	}

	quoted := make([]string, len(command))
	for i, c := range command {
		quoted[i] = shellQuote(c)
	}
	b.WriteString("exec " + strings.Join(quoted, " ") + "\n")
	return b.String(), skipped
}

// sshKillScript returns the command that stops the task on the remote.
// The pid file contains the pid of the task command and its process
// group: the whole group is killed only when the command is the leader of
// its group (sshd starts every session with setsid), otherwise only the
// command and its children are killed.
func sshKillScript(pidFile string) string {
	f := shellQuote(pidFile)
	return "read p g < " + f + " 2>/dev/null || exit 0; " +
		"case \"$p\" in ''|*[!0-9]*) exit 0;; esac; " +
		"k() { if [ \"$p\" = \"$g\" ]; then kill -$1 -- -\"$p\" 2>/dev/null; " +
		"else pkill -$1 -P \"$p\" 2>/dev/null; kill -$1 \"$p\" 2>/dev/null; fi; }; " +
		"k TERM; sleep 3; k KILL; true"
}

// sshExitStatus converts the result of the remote command.
func sshExitStatus(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exitErr *ssh.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitStatus(), nil
	}
	return 1, fmt.Errorf("Execution Interrupted: %w", err)
}

func (s *SshExecutor) Setup(docID string) error {
	// NOTE: the errors of the setup (e.g. secrets not available) stop
	// the task.
	if err := s.TaskExecutor.Setup(docID); err != nil {
		return err
	}
	initSshComposeLogger()
	// Check the remotes configuration before the start of the task.
	if _, err := loadSshRemotes(s.Config.GetAgent()); err != nil {
		return err
	}
	return nil
}

// connect opens the SSH and SFTP connections with the remote of the task.
func (s *SshExecutor) connect(task *tasks.Task) error {
	agent := s.Config.GetAgent()
	rc, err := loadSshRemotes(agent)
	if err != nil {
		return err
	}
	name, remote, err := resolveSshRemote(rc, task.Remote, agent.SshDefaultRemote)
	if err != nil {
		return err
	}
	// Directory of the task on the remote (validated before connecting).
	if s.RemoteRoot, err = sshRemoteTaskDir(sshRemoteBase(remote, agent.SshBuildPath), task.ID); err != nil {
		return err
	}
	ex, err := sshc.NewSshCExecutorFromRemote(name, remote)
	if err != nil {
		return fmt.Errorf("error on setup ssh remote %s: %w", name, err)
	}
	ex.ShowCmdsOutput = false
	ex.RuntimeCmdsOutput = false
	ex.SetEmitter(s)

	s.Report(fmt.Sprintf(">> Connecting to ssh remote %s (%s:%d)...", name, remote.GetHost(), remote.GetPort()))
	if err := ex.Setup(); err != nil {
		ex.Close()
		return fmt.Errorf("error on connect to ssh remote %s: %w", name, err)
	}
	if err := ex.SetupSftp(); err != nil {
		ex.Close()
		return fmt.Errorf("error on setup sftp with ssh remote %s: %w", name, err)
	}
	s.Executor = ex
	s.RemoteName = name
	return nil
}

func (s *SshExecutor) remoteSecretsDir() string {
	return path.Join(s.RemoteRoot, sshSecretsDirName)
}

func (s *SshExecutor) remotePidFile() string {
	return path.Join(s.RemoteRoot, sshPidFileName)
}

// removeRemoteSecrets removes the secret files from the remote.
func (s *SshExecutor) removeRemoteSecrets() {
	if s.Context.SecretsDir == "" || s.Executor == nil || s.Executor.SftpClient == nil {
		return
	}
	if err := s.Executor.SftpClient.RemoveAll(s.remoteSecretsDir()); err != nil {
		s.Report("Warn: error on remove secret files from the remote: " + err.Error())
	}
}

// cleanupRemote removes the directory of the task from the remote.
func (s *SshExecutor) cleanupRemote() {
	if s.Executor == nil || s.Executor.SftpClient == nil || s.RemoteRoot == "" {
		return
	}
	s.removeRemoteSecrets()
	if s.Config.GetAgent().SshKeepWorkdir {
		s.Report("Keeping the task directory " + s.RemoteRoot + " on the remote " + s.RemoteName)
		return
	}
	if err := s.Executor.SftpClient.RemoveAll(s.RemoteRoot); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.Report("Warn: error on remove " + s.RemoteRoot + " from the remote: " + err.Error())
	}
}

// pushTaskFiles copies source, artefacts, storages and secret files of
// the task on the remote.
func (s *SshExecutor) pushTaskFiles(mapping ArtefactMapping) error {
	c := s.Executor.SftpClient

	// Clean leftovers of a previous execution of the same task.
	if err := c.RemoveAll(s.RemoteRoot); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("error on clean %s: %w", s.RemoteRoot, err)
	}
	if err := c.MkdirAll(s.RemoteRoot); err != nil {
		return fmt.Errorf("error on create %s: %w", s.RemoteRoot, err)
	}
	// The decrypted storages and the secrets are inside: only the user
	// of the remote can read them.
	if err := c.Chmod(s.RemoteRoot, 0700); err != nil {
		return fmt.Errorf("error on chmod %s: %w", s.RemoteRoot, err)
	}

	localWorkDir := s.Context.BuildDir
	if len(s.Context.SourceDir) > 0 {
		localWorkDir = s.Context.SourceDir
	}
	if err := sshPushDir(s.Executor, s.RemoteName, localWorkDir, s.RemoteRoot, nil, s); err != nil {
		return fmt.Errorf("error on push the work directory: %w", err)
	}
	if err := sshPushDir(s.Executor, s.RemoteName, s.Context.ArtefactDir, mapping.ArtefactPath, nil, s); err != nil {
		return fmt.Errorf("error on push the artefacts: %w", err)
	}

	// Decrypt the storages just before pushing them on the remote and
	// remove the plain files from the host after the push.
	encrypted := s.Context.StorageKey != nil
	if err := s.InjectStorage(s.Context.StorageDir); err != nil {
		return err
	}
	err := sshPushDir(s.Executor, s.RemoteName, s.Context.StorageDir, mapping.StoragePath, nil, s)
	if encrypted {
		os.RemoveAll(s.Context.StorageDir)
		os.MkdirAll(s.Context.StorageDir, os.ModePerm)
	}
	if err != nil {
		return fmt.Errorf("error on push the storages: %w", err)
	}

	if s.Context.SecretsDir != "" {
		perms := &sftpPerms{Dir: 0700, File: 0600}
		if err := sshPushDir(s.Executor, s.RemoteName, s.Context.SecretsDir, s.remoteSecretsDir(), perms, s); err != nil {
			return errors.New("error on push secret files: " + err.Error())
		}
	}
	return nil
}

// startCommand starts the script of the task on the remote.
func (s *SshExecutor) startCommand(task *tasks.Task, workdir string) (*ssh.Session, error) {
	instruction := NewInstructionFromTaskWithDebug(*task, "pwd && ls -liah && ")
	instruction.SetTaskEnvVariables(task, s.Context)
	// Env secrets only in the environment of the script (sent on stdin).
	s.InjectSecretsEnv(instruction)
	env := instruction.EnvironmentMap()
	if s.Context.SecretsDir != "" {
		env[SecretsDirEnv] = s.remoteSecretsDir()
	}
	instruction.Report(s)

	script, skipped := buildSshScript(workdir, s.remotePidFile(), env,
		instruction.ExecutionCommandList())
	for _, k := range skipped {
		s.Report("Warn: skipping invalid environment variable " + k)
	}

	sess, err := s.Executor.Client.NewSession()
	if err != nil {
		return nil, err
	}
	sess.Stdin = strings.NewReader(script)
	sess.Stdout = s
	sess.Stderr = s

	shell := s.Config.GetAgent().SshShell
	if shell == "" {
		shell = "/bin/sh"
	}
	if err := sess.Start(shell + " -s"); err != nil {
		sess.Close()
		return nil, err
	}
	return sess, nil
}

// stopCommand stops the process group of the task on the remote.
func (s *SshExecutor) stopCommand(sess *ssh.Session, done <-chan error) {
	if k, err := s.Executor.Client.NewSession(); err == nil {
		if err := k.Run(sshKillScript(s.remotePidFile())); err != nil {
			s.Report("Warn: error on stop the remote command: " + err.Error())
		}
		k.Close()
	} else {
		s.Report("Warn: error on open the session to stop the remote command: " + err.Error())
	}
	sess.Close()
	select {
	case <-done:
	case <-time.After(sshStopTimeout):
		s.Report("Warn: the remote command doesn't exit after the stop")
	}
}

func (s *SshExecutor) Play(docID string) (int, error) {
	task, err := tasks.FetchTask(s.MottainaiClient, docID)
	if err != nil {
		return 1, err
	}

	if err := s.connect(&task); err != nil {
		s.Report(err.Error())
		return 1, err
	}
	defer func() {
		s.Executor.Close()
		s.Executor = nil
	}()

	// Paths of the task on the remote: the same layout of the containers
	// with the task directory as root.
	remoteCtx := *s.Context
	remoteCtx.RootTaskDir = s.RemoteRoot
	mapping := remoteCtx.ResolveArtefacts(ArtefactMapping{
		ArtefactPath: task.ArtefactPath,
		StoragePath:  task.StoragePath,
	})
	s.Context.TargetArtefactDir = remoteCtx.TargetArtefactDir
	s.Context.TargetStorageDir = remoteCtx.TargetStorageDir
	workdir := remoteCtx.ContainerPath("")

	s.Context.Report(s)
	s.Report("Remote " + s.RemoteName + " task directory: " + s.RemoteRoot)

	if err := s.DownloadArtefacts(s.Context.ArtefactDir, s.Context.StorageDir); err != nil {
		return 1, err
	}
	s.Report("Completed phase of artefacts download!")

	defer s.cleanupRemote()
	if err := s.pushTaskFiles(mapping); err != nil {
		s.Report("Error on initialize the remote: " + err.Error())
		return 1, err
	}

	sess, err := s.startCommand(&task, workdir)
	if err != nil {
		s.Report("Error on start the remote command: " + err.Error())
		return 1, err
	}
	done := make(chan error, 1)
	go func() { done <- sess.Wait() }()

	return s.Handle(sess, done, mapping)
}

// Handle waits for the end of the remote command (or the stop/timeout of
// the task) and uploads the artefacts.
func (s *SshExecutor) Handle(sess *ssh.Session, done chan error, mapping ArtefactMapping) (int, error) {
	starttime := time.Now()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	var result int
	var execErr error
	var task tasks.Task
	var err error

WAIT:
	for {
		select {
		case werr := <-done:
			result, execErr = sshExitStatus(werr)
			break WAIT
		case <-ticker.C:
			task, err = tasks.FetchTask(s.MottainaiClient, s.Context.DocID)
			if err != nil {
				s.Report("Warn: error on fetch the task: " + err.Error())
				continue
			}
			timedout := task.TimeOut != 0 && time.Since(starttime).Seconds() > task.TimeOut
			if task.IsStopped() || timedout {
				s.stopCommand(sess, done)
				return s.HandleTaskStop(timedout)
			}
		}
	}
	sess.Close()

	if execErr != nil {
		s.Report(fmt.Sprintf("========> %s\n", execErr.Error()))
	} else {
		s.Report(fmt.Sprintf("========> Execution Exit with value (%d)\n", result))
	}
	s.removeRemoteSecrets()

	if task.ID == "" {
		if task, err = tasks.FetchTask(s.MottainaiClient, s.Context.DocID); err != nil {
			return 1, err
		}
	}

	if (result != 0 && task.PushOnFailure()) || result == 0 {
		if err := os.RemoveAll(s.Context.ArtefactDir); err != nil {
			s.Report("Warn: (cleanup failed on " + s.Context.ArtefactDir + ") : " + err.Error())
		}
		if err := os.MkdirAll(s.Context.ArtefactDir, os.ModePerm); err != nil {
			return 1, err
		}
		if err := sshPullDir(s.Executor, s.RemoteName, mapping.ArtefactPath, s.Context.ArtefactDir, s); err != nil {
			return 1, err
		}
		s.Report("Upload of artifacts starts")
		if err := s.UploadArtefacts(s.Context.ArtefactDir); err != nil {
			return 1, err
		}
		s.Report("Upload of artifacts terminated")
	}

	return result, execErr
}

// Implementation of the ssh-compose emitter: the messages of the library
// are added to the task output (debug messages are ignored).

func (s *SshExecutor) Emits(sshc_core.SshCExecutorEvent, map[string]interface{}) {}
func (s *SshExecutor) DebugLog(bool, ...interface{})                             {}
func (s *SshExecutor) InfoLog(_ bool, args ...interface{})                       { s.Report(fmt.Sprint(args...)) }
func (s *SshExecutor) WarnLog(_ bool, args ...interface{}) {
	s.Report("Warn: " + fmt.Sprint(args...))
}
func (s *SshExecutor) ErrorLog(_ bool, args ...interface{}) {
	s.Report("Error: " + fmt.Sprint(args...))
}

// AgentRemotes returns the remotes of the ssh-compose configuration of
// the agent sent to the server at the registration (without the
// credentials). The Cisco devices aren't usable by the tasks.
func AgentRemotes(agent *setting.AgentConfig) ([]nodes.Remote, error) {
	rc, err := loadSshRemotes(agent)
	if err != nil {
		return nil, err
	}
	def := agent.SshDefaultRemote
	if def == "" {
		def = rc.GetDefault()
	}
	names := []string{}
	for name := range rc.Remotes {
		names = append(names, name)
	}
	sort.Strings(names)
	ans := []nodes.Remote{}
	for _, name := range names {
		r := rc.GetRemote(name)
		if r == nil || r.GetCiscoDevice() {
			continue
		}
		nr := nodes.Remote{Name: name, Host: r.GetHost(), Port: r.GetPort(), User: r.GetUser(),
			AuthMethod: r.GetAuthMethod(), Default: name == def,
			TPath: sshRemoteBase(r, agent.SshBuildPath)}
		for _, hop := range r.GetChain() {
			nr.Chain = append(nr.Chain, fmt.Sprintf("%s:%d", hop.GetHost(), hop.GetPort()))
		}
		ans = append(ans, nr)
	}
	return ans, nil
}
