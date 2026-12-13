/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	docker "github.com/fsouza/go-dockerclient"
)

const (
	gitlabDefaultRunnerImage = "gitlab/gitlab-runner:latest"
	// Prefix of the environment variables of the task passed as
	// variables of the triggered pipeline.
	gitlabVarPrefix = "GITLAB_VAR_"
	// Environment variables of the task with this prefix are passed to
	// the runner container: gitlab-runner reads many options of
	// run-single from the environment (e.g. RUNNER_TAG_LIST).
	gitlabRunnerEnvPrefix = "RUNNER_"
)

// gitlabFinalStatuses are the statuses of a completed pipeline.
var gitlabFinalStatuses = map[string]bool{
	"success": true, "failed": true, "canceled": true, "skipped": true,
}

// GitlabExecutor manages the pipelines of a GitLab project: it triggers
// a pipeline through the GitLab REST API, runs the official gitlab-runner
// program (run-single) in a container to execute its jobs, follows the
// pipeline until the end and records events, report and state on the
// repository of the task.
//
// The gitlab-runner code isn't imported as Go module (huge and not
// go-gettable for v16+): the official image is used instead.
type GitlabExecutor struct {
	*DockerExecutor
}

func NewGitlabExecutor(c *setting.Config) *GitlabExecutor {
	return &GitlabExecutor{NewDockerExecutor(c)}
}

// ---------------------------------------------------------------------
// Repository events/reports/state (private helpers of the CI executors)
// ---------------------------------------------------------------------

// ciRepoEvent records an event on the repository of the task (no-op for
// the tasks without repository).
// The secret values of the task are masked in message and data.
func ciRepoEvent(c client.HttpClient, task *tasks.Task, mask func(string) string, typ, msg, externalID string, data map[string]interface{}) error {
	if task.RepositoryID == "" {
		return nil
	}
	ev := map[string]interface{}{"type": typ, "message": mask(msg), "action": task.Action}
	if externalID != "" {
		ev["external_id"] = externalID
	}
	if len(data) > 0 {
		ev["data"] = ciMaskMap(data, mask)
	}
	return client.RepositoryAddEvent(c, task.RepositoryID, task.ID, ev)
}

// ciRepoReport stores a json report on the repository of the task.
func ciRepoReport(c client.HttpClient, task *tasks.Task, mask func(string) string, summary map[string]int, content interface{}) error {
	if task.RepositoryID == "" {
		return nil
	}
	b, err := json.MarshalIndent(content, "", "  ")
	if err != nil {
		return err
	}
	return client.RepositoryAddReport(c, task.RepositoryID, task.ID, map[string]interface{}{
		"action": task.Action, "format": "json", "summary": summary, "content": mask(string(b)),
	})
}

// ciRepoState updates the state of the workflow of the task (the string
// values of the outputs are masked).
func ciRepoState(c client.HttpClient, task *tasks.Task, mask func(string) string, st map[string]interface{}) error {
	if task.RepositoryID == "" {
		return nil
	}
	ans := map[string]interface{}{"action": task.Action}
	if task.Commit != "" {
		ans["commit"] = task.Commit
	}
	for k, v := range st {
		if m, ok := v.(map[string]interface{}); ok && k == "outputs" {
			v = ciMaskMap(m, mask)
		}
		ans[k] = v
	}
	return client.RepositorySetState(c, task.RepositoryID, task.ID, ans)
}

// ciMaskMap masks the secret values in the strings of the map.
func ciMaskMap(m map[string]interface{}, mask func(string) string) map[string]interface{} {
	ans := make(map[string]interface{}, len(m))
	for k, v := range m {
		if str, ok := v.(string); ok {
			v = mask(str)
		}
		ans[k] = v
	}
	return ans
}

// ciTaskEnv returns the environment of the task with the secrets
// delivered as env (secrets have priority).
func ciTaskEnv(task *tasks.Task, secrets map[string]string) map[string]string {
	env := map[string]string{}
	for _, e := range task.Environment {
		if k, v, ok := strings.Cut(e, "="); ok && k != "" {
			env[k] = v
		}
	}
	for k, v := range secrets {
		env[k] = v
	}
	return env
}

// ciProperty returns the property of the task or def.
func ciProperty(task *tasks.Task, key, def string) string {
	if v := strings.TrimSpace(task.Property(key)); v != "" {
		return v
	}
	return def
}

