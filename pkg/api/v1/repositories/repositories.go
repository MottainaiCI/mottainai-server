/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package repositories is the API of the repositories of the projects
// (see pkg/repository): management and runs of the workflows for the
// users, events, reports and state of the workflows for the agents.
package repositories

import (
	"net/http"
	"net/url"
	"strconv"

	echo "github.com/labstack/echo/v5"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	launchers "github.com/MottainaiCI/mottainai-server/pkg/api/v1/launchers"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
)

func name(c *echo.Context) string {
	n := c.Param("name")
	if c.Request().URL.RawPath != "" {
		if u, err := url.PathUnescape(n); err == nil {
			return u
		}
	}
	return n
}

// Register registers the routes of the module.
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetOrganizationRoute
	r("repository_show_all").ToEcho(g, List(h), common.SignIn)
	r("repository_create").ToEcho(g, Create(h), common.SignIn)
	r("repository_show").ToEcho(g, Show(h), common.SignIn)
	r("repository_update").ToEcho(g, Update(h), common.SignIn)
	r("repository_delete").ToEcho(g, Delete(h), common.SignIn)
	r("repository_run").ToEcho(g, Run(h), common.SignIn)
	r("repository_state").ToEcho(g, State(h), common.SignIn)
	r("repository_events").ToEcho(g, Events(h), common.SignIn)
	r("repository_reports").ToEcho(g, Reports(h), common.SignIn)
	r("repository_report").ToEcho(g, Report(h), common.SignIn)

	a := v1.Schema.GetRepositoryRoute
	a("event").ToEcho(g, AgentEvent(h), common.SignInOrAgent)
	a("report").ToEcho(g, AgentReport(h), common.SignInOrAgent)
	a("state").ToEcho(g, AgentState(h), common.SignInOrAgent)
}

func listOptions(c *echo.Context) orgmanager.ListOptions {
	o := orgmanager.ListOptions{Search: c.QueryParam("search")}
	o.Page, _ = strconv.Atoi(c.QueryParam("page"))
	o.PageSize, _ = strconv.Atoi(c.QueryParam("page_size"))
	return o
}

func query(c *echo.Context) orgmanager.RepositoryQuery {
	q := orgmanager.RepositoryQuery{Workflow: c.QueryParam("workflow"), TaskID: c.QueryParam("task_id"),
		Type: c.QueryParam("type")}
	q.Page, _ = strconv.Atoi(c.QueryParam("page"))
	q.PageSize, _ = strconv.Atoi(c.QueryParam("page_size"))
	return q
}

// List returns a page of the repositories of the project.
//
// GET /api/v1/orgs/:org/projects/:project/repositories
func List(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().ListRepositories(common.Actor(c), c.Param("org"), c.Param("project"), listOptions(c))
		return common.Reply(c, l, err)
	}
}

// Create adds a repository to the project.
//
// POST /api/v1/orgs/:org/projects/:project/repositories
func Create(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.RepositorySpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		r, err := h.Manager().CreateRepository(common.Actor(c), c.Param("org"), c.Param("project"), spec)
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusCreated, r)
	}
}

// Show returns a repository.
//
// GET /api/v1/orgs/:org/projects/:project/repositories/:name
func Show(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		r, err := h.Manager().ShowRepository(common.Actor(c), c.Param("org"), c.Param("project"), name(c))
		return common.Reply(c, r, err)
	}
}

// Update changes a repository.
//
// PUT /api/v1/orgs/:org/projects/:project/repositories/:name
func Update(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.RepositorySpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		r, err := h.Manager().UpdateRepository(common.Actor(c), c.Param("org"), c.Param("project"), name(c), spec)
		return common.Reply(c, r, err)
	}
}

// Delete removes a repository with its events and reports.
//
// DELETE /api/v1/orgs/:org/projects/:project/repositories/:name
func Delete(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return common.Reply(c, nil, h.Manager().DeleteRepository(common.Actor(c), c.Param("org"), c.Param("project"), name(c)))
	}
}

// RunResult is the result of a run of a workflow.
type RunResult struct {
	Repository string `json:"repository"`
	Workflow   string `json:"workflow"`
	Kind       string `json:"kind"`
	Tool       string `json:"tool"`
	Action     string `json:"action"`
	TaskID     string `json:"task_id,omitempty"`
	PipelineID string `json:"pipeline_id,omitempty"`
}

// Run executes a workflow of the repository with the identity of the
// user: the task (or the pipeline) of the tool is created and queued.
//
// POST /api/v1/orgs/:org/projects/:project/repositories/:name/run
func Run(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.RepositoryRunSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		mgr := h.Manager()
		run, err := mgr.PrepareRepositoryRun(common.Actor(c), c.Param("org"), c.Param("project"), name(c), spec)
		if err != nil {
			return common.Error(c, err)
		}
		// Same execution of the launchers: the resources are resolved
		// with the permissions of the user.
		prep := &orgmanager.PreparedRun{Owner: run.Actor, Task: run.Task, Pipeline: run.Pipeline}
		res := &RunResult{Repository: run.Repository.Name, Workflow: run.Workflow, Kind: run.Kind,
			Tool: run.Tool, Action: run.Action}
		taskID, pipelineID, err := launchers.ExecuteDefinition(h, prep, run.Actor.ID, run.Repository.ProjectID)
		res.TaskID, res.PipelineID = taskID, pipelineID
		mgr.StartRepositoryRun(run, taskID, pipelineID, err)
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusCreated, res)
	}
}

