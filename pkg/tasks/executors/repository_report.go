/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

// Shared helpers of the IaC executors of the repositories (opentofu,
// lxd-compose, ssh-compose):
//
//   - repoReporter registers events, reports and state of the workflow on
//     the repository of the task (no-op for the tasks without repository);
//   - iacSession runs the steps of the tool, every step in a container of
//     the tool image with the checkout of the repository mounted, so the
//     tool CLI is never executed on the agent host and the images don't
//     need a shell. The stdout of the steps is captured: the JSON outputs
//     (that may contain sensitive values) are never written in the task
//     output.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/MottainaiCI/mottainai-server/pkg/client"
	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	docker "github.com/fsouza/go-dockerclient"
	git "github.com/go-git/go-git/v5"
)

const (
	// Max size of the content of the reports sent to the server (the
	// margin is for the JSON envelope).
	iacMaxReport = repository.MaxReportSize - (64 << 10)
	// Max size of the stdout captured from a step (JSON state/plan).
	iacMaxCapture = 64 << 20
	// Placeholder of the sensitive values.
	iacRedacted = "(sensitive)"
)

var iacVarNameRegex = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// ---------------------------------------------------------------------
// Reporter
// ---------------------------------------------------------------------

// repoReporter sends events, reports and state of the workflow of the
// task to the repository. The errors are written in the task output but
// never fail the task: the server marks the state at the end of the task
// anyway.
type repoReporter struct {
	repoID string
	taskID string
	tool   string
	action string
	// send performs the API call (kind: event, report, state).
	send func(kind string, body map[string]interface{}) error
	log  func(string)
	mask func(string) string
}

func newRepoReporter(e *TaskExecutor, task *tasks.Task, tool string) *repoReporter {
	c := e.MottainaiClient
	return &repoReporter{
		repoID: task.RepositoryID,
		taskID: task.ID,
		tool:   tool,
		action: task.Action,
		send: func(kind string, body map[string]interface{}) error {
			switch kind {
			case "event":
				return client.RepositoryAddEvent(c, task.RepositoryID, task.ID, body)
			case "report":
				return client.RepositoryAddReport(c, task.RepositoryID, task.ID, body)
			default:
				return client.RepositorySetState(c, task.RepositoryID, task.ID, body)
			}
		},
		log:  func(s string) { e.Report(s) },
		mask: e.MaskOutput,
	}
}

func (r *repoReporter) enabled() bool { return r != nil && r.repoID != "" }

func (r *repoReporter) call(kind string, body map[string]interface{}) {
	if !r.enabled() {
		return
	}
	if err := r.send(kind, body); err != nil {
		r.log(fmt.Sprintf("Warn: error on register the %s on the repository: %s", kind, err.Error()))
	}
}

// Event records an event (repository.Event* types) of the action.
func (r *repoReporter) Event(typ, msg string, data map[string]interface{}) {
	body := map[string]interface{}{"type": typ, "action": r.action, "message": r.maskStr(msg)}
	if len(data) > 0 {
		body["data"] = data
	}
	r.call("event", body)
}

// Report stores the report of the action (format text or json). The
// content is masked and truncated to the max size of the reports.
func (r *repoReporter) Report(format string, summary map[string]int, content string) {
	body := map[string]interface{}{
		"action":  r.action,
		"format":  format,
		"content": truncateReport(r.maskStr(content), iacMaxReport),
	}
	if len(summary) > 0 {
		body["summary"] = summary
	}
	r.call("report", body)
}

// Fail registers the failure of the action (event and state) before the
// execution of the tool and returns the result of Play.
func (r *repoReporter) Fail(e *TaskExecutor, msg string, err error) (int, error) {
	msg = msg + ": " + err.Error()
	e.Report("Error: " + msg)
	r.Event(repository.EventFailed, msg, nil)
	r.State(iacState{Status: repository.StateFailed, Commit: checkoutCommit(e.Context.SourceDir)})
	return 1, err
}