func ciBoolProperty(task *tasks.Task, key string, def bool) (bool, error) {
	v := task.Property(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def, fmt.Errorf("invalid value %q of the property %s", v, key)
	}
	return b, nil
}

// ciDurationProperty parses a duration ("30s", "5m") or a number of
// seconds.
func ciDurationProperty(task *tasks.Task, key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(task.Property(key))
	if v == "" {
		return def, nil
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def, fmt.Errorf("invalid duration %q of the property %s", v, key)
	}
	return d, nil
}

// ciHTTPClient returns the HTTP client of the integrations.
func ciHTTPClient(insecure bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{Transport: tr, Timeout: 60 * time.Second}
}

// ciDoJSON executes a JSON request: the headers are set by auth. The
// error never contains the headers (tokens).
func ciDoJSON(c *http.Client, method, u string, auth func(*http.Request), in, out interface{}) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	auth(req)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 512 {
			msg = msg[:512] + "..."
		}
		return &ciHTTPError{Method: method, Path: req.URL.Path, Status: resp.StatusCode, Body: msg}
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("%s %s: invalid response: %w", method, req.URL.Path, err)
		}
	}
	return nil
}

type ciHTTPError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *ciHTTPError) Error() string {
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Body)
}

// ---------------------------------------------------------------------
// GitLab REST API
// ---------------------------------------------------------------------

type gitlabPipeline struct {
	ID     int    `json:"id"`
	IID    int    `json:"iid,omitempty"`
	Status string `json:"status"`
	Ref    string `json:"ref"`
	SHA    string `json:"sha"`
	WebURL string `json:"web_url"`
	// Times of the pipeline (RFC3339).
	CreatedAt  string  `json:"created_at,omitempty"`
	StartedAt  string  `json:"started_at,omitempty"`
	FinishedAt string  `json:"finished_at,omitempty"`
	Duration   float64 `json:"duration,omitempty"`
}

type gitlabJob struct {
	ID         int     `json:"id"`
	Name       string  `json:"name"`
	Stage      string  `json:"stage"`
	Status     string  `json:"status"`
	Duration   float64 `json:"duration"`
	WebURL     string  `json:"web_url,omitempty"`
	StartedAt  string  `json:"started_at,omitempty"`
	FinishedAt string  `json:"finished_at,omitempty"`
}

// gitlabAPI is a minimal client of the GitLab REST API v4.
type gitlabAPI struct {
	BaseURL string
	Token   string
	Client  *http.Client
}

func (g *gitlabAPI) projectURL(project, suffix string) string {
	return strings.TrimRight(g.BaseURL, "/") + "/api/v4/projects/" + url.PathEscape(project) + suffix
}

func (g *gitlabAPI) auth(r *http.Request) {
	if g.Token != "" {
		r.Header.Set("PRIVATE-TOKEN", g.Token)
	}
}

func (g *gitlabAPI) client() *http.Client {
	if g.Client == nil {
		return http.DefaultClient
	}
	return g.Client
}

// TriggerPipeline creates a pipeline for ref with the variables.
func (g *gitlabAPI) TriggerPipeline(project, ref string, vars map[string]string) (*gitlabPipeline, error) {
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	variables := []map[string]string{}
	for _, k := range keys {
		variables = append(variables, map[string]string{"key": k, "value": vars[k], "variable_type": "env_var"})
	}
	body := map[string]interface{}{"ref": ref}
	if len(variables) > 0 {
		body["variables"] = variables
	}
	ans := &gitlabPipeline{}
	if err := ciDoJSON(g.client(), "POST", g.projectURL(project, "/pipeline"), g.auth, body, ans); err != nil {
		return nil, err
	}
	if ans.ID == 0 {
		return nil, errors.New("GitLab didn't return the id of the pipeline")
	}
	return ans, nil
}

func (g *gitlabAPI) GetPipeline(project string, id int) (*gitlabPipeline, error) {
	ans := &gitlabPipeline{}
	err := ciDoJSON(g.client(), "GET", g.projectURL(project, "/pipelines/"+strconv.Itoa(id)), g.auth, nil, ans)
	return ans, err
}

// ListJobs returns the jobs of the pipeline (all the pages).
func (g *gitlabAPI) ListJobs(project string, id int) ([]gitlabJob, error) {
	ans := []gitlabJob{}
	for page := 1; page <= 50; page++ {
		jobs := []gitlabJob{}
		u := g.projectURL(project, fmt.Sprintf("/pipelines/%d/jobs?per_page=100&page=%d", id, page))
		if err := ciDoJSON(g.client(), "GET", u, g.auth, nil, &jobs); err != nil {
			return nil, err
		}
		ans = append(ans, jobs...)
		if len(jobs) < 100 {
			break
		}
	}
	return ans, nil
}

