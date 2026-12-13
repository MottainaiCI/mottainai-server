/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

const (
	// Prefix of the environment variables of the task passed as
	// parameters of the workflow.
	argoParamPrefix = "ARGO_PARAM_"
	// Labels set on the submitted workflows (and expected on the
	// workflows created by the events).
	argoTaskLabel = "mottainai.io/task-id"
	argoRepoLabel = "mottainai.io/repository"
	// Skew tolerated between the clocks of agent and Argo when the
	// workflow of an event is searched with a custom label selector.
	argoClockSkew = 30 * time.Second
)

// argoFinalPhases are the phases of a completed workflow.
var argoFinalPhases = map[string]bool{"Succeeded": true, "Failed": true, "Error": true}

// ArgoExecutor executes Argo Workflows through the REST API of the Argo
// Server: it submits a WorkflowTemplate (action submit) or acts as
// webhook generator sending an event to the Argo events API (action
// event, mapped to a workflow by a WorkflowEventBinding). The agent
// follows the workflow until the end, storing its name as external id
// of the events and of the state of the repository.
//
// It doesn't use containers: the TaskExecutor lifecycle (setup, secrets,
// clean) is enough.
type ArgoExecutor struct {
	*TaskExecutor
}

func NewArgoExecutor(c *setting.Config) *ArgoExecutor {
	return &ArgoExecutor{
		TaskExecutor: &TaskExecutor{
			Context: NewExecutorContext(),
			Config:  c,
		},
	}
}

func (e *ArgoExecutor) Prune() {}

// ---------------------------------------------------------------------
// Argo Server REST API
// ---------------------------------------------------------------------

type argoMetadata struct {
	Name              string            `json:"name"`
	Namespace         string            `json:"namespace,omitempty"`
	CreationTimestamp string            `json:"creationTimestamp,omitempty"`
	Labels            map[string]string `json:"labels,omitempty"`
}

type argoParameter struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

type argoOutputs struct {
	Parameters []argoParameter `json:"parameters,omitempty"`
}

type argoNode struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	DisplayName  string       `json:"displayName"`
	Type         string       `json:"type"`
	TemplateName string       `json:"templateName,omitempty"`
	Phase        string       `json:"phase"`
	Message      string       `json:"message,omitempty"`
	StartedAt    string       `json:"startedAt,omitempty"`
	FinishedAt   string       `json:"finishedAt,omitempty"`
	Progress     string       `json:"progress,omitempty"`
	Outputs      *argoOutputs `json:"outputs,omitempty"`
}

type argoWorkflowStatus struct {
	Phase      string              `json:"phase"`
	Message    string              `json:"message,omitempty"`
	Progress   string              `json:"progress,omitempty"`
	StartedAt  string              `json:"startedAt,omitempty"`
	FinishedAt string              `json:"finishedAt,omitempty"`
	Nodes      map[string]argoNode `json:"nodes,omitempty"`
	Outputs    *argoOutputs        `json:"outputs,omitempty"`
}

type argoWorkflow struct {
	Metadata argoMetadata       `json:"metadata"`
	Status   argoWorkflowStatus `json:"status"`
}

type argoWorkflowList struct {
	Items []argoWorkflow `json:"items"`
}

// argoAPI is a minimal client of the Argo Server REST API.
type argoAPI struct {
	BaseURL   string
	Namespace string
	Token     string
	Client    *http.Client
}

func (a *argoAPI) url(format string, args ...interface{}) string {
	esc := make([]interface{}, len(args))
	for i, v := range args {
		esc[i] = url.PathEscape(fmt.Sprint(v))
	}
	return strings.TrimRight(a.BaseURL, "/") + fmt.Sprintf(format, esc...)
}

func (a *argoAPI) auth(r *http.Request) {
	if a.Token != "" {
		// The tokens of argo auth token already have the prefix.
		if strings.HasPrefix(a.Token, "Bearer ") {
			r.Header.Set("Authorization", a.Token)
		} else {
			r.Header.Set("Authorization", "Bearer "+a.Token)
		}
	}
}

func (a *argoAPI) client() *http.Client {
	if a.Client == nil {
		return http.DefaultClient
	}
	return a.Client
}