// iacState is the state of the workflow sent at the end of the action.
type iacState struct {
	Status    string
	Commit    string
	Outputs   map[string]interface{}
	Resources []repository.Resource
	Summary   map[string]int
}

// State updates the state of the workflow.
func (r *repoReporter) State(st iacState) {
	body := map[string]interface{}{"action": r.action, "status": st.Status}
	if st.Commit != "" {
		body["commit"] = st.Commit
	}
	if st.Outputs != nil {
		body["outputs"] = maskValues(st.Outputs, r.maskStr)
	}
	if st.Resources != nil {
		body["resources"] = st.Resources
	}
	if len(st.Summary) > 0 {
		body["summary"] = st.Summary
	}
	r.call("state", body)
}

func (r *repoReporter) maskStr(s string) string {
	if r.mask == nil {
		return s
	}
	return r.mask(s)
}

// maskValues masks the secret values in the strings of a JSON value.
func maskValues(v map[string]interface{}, mask func(string) string) map[string]interface{} {
	var walk func(interface{}) interface{}
	walk = func(x interface{}) interface{} {
		switch t := x.(type) {
		case string:
			return mask(t)
		case map[string]interface{}:
			ans := make(map[string]interface{}, len(t))
			for k, e := range t {
				ans[k] = walk(e)
			}
			return ans
		case []interface{}:
			ans := make([]interface{}, len(t))
			for i, e := range t {
				ans[i] = walk(e)
			}
			return ans
		}
		return x
	}
	return walk(v).(map[string]interface{})
}

// truncateReport keeps the head and the tail of a content bigger than
// max: the head describes the plan/deploy and the tail the errors.
func truncateReport(s string, max int) string {
	if len(s) <= max {
		return s
	}
	marker := fmt.Sprintf("\n\n... [truncated %d bytes] ...\n\n", len(s)-max)
	keep := max - len(marker)
	if keep < 0 {
		return s[:max]
	}
	head := keep / 2
	return s[:head] + marker + s[len(s)-(keep-head):]
}

// ---------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------

// checkoutCommit returns the HEAD of the checkout of the task (empty if
// not available).
func checkoutCommit(dir string) string {
	if dir == "" {
		return ""
	}
	r, err := git.PlainOpen(dir)
	if err != nil {
		return ""
	}
	h, err := r.Head()
	if err != nil {
		return ""
	}
	return h.Hash().String()
}

// repoRelPath validates a path of the repository given by a property:
// relative and inside the repository.
func repoRelPath(prop, p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", nil
	}
	if !filepath.IsLocal(p) {
		return "", fmt.Errorf("invalid %s %q: it must be a relative path inside the repository", prop, p)
	}
	return filepath.ToSlash(filepath.Clean(p)), nil
}

// splitList splits a comma separated property (empty items removed).
func splitList(s string) []string {
	ans := []string{}
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			ans = append(ans, x)
		}
	}
	return ans
}

// actionOf returns the action of the task (default: the first action of
// the tool) and checks that it's supported.
func actionOf(task *tasks.Task, tool string) (string, error) {
	actions := repository.Actions(tool)
	a := task.Action
	if a == "" && len(actions) > 0 {
		a = actions[0]
	}
	for _, x := range actions {
		if x == a {
			return a, nil
		}
	}
	return "", fmt.Errorf("action %q not supported by %s (%s)", a, tool, strings.Join(actions, ", "))
}