func (g *gitlabAPI) CancelPipeline(project string, id int) error {
	return ciDoJSON(g.client(), "POST", g.projectURL(project, fmt.Sprintf("/pipelines/%d/cancel", id)), g.auth, nil, nil)
}

// gitlabJobChange is a change of status of a job.
type gitlabJobChange struct {
	Job  gitlabJob
	Prev string
}

// gitlabWatch follows a pipeline: every poll returns the pipeline and
// the jobs whose status changed since the previous poll.
type gitlabWatch struct {
	API      *gitlabAPI
	Project  string
	Pipeline int

	jobs   map[int]string
	status string
	// Last data read.
	Last     *gitlabPipeline
	LastJobs []gitlabJob
}

// Poll reads pipeline and jobs. statusChanged is true when the status of
// the pipeline changed; done when the status is final.
func (w *gitlabWatch) Poll() (changes []gitlabJobChange, statusChanged, done bool, err error) {
	p, err := w.API.GetPipeline(w.Project, w.Pipeline)
	if err != nil {
		return nil, false, false, err
	}
	jobs, err := w.API.ListJobs(w.Project, w.Pipeline)
	if err != nil {
		return nil, false, false, err
	}
	if w.jobs == nil {
		w.jobs = map[int]string{}
	}
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].ID < jobs[j].ID })
	for _, j := range jobs {
		if prev, ok := w.jobs[j.ID]; !ok || prev != j.Status {
			changes = append(changes, gitlabJobChange{Job: j, Prev: prev})
			w.jobs[j.ID] = j.Status
		}
	}
	statusChanged = p.Status != w.status
	w.status = p.Status
	w.Last, w.LastJobs = p, jobs
	return changes, statusChanged, gitlabFinalStatuses[p.Status], nil
}

// gitlabSummary counts the jobs per status.
func gitlabSummary(jobs []gitlabJob) map[string]int {
	ans := map[string]int{}
	for _, j := range jobs {
		ans[j.Status]++
	}
	return ans
}

// gitlabReportContent is the json report of the pipeline.
func gitlabReportContent(p *gitlabPipeline, jobs []gitlabJob) map[string]interface{} {
	js := []map[string]interface{}{}
	for _, j := range jobs {
		js = append(js, map[string]interface{}{
			"id": j.ID, "name": j.Name, "stage": j.Stage, "status": j.Status,
			"duration": j.Duration, "web_url": j.WebURL,
		})
	}
	ans := map[string]interface{}{"jobs": js}
	if p != nil {
		ans["pipeline"] = map[string]interface{}{
			"id": p.ID, "status": p.Status, "ref": p.Ref, "sha": p.SHA, "web_url": p.WebURL,
			"started_at": p.StartedAt, "finished_at": p.FinishedAt, "duration": p.Duration,
		}
	}
	return ans
}

// ---------------------------------------------------------------------
// Configuration of the task
// ---------------------------------------------------------------------

type gitlabConfig struct {
	URL          string
	Project      string
	Ref          string
	Token        string
	Trigger      bool
	Variables    map[string]string
	Insecure     bool
	PollInterval time.Duration
	CancelOnStop bool

	Runner          bool
	RunnerURL       string
	RunnerToken     string
	RunnerExecutor  string
	RunnerImage     string
	RunnerDockerImg string
	MaxBuilds       int
	WaitTimeout     int
	RunnerEnv       map[string]string
}