// State returns the state of the workflows of the repository.
//
// GET /api/v1/orgs/:org/projects/:project/repositories/:name/state
func State(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().RepositoryStates(common.Actor(c), c.Param("org"), c.Param("project"), name(c))
		return common.Reply(c, l, err)
	}
}

// Events returns a page of the events of the repository.
//
// GET /api/v1/orgs/:org/projects/:project/repositories/:name/events
func Events(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().ListRepositoryEvents(common.Actor(c), c.Param("org"), c.Param("project"), name(c), query(c))
		return common.Reply(c, l, err)
	}
}

// Reports returns a page of the reports (without content).
//
// GET /api/v1/orgs/:org/projects/:project/repositories/:name/reports
func Reports(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().ListRepositoryReports(common.Actor(c), c.Param("org"), c.Param("project"), name(c), query(c))
		return common.Reply(c, l, err)
	}
}

// Report returns a report with its content.
//
// GET /api/v1/orgs/:org/projects/:project/repositories/:name/reports/:id
func Report(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		r, err := h.Manager().ShowRepositoryReport(common.Actor(c), c.Param("org"), c.Param("project"), name(c), c.Param("id"))
		return common.Reply(c, r, err)
	}
}

// taskRepository checks that the request comes from the agent that runs
// the task of a workflow of the repository.
func taskRepository(h *api.Handler, c *echo.Context, taskID string) (*repository.Repository, string, error) {
	ctx := common.Ctx(c)
	if !ctx.IsAgent() {
		return nil, "", orgmanager.ErrForbidden
	}
	t, err := h.DB().Driver.GetTask(h.Config(), taskID)
	if err != nil || t.ID == "" || !ctx.AgentCanAccessTask(&t) {
		return nil, "", orgmanager.ErrForbidden
	}
	r, err := h.Manager().TaskRepository(&t, c.Param("id"))
	if err != nil {
		return nil, "", err
	}
	return r, t.Workflow, nil
}

// AgentEventSpec is an event sent by the executor of a task.
type AgentEventSpec struct {
	Task string `json:"task"`
	repository.Event
}

// AgentEvent records an event of the workflow of the task.
//
// POST /api/v1/repositories/:id/events
func AgentEvent(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[AgentEventSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		r, wf, err := taskRepository(h, c, spec.Task)
		if err != nil {
			return common.Error(c, err)
		}
		ev := spec.Event
		ev.Workflow, ev.TaskID, ev.By = wf, spec.Task, ""
		if w, _, ok := r.Lookup(wf); ok {
			ev.Tool = w.Tool
		}
		err = h.Manager().RecordRepositoryEvent(r, &ev)
		if err != nil {
			return common.Error(c, err)
		}
		return common.Created(c, ev.ID, "repository_event")
	}
}

// AgentReportSpec is a report sent by the executor of a task.
type AgentReportSpec struct {
	Task string `json:"task"`
	repository.Report
}

// AgentReport stores the report of an action of the workflow of the
// task.
//
// POST /api/v1/repositories/:id/reports
func AgentReport(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, repository.MaxReportSize+(64<<10))
		spec, err := common.BindJSON[AgentReportSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		r, wf, err := taskRepository(h, c, spec.Task)
		if err != nil {
			return common.Error(c, err)
		}
		rep := spec.Report
		rep.Workflow, rep.TaskID = wf, spec.Task
		if w, _, ok := r.Lookup(wf); ok {
			rep.Tool = w.Tool
		}
		if err := h.Manager().AddRepositoryReport(r, &rep); err != nil {
			return common.Error(c, err)
		}
		return common.Created(c, rep.ID, "repository_report")
	}
}

// AgentStateSpec is the state sent by the executor of a task.
type AgentStateSpec struct {
	Task string `json:"task"`
	repository.State
}

// AgentState updates the state of the workflow of the task (e.g. the
// outputs and the resources of the infrastructure).
//
// PUT /api/v1/repositories/:id/state
func AgentState(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[AgentStateSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		r, wf, err := taskRepository(h, c, spec.Task)
		if err != nil {
			return common.Error(c, err)
		}
		st := spec.State
		st.Workflow, st.TaskID = wf, spec.Task
		if w, kind, ok := r.Lookup(wf); ok {
			st.Tool, st.Kind = w.Tool, kind
		}
		if err := h.Manager().SetRepositoryState(r, &st); err != nil {
			return common.Error(c, err)
		}
		h.Manager().Audit(&audit.Event{Source: audit.SourceTask, Action: audit.ActionRepositoryState,
			TaskID: spec.Task, AgentNode: common.Ctx(c).Agent.NodeID, OrgID: r.OrgID, ProjectID: r.ProjectID,
			Resource: "repositories", ResourceID: r.Name,
			Details: map[string]string{"workflow": wf, "action": st.Action, "status": st.Status}})
		return common.Reply(c, nil, nil)
	}
}
