/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	sshc_specs "github.com/MottainaiCI/ssh-compose/pkg/specs"
)

const (
	// Default image of the ssh-compose tasks.
	SshComposeDefaultImage = "quay.io/mottainaici/ssh-compose:latest"
	// Default config file of ssh-compose (relative to the task directory).
	sshComposeDefaultConfig = ".ssh-compose.yml"
)

// SshComposeExecutor executes the IaC actions of ssh-compose (task type
// ssh-compose) on the environments of the repository checked out by the
// setup: the ssh-compose CLI runs in a container of the ssh-compose image
// (task image) with the checkout mounted and the remotes of the agent
// (agent.ssh_config_dir, decrypted by ssh-compose with
// agent.ssh_config_key) mounted read-only: the endpoints of the nodes are
// the remotes of the agent. The remote of the task (field remote,
// property remote, agent.ssh_default_remote, default-remote of the file)
// is checked and passed to the templates as render env "remote".
type SshComposeExecutor struct {
	*DockerExecutor
}

func NewSshComposeExecutor(c *setting.Config) *SshComposeExecutor {
	return &SshComposeExecutor{NewDockerExecutor(c)}
}

// sshComposeArgs returns the arguments of ssh-compose for the action.
//
//	apply:    apply <project> [--enable-group g]... [--vars-file f] [--render-env remote=<r>]
//	validate: validate [--render-env remote=<r>]
func sshComposeArgs(action string, o *composeOptions) ([]string, error) {
	var args []string
	switch action {
	case "apply":
		if err := o.needProject(action); err != nil {
			return nil, err
		}
		args = append([]string{"apply", o.Project}, o.groupArgs()...)
		if o.VarsFile != "" {
			args = append(args, "--vars-file", o.VarsFile)
		}
	case "validate":
		args = []string{"validate"}
	default:
		return nil, fmt.Errorf("action %q not supported by ssh-compose", action)
	}
	return append(args, sshComposeCommonArgs(o)...), nil
}

func sshComposeCommonArgs(o *composeOptions) []string {
	args := []string{"-c", o.Config}
	if o.Remote != "" {
		args = append(args, "--render-env", "remote="+o.Remote)
	}
	return args
}

// sshRemoteKeyFiles returns the private key files (absolute paths) of the
// remotes and of their tunnel chains: they are mounted read-only in the
// container at the same path.
func sshRemoteKeyFiles(rc *sshc_specs.RemotesConfig) []string {
	set := map[string]bool{}
	add := func(f string) {
		if f != "" && filepath.IsAbs(f) {
			set[filepath.Clean(f)] = true
		}
	}
	for _, r := range rc.Remotes {
		if r == nil {
			continue
		}
		add(r.GetPrivateKeyFile())
		for _, hop := range r.GetChain() {
			add(hop.GetPrivateKeyFile())
		}
	}
	ans := []string{}
	for f := range set {
		ans = append(ans, f)
	}
	sort.Strings(ans)
	return ans
}

// prepareSshCompose loads the remotes of the agent, resolves the remote of
// the task and returns binds and env of the containers.
func (e *SshComposeExecutor) prepareSshCompose(task *tasks.Task, o *composeOptions, action string) ([]string, map[string]string, error) {
	agent := e.Config.GetAgent()
	env := composeEnv("SSH_COMPOSE", o)
	if o.VarsFile != "" && action != "apply" {
		e.Report("Warn: the environment file " + o.VarsFile + " is used only by apply")
	}

	rc, err := loadSshRemotes(agent)
	if err != nil {
		if action == "validate" {
			// The validation doesn't connect to the remotes.
			e.Report("Warn: " + err.Error())
			return nil, env, nil
		}
		return nil, nil, err
	}

	name := task.Remote
	if name == "" {
		name = task.Property("remote")
	}
	if name == "" {
		name = agent.SshDefaultRemote
	}
	if name == "" {
		name = rc.GetDefault()
	}
	if name != "" {
		if name, _, err = resolveSshRemote(rc, name, ""); err != nil {
			return nil, nil, err
		}
		o.Remote = name
		env["MOTTAINAI_SSH_REMOTE"] = name
		e.Report("ssh-compose remote of the task: " + name)
	}

	dir := filepath.Clean(agent.SshConfigDir)
	if !filepath.IsAbs(dir) {
		if dir, err = filepath.Abs(dir); err != nil {
			return nil, nil, err
		}
	}
	binds := []string{dir + ":" + dir + ":ro"}
	for _, f := range sshRemoteKeyFiles(rc) {
		if _, err := os.Stat(f); err != nil {
			e.Report("Warn: private key file " + f + " of the remotes not available")
			continue
		}
		binds = append(binds, f+":"+f+":ro")
	}
	// ssh-compose reads the remotes from remotes_confdir (also when the
	// repository config defines it) or from $SSHC_CONF.
	env["SSHC_CONF"] = dir
	env["SSH_COMPOSE_GENERAL__REMOTES_CONFDIR"] = dir
	if agent.SshConfigKey != "" {
		// Key of the encrypted remotes file: only in the env of the
		// container (never in the command line or in the task output).
		env["SSH_COMPOSE_SECURITY__KEY"] = agent.SshConfigKey
	}
	return binds, env, nil
}

func (e *SshComposeExecutor) Setup(docID string) error {
	if err := e.DockerExecutor.Setup(docID); err != nil {
		return err
	}
	initSshComposeLogger()
	return nil
}

func (e *SshComposeExecutor) Play(docID string) (int, error) {
	return e.runCompose(docID, composeSpec{
		Tool:          repository.ToolSshCompose,
		Binary:        "ssh-compose",
		DefaultImage:  SshComposeDefaultImage,
		DefaultConfig: sshComposeDefaultConfig,
		NodeType:      "ssh-node",
		Prepare:       e.prepareSshCompose,
		Args:          sshComposeArgs,
		GroupArgs: func(o *composeOptions) []string {
			return append([]string{"group", "list", o.Project, "--json"}, sshComposeCommonArgs(o)...)
		},
	})
}