// newGitlabConfig reads the configuration from properties and
// environment (secrets included) of the task. allowDocker is true when
// the agent allows binding the docker socket (docker_in_docker).
func newGitlabConfig(task *tasks.Task, env map[string]string, allowDocker bool) (*gitlabConfig, error) {
	var err error
	c := &gitlabConfig{
		URL:            strings.TrimRight(ciProperty(task, "url", ""), "/"),
		Project:        ciProperty(task, "project", ""),
		Ref:            ciProperty(task, "ref", task.Branch),
		Variables:      map[string]string{},
		RunnerExecutor: ciProperty(task, "runner_executor", "shell"),
		RunnerImage:    ciProperty(task, "runner_image", task.Image),
		RunnerEnv:      map[string]string{},
	}
	if c.RunnerImage == "" {
		c.RunnerImage = gitlabDefaultRunnerImage
	}
	c.RunnerURL = strings.TrimRight(ciProperty(task, "runner_url", c.URL), "/")
	c.RunnerDockerImg = ciProperty(task, "runner_docker_image", "alpine:latest")
	if c.Trigger, err = ciBoolProperty(task, "trigger", true); err != nil {
		return nil, err
	}
	if c.Runner, err = ciBoolProperty(task, "runner", true); err != nil {
		return nil, err
	}
	if c.Insecure, err = ciBoolProperty(task, "insecure", false); err != nil {
		return nil, err
	}
	if c.CancelOnStop, err = ciBoolProperty(task, "cancel_on_stop", true); err != nil {
		return nil, err
	}
	if c.PollInterval, err = ciDurationProperty(task, "poll_interval", 5*time.Second); err != nil {
		return nil, err
	}
	if c.PollInterval < time.Second {
		c.PollInterval = time.Second
	}
	if c.MaxBuilds, err = strconv.Atoi(ciProperty(task, "max_builds", "0")); err != nil || c.MaxBuilds < 0 {
		return nil, errors.New("invalid value of the property max_builds")
	}
	if c.WaitTimeout, err = strconv.Atoi(ciProperty(task, "wait_timeout", "0")); err != nil || c.WaitTimeout < 0 {
		return nil, errors.New("invalid value of the property wait_timeout (seconds)")
	}

	if c.Trigger {
		if c.URL == "" || c.Project == "" {
			return nil, errors.New("the properties url and project are required to trigger the pipeline")
		}
		if c.Ref == "" {
			return nil, errors.New("no ref for the pipeline (property ref or branch of the task)")
		}
		tokenEnv := ciProperty(task, "api_token_env", "GITLAB_TOKEN")
		if c.Token = env[tokenEnv]; c.Token == "" {
			return nil, fmt.Errorf("GitLab API token not available (env %s)", tokenEnv)
		}
		for k, v := range env {
			if name := strings.TrimPrefix(k, gitlabVarPrefix); name != k && name != "" {
				c.Variables[name] = v
			}
		}
	}

	if c.Runner {
		if c.RunnerURL == "" {
			return nil, errors.New("the property url (or runner_url) is required by the runner")
		}
		tokenEnv := ciProperty(task, "runner_token_env", "GITLAB_RUNNER_TOKEN")
		if c.RunnerToken = env[tokenEnv]; c.RunnerToken == "" {
			return nil, fmt.Errorf("GitLab runner token not available (env %s)", tokenEnv)
		}
		switch c.RunnerExecutor {
		case "shell":
		case "docker":
			if !allowDocker {
				return nil, errors.New("runner_executor docker requires docker_in_docker enabled on the agent")
			}
		default:
			return nil, fmt.Errorf("runner_executor %q not supported (shell, docker)", c.RunnerExecutor)
		}
		for k, v := range env {
			if strings.HasPrefix(k, gitlabRunnerEnvPrefix) {
				c.RunnerEnv[k] = v
			}
		}
	}

	if !c.Trigger && !c.Runner {
		return nil, errors.New("nothing to do: trigger and runner are both disabled")
	}
	return c, nil
}

// runnerCommand returns command and environment of the runner container.
// The token is passed only as environment variable (CI_SERVER_TOKEN)
// to keep it out of the command line.
func (c *gitlabConfig) runnerCommand(taskID string) ([]string, []string) {
	cmd := []string{"run-single",
		"--name", "mottainai-" + taskID,
		"--url", c.RunnerURL,
		"--executor", c.RunnerExecutor,
		"--max-builds", strconv.Itoa(c.MaxBuilds),
		"--wait-timeout", strconv.Itoa(c.WaitTimeout),
	}
	if c.RunnerExecutor == "docker" {
		cmd = append(cmd, "--docker-image", c.RunnerDockerImg)
	}
	env := []string{"CI_SERVER_TOKEN=" + c.RunnerToken}
	keys := []string{}
	for k := range c.RunnerEnv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+c.RunnerEnv[k])
	}
	return cmd, env
}

// ---------------------------------------------------------------------
// Executor
// ---------------------------------------------------------------------