// Submit submits the WorkflowTemplate and returns the name of the
// workflow.
func (a *argoAPI) Submit(template string, labels map[string]string, params []string) (string, error) {
	opts := map[string]interface{}{}
	if l := argoLabels(labels); l != "" {
		opts["labels"] = l
	}
	if len(params) > 0 {
		opts["parameters"] = params
	}
	body := map[string]interface{}{
		"namespace":     a.Namespace,
		"resourceKind":  "WorkflowTemplate",
		"resourceName":  template,
		"submitOptions": opts,
	}
	wf := &argoWorkflow{}
	if err := ciDoJSON(a.client(), "POST", a.url("/api/v1/workflows/%s/submit", a.Namespace), a.auth, body, wf); err != nil {
		return "", err
	}
	if wf.Metadata.Name == "" {
		return "", errors.New("Argo didn't return the name of the workflow")
	}
	return wf.Metadata.Name, nil
}

// SendEvent sends the payload to the events API.
func (a *argoAPI) SendEvent(discriminator string, payload interface{}) error {
	return ciDoJSON(a.client(), "POST", a.url("/api/v1/events/%s/%s", a.Namespace, discriminator), a.auth, payload, nil)
}

// ListWorkflows returns the workflows matching the label selector.
func (a *argoAPI) ListWorkflows(selector string) ([]argoWorkflow, error) {
	u := a.url("/api/v1/workflows/%s", a.Namespace) + "?listOptions.labelSelector=" + url.QueryEscape(selector) +
		"&fields=items.metadata.name,items.metadata.creationTimestamp,items.metadata.labels,items.status.phase"
	list := &argoWorkflowList{}
	if err := ciDoJSON(a.client(), "GET", u, a.auth, nil, list); err != nil {
		return nil, err
	}
	return list.Items, nil
}

func (a *argoAPI) GetWorkflow(name string) (*argoWorkflow, error) {
	wf := &argoWorkflow{}
	err := ciDoJSON(a.client(), "GET", a.url("/api/v1/workflows/%s/%s", a.Namespace, name), a.auth, nil, wf)
	return wf, err
}

// Terminate terminates the workflow (exit handlers are skipped).
func (a *argoAPI) Terminate(name string) error {
	body := map[string]interface{}{"name": name, "namespace": a.Namespace}
	return ciDoJSON(a.client(), "PUT", a.url("/api/v1/workflows/%s/%s/terminate", a.Namespace, name), a.auth, body, nil)
}