// boundedBuffer keeps at most max bytes (the rest is discarded and
// flagged).
type boundedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room < len(p) {
		b.truncated = true
		if room > 0 {
			b.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return b.buf.Write(p)
}

// ---------------------------------------------------------------------
// Container steps
// ---------------------------------------------------------------------

// errIaCStopped is returned when the task is stopped (or times out)
// during a step.
type errIaCStopped struct {
	result int
	err    error
}

func (e *errIaCStopped) Error() string { return e.err.Error() }

// iacStep is a command of the tool executed in a container.
type iacStep struct {
	Args []string
	// Quiet captures the stdout without writing it in the task output
	// (JSON outputs with sensitive values).
	Quiet bool
}

type iacResult struct {
	Exit int
	// Stdout of the step (bounded).
	Stdout []byte
	// Text of the step as written in the task output (stdout and stderr,
	// bounded, empty for the quiet steps).
	Text string
	// Truncated is true if the stdout exceeded the capture limit.
	Truncated bool
}

// iacSession runs the steps of a task in containers of the same image
// with the same mounts and environment.
type iacSession struct {
	d          *DockerExecutor
	image      string
	entrypoint []string
	workdir    string
	env        []string
	binds      []string
	start      time.Time
	// Serializes stdout and stderr in the task output.
	outMu sync.Mutex
}

// newIaCSession pulls the image and prepares the environment of the
// containers: the checkout of the repository mounted like the docker
// executor, the task environment, the env secrets, the secret files and
// the extra binds/env of the tool.
func (d *DockerExecutor) newIaCSession(task *tasks.Task, image string, entrypoint []string,
	binds []string, env map[string]string) (*iacSession, error) {
	if d.Context.SourceDir == "" {
		return nil, errors.New("the task has no source repository (field source)")
	}
	instruction := NewDefaultInstruction(entrypoint, nil)
	instruction.SetEnvironment(task.Environment)
	instruction.SetMounts(nil)
	d.Context.ResolveMounts(instruction)
	instruction.SetTaskEnvVariables(task, d.Context)
	d.InjectSecretsEnv(instruction)
	if d.Context.SecretsDir != "" {
		instruction.AddMount(d.Context.SecretsDir + ":" + tasks.SecretsContainerDir + ":ro")
	}
	for _, b := range binds {
		instruction.AddMount(b)
	}
	em := instruction.EnvironmentMap()
	for k, v := range env {
		em[k] = v
	}
	instruction.Report(d)

	d.Report(">> Pulling image: " + image)
	if err := d.PullImage(image); err != nil {
		return nil, fmt.Errorf("error on pull image %s: %w", image, err)
	}
	return &iacSession{
		d:          d,
		image:      image,
		entrypoint: entrypoint,
		workdir:    d.Context.HostPath(task.Directory),
		env:        instruction.EnvironmentList(),
		binds:      instruction.MountsList(),
		start:      time.Now(),
	}, nil
}

// Close removes the image (unless docker_keepimg).
func (s *iacSession) Close() {
	if !s.d.Config.GetAgent().DockerKeepImg {
		s.d.Report("Removing image " + s.image)
		s.d.RemoveImage(s.image)
	}
}

// lockedWriter writes in the task output and in the text of the step.
type lockedWriter struct {
	mu   *sync.Mutex
	out  io.Writer
	text *boundedBuffer
	cap  *boundedBuffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cap != nil {
		w.cap.Write(p)
	}
	if w.text != nil {
		w.text.Write(p)
		w.out.Write(p)
	}
	return len(p), nil
}

// Run executes a step and waits for its end, the stop or the timeout of
// the task (errIaCStopped).
func (s *iacSession) Run(step iacStep) (*iacResult, error) {
	d := s.d
	d.Report("$ " + strings.Join(append(append([]string{}, s.entrypoint...), step.Args...), " "))

	c, err := d.DockerClient.CreateContainer(docker.CreateContainerOptions{
		Config: &docker.Config{
			Image:      s.image,
			WorkingDir: s.workdir,
			Entrypoint: s.entrypoint,
			Cmd:        step.Args,
			Env:        s.env,
		},
		HostConfig: &docker.HostConfig{
			Privileged: d.Config.GetAgent().DockerPriviledged,
			Binds:      s.binds,
			CapAdd:     d.Config.GetAgent().DockerCaps,
			CapDrop:    d.Config.GetAgent().DockerCapsDrop,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("error on create container: %w", err)
	}
	defer func() {
		if err := d.DockerClient.RemoveContainer(docker.RemoveContainerOptions{
			ID: c.ID, Force: true, RemoveVolumes: true,
		}); err != nil {
			d.Report("Warn: container cleanup error: " + err.Error())
		}
	}()
	if err := d.DockerClient.StartContainer(c.ID, nil); err != nil {
		return nil, fmt.Errorf("error on start container: %w", err)
	}

	stdout := &boundedBuffer{max: iacMaxCapture}
	var text *boundedBuffer
	if !step.Quiet {
		text = &boundedBuffer{max: iacMaxReport}
	}
	outW := &lockedWriter{mu: &s.outMu, out: d, text: text, cap: stdout}
	// The stderr is always written in the task output (it never contains
	// the JSON documents).
	errText := text
	if errText == nil {
		errText = &boundedBuffer{max: 0}
	}
	errW := &lockedWriter{mu: &s.outMu, out: d, text: errText}

	type waitRes struct {
		code int
		err  error
	}
	done := make(chan waitRes, 1)
	go func() {
		lerr := d.DockerClient.Logs(docker.LogsOptions{
			Container: c.ID, OutputStream: outW, ErrorStream: errW,
			Follow: true, Stdout: true, Stderr: true,
		})
		code, err := d.DockerClient.WaitContainer(c.ID)
		if err == nil && lerr != nil {
			d.Report("Warn: error on read the container output: " + lerr.Error())
		}
		done <- waitRes{code, err}
	}()

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case r := <-done:
			if r.err != nil {
				return nil, fmt.Errorf("error on wait container: %w", r.err)
			}
			res := &iacResult{Exit: r.code, Stdout: stdout.buf.Bytes(), Truncated: stdout.truncated}
			if text != nil {
				res.Text = text.buf.String()
			}
			return res, nil
		case <-ticker.C:
			t, err := tasks.FetchTask(d.MottainaiClient, d.Context.DocID)
			if err != nil {
				continue
			}
			timedout := t.TimeOut != 0 && time.Since(s.start).Seconds() > t.TimeOut
			if t.IsStopped() || timedout {
				d.DockerClient.KillContainer(docker.KillContainerOptions{ID: c.ID})
				result, err := d.HandleTaskStop(timedout)
				return nil, &errIaCStopped{result: result, err: err}
			}
		}
	}
}

// iacExitError is the error of a step that exited with a status != 0.
type iacExitError struct {
	Cmd  string
	Code int
}

func (e *iacExitError) Error() string { return fmt.Sprintf("%s exited with %d", e.Cmd, e.Code) }

// exitCode returns the exit status of a failed step (1 for the other
// errors).
func exitCode(err error) int {
	var x *iacExitError
	if errors.As(err, &x) && x.Code != 0 {
		return x.Code
	}
	return 1
}

// errIfNotExit returns nil for the exit status errors of the steps (the
// task fails with the exit status) and err for the other errors (e.g.
// docker errors: the task ends in error).
func errIfNotExit(err error) error {
	var x *iacExitError
	if errors.As(err, &x) {
		return nil
	}
	return err
}

// RunChecked executes a step: an exit status != 0 is an iacExitError
// (the result is returned anyway).
func (s *iacSession) RunChecked(step iacStep) (*iacResult, error) {
	r, err := s.Run(step)
	if err != nil {
		return nil, err
	}
	if r.Exit != 0 {
		name := strings.Join(s.entrypoint, " ")
		if len(step.Args) > 0 {
			name += " " + step.Args[0]
		}
		return r, &iacExitError{Cmd: name, Code: r.Exit}
	}
	return r, nil
}

// stopResult converts the error of a step in the result of Play.
func stopResult(err error) (int, error, bool) {
	var st *errIaCStopped
	if errors.As(err, &st) {
		return st.result, st.err, true
	}
	return 0, nil, false
}