func (g *GitlabExecutor) event(task *tasks.Task, typ, msg, extID string, data map[string]interface{}) {
	if err := ciRepoEvent(g.MottainaiClient, task, g.MaskOutput, typ, msg, extID, data); err != nil {
		g.Report("Warn: error on record the event: " + err.Error())
	}
}

func (g *GitlabExecutor) state(task *tasks.Task, st map[string]interface{}) {
	if err := ciRepoState(g.MottainaiClient, task, g.MaskOutput, st); err != nil {
		g.Report("Warn: error on update the state: " + err.Error())
	}
}

// startRunner creates and starts the gitlab-runner container.
func (g *GitlabExecutor) startRunner(task *tasks.Task, c *gitlabConfig) (string, error) {
	agent := g.Config.GetAgent()
	g.Report(">> Pulling image: " + c.RunnerImage)
	if err := g.PullImage(c.RunnerImage); err != nil {
		return "", err
	}
	cmd, env := c.runnerCommand(task.ID)
	binds := []string{}
	if c.RunnerExecutor == "docker" {
		binds = append(binds, agent.DockerEndpointDiD+":/var/run/docker.sock")
	}
	g.Report(">> Starting gitlab-runner " + strings.Join(cmd, " "))
	container, err := g.DockerClient.CreateContainer(docker.CreateContainerOptions{
		Config: &docker.Config{
			Image: c.RunnerImage,
			Cmd:   cmd,
			Env:   env,
		},
		HostConfig: &docker.HostConfig{
			Privileged: agent.DockerPriviledged,
			Binds:      binds,
			CapAdd:     agent.DockerCaps,
			CapDrop:    agent.DockerCapsDrop,
		},
	})
	if err != nil {
		return "", err
	}
	g.AttachContainerReport(container)
	if err := g.DockerClient.StartContainer(container.ID, container.HostConfig); err != nil {
		g.removeRunner(container.ID)
		return "", err
	}
	g.Report(">> Started runner container " + container.ID)
	return container.ID, nil
}

func (g *GitlabExecutor) removeRunner(id string) {
	if id == "" {
		return
	}
	g.Report("Removing the runner container")
	if err := g.DockerClient.RemoveContainer(docker.RemoveContainerOptions{
		ID: id, Force: true, RemoveVolumes: true,
	}); err != nil {
		g.Report("Warn: runner container cleanup error: " + err.Error())
	}
}

func (g *GitlabExecutor) Play(docID string) (int, error) {
	task, err := tasks.FetchTask(g.MottainaiClient, docID)
	if err != nil {
		return 1, err
	}
	cfg, err := newGitlabConfig(&task, ciTaskEnv(&task, g.secretEnvs()), g.Config.GetAgent().DockerInDocker)
	if err != nil {
		g.Report("!! " + err.Error())
		g.event(&task, "failed", err.Error(), "", nil)
		return 1, err
	}
	api := &gitlabAPI{BaseURL: cfg.URL, Token: cfg.Token, Client: ciHTTPClient(cfg.Insecure)}

	var watch *gitlabWatch
	extID := ""
	if cfg.Trigger {
		g.Report(fmt.Sprintf(">> Triggering a pipeline of %s on %s (%d variables)", cfg.Project, cfg.Ref, len(cfg.Variables)))
		p, err := api.TriggerPipeline(cfg.Project, cfg.Ref, cfg.Variables)
		if err != nil {
			g.Report("!! Error on trigger the pipeline: " + err.Error())
			g.event(&task, "failed", "error on trigger the pipeline: "+err.Error(), "", nil)
			return 1, err
		}
		extID = strconv.Itoa(p.ID)
		g.Report(fmt.Sprintf(">> Pipeline %d created (%s): %s", p.ID, p.Status, p.WebURL))
		g.event(&task, "started", "pipeline created", extID, map[string]interface{}{
			"status": p.Status, "ref": p.Ref, "sha": p.SHA, "web_url": p.WebURL,
		})
		g.state(&task, map[string]interface{}{"status": "running", "external_id": extID})
		watch = &gitlabWatch{API: api, Project: cfg.Project, Pipeline: p.ID}
	}

	containerID := ""
	if cfg.Runner {
		containerID, err = g.startRunner(&task, cfg)
		if err != nil {
			g.Report("!! Error on start the runner: " + err.Error())
			if watch != nil && cfg.CancelOnStop {
				api.CancelPipeline(cfg.Project, watch.Pipeline)
			}
			g.event(&task, "failed", "error on start the runner: "+err.Error(), extID, nil)
			return 1, err
		}
		defer g.removeRunner(containerID)
	}

	return g.handle(&task, cfg, api, watch, containerID)
}