// argoLabels returns the labels in the format k=v,k2=v2 (sorted).
func argoLabels(labels map[string]string) string {
	keys := []string{}
	for k, v := range labels {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	ans := []string{}
	for _, k := range keys {
		ans = append(ans, k+"="+labels[k])
	}
	return strings.Join(ans, ",")
}

// argoPickWorkflow returns the newest workflow created after since (zero
// time: any).
func argoPickWorkflow(items []argoWorkflow, since time.Time) string {
	best, bestTime := "", time.Time{}
	for _, w := range items {
		t, err := time.Parse(time.RFC3339, w.Metadata.CreationTimestamp)
		if err != nil {
			t = time.Time{}
		}
		if !since.IsZero() && (t.IsZero() || t.Before(since.Add(-argoClockSkew))) {
			continue
		}
		if best == "" || t.After(bestTime) {
			best, bestTime = w.Metadata.Name, t
		}
	}
	return best
}

// argoNodeChange is a change of phase of a node.
type argoNodeChange struct {
	Node argoNode
	Prev string
}

// argoWatch follows a workflow: every poll returns the nodes whose
// phase changed since the previous poll.
type argoWatch struct {
	API  *argoAPI
	Name string

	nodes map[string]string
	phase string
	Last  *argoWorkflow
}

// Poll reads the workflow. phaseChanged is true when the phase of the
// workflow (or its progress) changed; done when the phase is final.
func (w *argoWatch) Poll() (changes []argoNodeChange, phaseChanged, done bool, err error) {
	wf, err := w.API.GetWorkflow(w.Name)
	if err != nil {
		return nil, false, false, err
	}
	if w.nodes == nil {
		w.nodes = map[string]string{}
	}
	ids := make([]string, 0, len(wf.Status.Nodes))
	for id := range wf.Status.Nodes {
		ids = append(ids, id)
	}
	// Stable order: by start time, then id.
	sort.Slice(ids, func(i, j int) bool {
		a, b := wf.Status.Nodes[ids[i]], wf.Status.Nodes[ids[j]]
		if a.StartedAt != b.StartedAt {
			return a.StartedAt < b.StartedAt
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids {
		n := wf.Status.Nodes[id]
		if n.ID == "" {
			n.ID = id
		}
		if prev, ok := w.nodes[id]; !ok || prev != n.Phase {
			changes = append(changes, argoNodeChange{Node: n, Prev: prev})
			w.nodes[id] = n.Phase
		}
	}
	key := wf.Status.Phase + "|" + wf.Status.Progress
	phaseChanged = key != w.phase
	w.phase = key
	w.Last = wf
	return changes, phaseChanged, argoFinalPhases[wf.Status.Phase], nil
}

// argoSummary counts the nodes per phase (only pods: the steps/DAG
// nodes would count the same execution twice).
func argoSummary(wf *argoWorkflow) map[string]int {
	ans := map[string]int{}
	for _, n := range wf.Status.Nodes {
		if n.Type == "Pod" || n.Type == "" {
			ans[n.Phase]++
		}
	}
	return ans
}

// argoOutputsMap returns the output parameters of the workflow.
func argoOutputsMap(wf *argoWorkflow) map[string]interface{} {
	ans := map[string]interface{}{}
	if wf.Status.Outputs != nil {
		for _, p := range wf.Status.Outputs.Parameters {
			ans[p.Name] = p.Value
		}
	}
	return ans
}

// argoReportContent is the json report of the workflow.
func argoReportContent(wf *argoWorkflow) map[string]interface{} {
	ids := []string{}
	for id := range wf.Status.Nodes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := wf.Status.Nodes[ids[i]], wf.Status.Nodes[ids[j]]
		if a.StartedAt != b.StartedAt {
			return a.StartedAt < b.StartedAt
		}
		return ids[i] < ids[j]
	})
	nodes := []map[string]interface{}{}
	for _, id := range ids {
		n := wf.Status.Nodes[id]
		nodes = append(nodes, map[string]interface{}{
			"id": id, "name": n.Name, "display_name": n.DisplayName, "type": n.Type,
			"template": n.TemplateName, "phase": n.Phase, "message": n.Message,
			"started_at": n.StartedAt, "finished_at": n.FinishedAt,
		})
	}
	return map[string]interface{}{
		"workflow":    wf.Metadata.Name,
		"phase":       wf.Status.Phase,
		"message":     wf.Status.Message,
		"progress":    wf.Status.Progress,
		"started_at":  wf.Status.StartedAt,
		"finished_at": wf.Status.FinishedAt,
		"nodes":       nodes,
		"summary":     argoSummary(wf),
		"outputs":     argoOutputsMap(wf),
	}
}

// ---------------------------------------------------------------------
// Configuration of the task
// ---------------------------------------------------------------------

type argoConfig struct {
	URL           string
	Namespace     string
	Token         string
	Insecure      bool
	Template      string
	Discriminator string
	LabelSelector string
	PollInterval  time.Duration
	Timeout       time.Duration
	Terminate     bool
	// Parameters of the workflow ("name=value", sorted).
	Parameters []string
}

func newArgoConfig(task *tasks.Task, env map[string]string) (*argoConfig, error) {
	var err error
	c := &argoConfig{
		URL:           strings.TrimRight(ciProperty(task, "url", ""), "/"),
		Namespace:     ciProperty(task, "namespace", "argo"),
		Template:      ciProperty(task, "template", ""),
		Discriminator: ciProperty(task, "discriminator", ""),
		LabelSelector: ciProperty(task, "label_selector", ""),
	}
	if c.URL == "" {
		return nil, errors.New("the property url (Argo Server) is required")
	}
	if c.Insecure, err = ciBoolProperty(task, "insecure", false); err != nil {
		return nil, err
	}
	if c.Terminate, err = ciBoolProperty(task, "terminate_on_stop", true); err != nil {
		return nil, err
	}
	if c.PollInterval, err = ciDurationProperty(task, "poll_interval", 5*time.Second); err != nil {
		return nil, err
	}
	if c.PollInterval < time.Second {
		c.PollInterval = time.Second
	}
	if c.Timeout, err = ciDurationProperty(task, "timeout", 0); err != nil {
		return nil, err
	}
	c.Token = env[ciProperty(task, "token_env", "ARGO_TOKEN")]

	switch task.Action {
	case "submit":
		if c.Template == "" {
			return nil, errors.New("the property template is required by the action submit")
		}
	case "event":
		if c.Discriminator == "" {
			return nil, errors.New("the property discriminator is required by the action event")
		}
	default:
		return nil, fmt.Errorf("argo action %q not supported (submit, event)", task.Action)
	}

	for k, v := range env {
		if name := strings.TrimPrefix(k, argoParamPrefix); name != k && name != "" {
			c.Parameters = append(c.Parameters, name+"="+v)
		}
	}
	sort.Strings(c.Parameters)
	return c, nil
}

// argoEventPayload is the payload sent to the events API.
func argoEventPayload(task *tasks.Task, c *argoConfig) map[string]interface{} {
	props := map[string]string{}
	for _, p := range task.Properties {
		if k, v, ok := strings.Cut(p, "="); ok {
			props[k] = v
		}
	}
	params := map[string]string{}
	for _, p := range c.Parameters {
		k, v, _ := strings.Cut(p, "=")
		params[k] = v
	}
	return map[string]interface{}{
		"task_id":       task.ID,
		"repository_id": task.RepositoryID,
		"workflow":      task.Workflow,
		"branch":        task.Branch,
		"commit":        task.Commit,
		"properties":    props,
		"parameters":    params,
	}
}

// ---------------------------------------------------------------------
// Executor
// ---------------------------------------------------------------------

func (a *ArgoExecutor) event(task *tasks.Task, typ, msg, extID string, data map[string]interface{}) {
	if err := ciRepoEvent(a.MottainaiClient, task, a.MaskOutput, typ, msg, extID, data); err != nil {
		a.Report("Warn: error on record the event: " + err.Error())
	}
}

func (a *ArgoExecutor) state(task *tasks.Task, st map[string]interface{}) {
	if err := ciRepoState(a.MottainaiClient, task, a.MaskOutput, st); err != nil {
		a.Report("Warn: error on update the state: " + err.Error())
	}
}

// argoStopCheck returns a function that checks the stop and the timeouts
// of the task (and of the property timeout).
func (a *ArgoExecutor) stopCheck(c *argoConfig) func() (stop, timedout bool) {
	start := time.Now()
	return func() (bool, bool) {
		if c.Timeout > 0 && time.Since(start) > c.Timeout {
			return true, true
		}
		t, err := tasks.FetchTask(a.MottainaiClient, a.Context.DocID)
		if err != nil {
			a.Report("Warn: error on fetch the task: " + err.Error())
			return false, false
		}
		timedout := t.TimeOut != 0 && time.Since(start).Seconds() > t.TimeOut
		return t.IsStopped() || timedout, timedout
	}
}

func (a *ArgoExecutor) Play(docID string) (int, error) {
	task, err := tasks.FetchTask(a.MottainaiClient, docID)
	if err != nil {
		return 1, err
	}
	cfg, err := newArgoConfig(&task, ciTaskEnv(&task, a.secretEnvs()))
	if err != nil {
		a.Report("!! " + err.Error())
		a.event(&task, "failed", err.Error(), "", nil)
		return 1, err
	}
	api := &argoAPI{BaseURL: cfg.URL, Namespace: cfg.Namespace, Token: cfg.Token, Client: ciHTTPClient(cfg.Insecure)}
	check := a.stopCheck(cfg)

	var name string
	switch task.Action {
	case "submit":
		a.Report(fmt.Sprintf(">> Submitting WorkflowTemplate %s in %s (%d parameters)", cfg.Template, cfg.Namespace, len(cfg.Parameters)))
		name, err = api.Submit(cfg.Template, map[string]string{
			argoTaskLabel: task.ID, argoRepoLabel: task.RepositoryID,
		}, cfg.Parameters)
		if err != nil {
			a.Report("!! Error on submit the workflow: " + err.Error())
			a.event(&task, "failed", "error on submit the workflow: "+err.Error(), "", nil)
			return 1, err
		}
	case "event":
		a.Report(fmt.Sprintf(">> Sending the event %s to %s", cfg.Discriminator, cfg.Namespace))
		sent := time.Now()
		if err := api.SendEvent(cfg.Discriminator, argoEventPayload(&task, cfg)); err != nil {
			a.Report("!! Error on send the event: " + err.Error())
			a.event(&task, "failed", "error on send the event: "+err.Error(), "", nil)
			return 1, err
		}
		a.event(&task, "progress", "event "+cfg.Discriminator+" sent", "", nil)
		selector, since := argoTaskLabel+"="+task.ID, time.Time{}
		if cfg.LabelSelector != "" {
			selector, since = cfg.LabelSelector, sent
		}
		a.Report("Waiting for the workflow with labels " + selector)
		name, err = a.findWorkflow(api, cfg, selector, since, check)
		if err != nil {
			if errors.Is(err, errArgoStopped) {
				return a.HandleTaskStop(argoTimedout(err))
			}
			a.Report("!! " + err.Error())
			a.event(&task, "failed", err.Error(), "", nil)
			return 1, err
		}
	}

	// The name is stored immediately: it's available even if the agent
	// dies before the end of the workflow.
	a.Report(">> Workflow " + name)
	a.event(&task, "started", "workflow "+name, name, map[string]interface{}{"namespace": cfg.Namespace})
	a.state(&task, map[string]interface{}{"status": "running", "external_id": name})

	return a.follow(&task, cfg, api, name, check)
}

var errArgoStopped = errors.New("task stopped")
var errArgoTimeout = fmt.Errorf("%w: timeout", errArgoStopped)

func argoTimedout(err error) bool { return errors.Is(err, errArgoTimeout) }

// findWorkflow polls the workflows matching selector until one appears.
func (a *ArgoExecutor) findWorkflow(api *argoAPI, cfg *argoConfig, selector string, since time.Time,
	check func() (bool, bool)) (string, error) {
	return argoFindWorkflow(api, selector, since, cfg.PollInterval, func() error {
		if stop, timedout := check(); stop {
			if timedout {
				return errArgoTimeout
			}
			return errArgoStopped
		}
		return nil
	}, func(err error) { a.Report("Warn: error on list the workflows: " + err.Error()) })
}

// argoFindWorkflow polls ListWorkflows every interval until a workflow is
// found or check returns an error.
func argoFindWorkflow(api *argoAPI, selector string, since time.Time, interval time.Duration,
	check func() error, warn func(error)) (string, error) {
	for {
		items, err := api.ListWorkflows(selector)
		if err != nil {
			warn(err)
		} else if name := argoPickWorkflow(items, since); name != "" {
			return name, nil
		}
		if err := check(); err != nil {
			return "", err
		}
		time.Sleep(interval)
	}
}

// follow polls the workflow until the end.
func (a *ArgoExecutor) follow(task *tasks.Task, cfg *argoConfig, api *argoAPI, name string,
	check func() (bool, bool)) (int, error) {
	watch := &argoWatch{API: api, Name: name}
	pollErrors := 0
	for {
		changes, phaseChanged, done, err := watch.Poll()
		if err != nil {
			pollErrors++
			a.Report("Warn: error on read the workflow: " + err.Error())
			if pollErrors >= 10 {
				a.event(task, "failed", "workflow not readable: "+err.Error(), name, nil)
				return 1, err
			}
		} else {
			pollErrors = 0
			for _, ch := range changes {
				n := ch.Node
				label := n.DisplayName
				if label == "" {
					label = n.Name
				}
				msg := fmt.Sprintf("[%s] %s: %s", n.Type, label, n.Phase)
				if n.Message != "" {
					msg += " (" + n.Message + ")"
				}
				a.Report(msg)
				a.event(task, "progress", "node "+label+" "+n.Phase, name, map[string]interface{}{
					"node": n.ID, "name": n.Name, "type": n.Type, "phase": n.Phase,
					"previous": ch.Prev, "message": n.Message,
					"progress": watch.Last.Status.Progress,
				})
			}
			if phaseChanged && !done {
				a.Report(fmt.Sprintf("Workflow %s: %s %s", name, watch.Last.Status.Phase, watch.Last.Status.Progress))
				a.state(task, map[string]interface{}{"status": "running", "external_id": name,
					"summary": argoSummary(watch.Last)})
			}
			if done {
				return a.complete(task, watch.Last), nil
			}
		}

		// Stop and timeout checked every second between the polls.
		for i := time.Duration(0); i < cfg.PollInterval; i += time.Second {
			if stop, timedout := check(); stop {
				if cfg.Terminate {
					a.Report("Terminating the workflow " + name)
					if err := api.Terminate(name); err != nil {
						a.Report("Warn: error on terminate the workflow: " + err.Error())
					}
				}
				a.event(task, "failed", "task stopped", name, map[string]interface{}{"timeout": timedout})
				return a.HandleTaskStop(timedout)
			}
			time.Sleep(time.Second)
		}
	}
}

// complete records the final report, state and event of the workflow.
func (a *ArgoExecutor) complete(task *tasks.Task, wf *argoWorkflow) int {
	name := wf.Metadata.Name
	summary := argoSummary(wf)
	status, typ, exit := "failed", "failed", 1
	if wf.Status.Phase == "Succeeded" {
		status, typ, exit = "success", "completed", 0
	}
	msg := "workflow " + wf.Status.Phase
	if wf.Status.Message != "" {
		msg += ": " + wf.Status.Message
	}
	a.Report(fmt.Sprintf("========> Workflow %s: %s", name, msg))
	if err := ciRepoReport(a.MottainaiClient, task, a.MaskOutput, summary, argoReportContent(wf)); err != nil {
		a.Report("Warn: error on store the report: " + err.Error())
	}
	a.state(task, map[string]interface{}{"status": status, "external_id": name, "summary": summary,
		"outputs": argoOutputsMap(wf)})
	a.event(task, typ, msg, name, map[string]interface{}{
		"phase": wf.Status.Phase, "progress": wf.Status.Progress,
		"started_at": wf.Status.StartedAt, "finished_at": wf.Status.FinishedAt,
	})
	return exit
}