// handle waits for the end of the pipeline (or of the runner when no
// pipeline is triggered) and for the stop/timeout of the task.
func (g *GitlabExecutor) handle(task *tasks.Task, cfg *gitlabConfig, api *gitlabAPI,
	watch *gitlabWatch, containerID string) (int, error) {
	start := time.Now()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastPoll := time.Time{}
	runnerExited := false
	pollErrors := 0

	for range ticker.C {
		t, err := tasks.FetchTask(g.MottainaiClient, g.Context.DocID)
		if err == nil {
			timedout := t.TimeOut != 0 && time.Since(start).Seconds() > t.TimeOut
			if t.IsStopped() || timedout {
				extID := ""
				if watch != nil {
					extID = strconv.Itoa(watch.Pipeline)
					if cfg.CancelOnStop {
						g.Report("Canceling the pipeline " + extID)
						if err := api.CancelPipeline(cfg.Project, watch.Pipeline); err != nil {
							g.Report("Warn: error on cancel the pipeline: " + err.Error())
						}
					}
				}
				g.event(task, "failed", "task stopped", extID, map[string]interface{}{"timeout": timedout})
				return g.HandleTaskStop(timedout)
			}
		} else {
			g.Report("Warn: error on fetch the task: " + err.Error())
		}

		if containerID != "" && !runnerExited {
			c, err := g.DockerClient.InspectContainer(containerID)
			if err != nil {
				g.Report("Warn: error on inspect the runner container: " + err.Error())
			} else if !c.State.Running {
				runnerExited = true
				g.Report(fmt.Sprintf("The runner exited with status %d", c.State.ExitCode))
				if watch == nil {
					return c.State.ExitCode, nil
				}
			}
		}

		if watch == nil || time.Since(lastPoll) < cfg.PollInterval {
			continue
		}
		lastPoll = time.Now()
		extID := strconv.Itoa(watch.Pipeline)
		changes, statusChanged, done, err := watch.Poll()
		if err != nil {
			pollErrors++
			g.Report("Warn: error on read the pipeline: " + err.Error())
			if pollErrors >= 10 {
				g.event(task, "failed", "pipeline not readable: "+err.Error(), extID, nil)
				return 1, err
			}
			continue
		}
		pollErrors = 0
		for _, ch := range changes {
			g.Report(fmt.Sprintf("[%s] job %s (%d): %s", ch.Job.Stage, ch.Job.Name, ch.Job.ID, ch.Job.Status))
			g.event(task, "progress", "job "+ch.Job.Name+" "+ch.Job.Status, extID, map[string]interface{}{
				"job_id": ch.Job.ID, "name": ch.Job.Name, "stage": ch.Job.Stage,
				"status": ch.Job.Status, "previous": ch.Prev, "duration": ch.Job.Duration,
			})
		}
		if statusChanged && !done {
			g.Report("Pipeline " + extID + ": " + watch.Last.Status)
			g.state(task, map[string]interface{}{"status": "running", "external_id": extID,
				"summary": gitlabSummary(watch.LastJobs)})
		}
		if done {
			return g.complete(task, watch), nil
		}
	}
	return 1, nil
}

// complete records the final report, state and event of the pipeline.
func (g *GitlabExecutor) complete(task *tasks.Task, watch *gitlabWatch) int {
	p := watch.Last
	extID := strconv.Itoa(p.ID)
	summary := gitlabSummary(watch.LastJobs)
	status, typ, exit := "failed", "failed", 1
	if p.Status == "success" {
		status, typ, exit = "success", "completed", 0
	}
	g.Report(fmt.Sprintf("========> Pipeline %s: %s %s", extID, p.Status, p.WebURL))
	if err := ciRepoReport(g.MottainaiClient, task, g.MaskOutput, summary, gitlabReportContent(p, watch.LastJobs)); err != nil {
		g.Report("Warn: error on store the report: " + err.Error())
	}
	g.state(task, map[string]interface{}{"status": status, "external_id": extID, "summary": summary,
		"outputs": map[string]interface{}{"pipeline_status": p.Status, "web_url": p.WebURL, "sha": p.SHA}})
	g.event(task, typ, "pipeline "+p.Status, extID, map[string]interface{}{
		"status": p.Status, "web_url": p.WebURL, "duration": p.Duration,
	})
	return exit
}
