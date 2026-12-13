/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package launchers is the API of the launchers of the organizations
// (see pkg/launcher).
package launchers

import (
	"net/http"
	"net/url"
	"strconv"

	echo "github.com/labstack/echo/v5"
	logrus "github.com/sirupsen/logrus"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// name returns the name of the launcher of the path: the names are any
// string, the clients escape them (e.g. "/" as %2F).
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
	r("launcher_show_all").ToEcho(g, List(h), common.SignIn)
	r("launcher_create").ToEcho(g, Create(h), common.SignIn)
	r("launcher_show").ToEcho(g, Show(h), common.SignIn)
	r("launcher_update").ToEcho(g, Update(h), common.SignIn)
	r("launcher_delete").ToEcho(g, Delete(h), common.SignIn)
	r("launcher_run").ToEcho(g, Run(h), common.SignIn)
	r("launcher_runs").ToEcho(g, Runs(h), common.SignIn)
}

// List returns the launchers of the organization visible by the user.
//
// GET /api/v1/orgs/:org/launchers
func List(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().ListLaunchers(common.Actor(c), c.Param("org"))
		return common.Reply(c, l, err)
	}
}

// Show returns a launcher, with its definition for users who can run it.
//
// GET /api/v1/orgs/:org/launchers/:name
func Show(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().ShowLauncher(common.Actor(c), c.Param("org"), name(c))
		return common.Reply(c, l, err)
	}
}

// Create defines a launcher: the user becomes its owner.
//
// POST /api/v1/orgs/:org/launchers
func Create(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.LauncherSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		l, err := h.Manager().CreateLauncher(common.Actor(c), c.Param("org"), spec)
		return common.Reply(c, l, err)
	}
}

// Update changes a launcher; {"owner": "<user>"} transfers it (only the
// owner).
//
// PUT /api/v1/orgs/:org/launchers/:name
func Update(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.LauncherSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		l, err := h.Manager().UpdateLauncher(common.Actor(c), c.Param("org"), name(c), spec)
		return common.Reply(c, l, err)
	}
}

// Delete removes a launcher and its runs.
//
// DELETE /api/v1/orgs/:org/launchers/:name
func Delete(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return common.Reply(c, nil, h.Manager().DeleteLauncher(common.Actor(c), c.Param("org"), name(c)))
	}
}

// Runs returns the runs of a launcher, newest first (?limit=, default 50).
//
// GET /api/v1/orgs/:org/launchers/:name/runs
func Runs(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		limit := 50
		if v, err := strconv.Atoi(c.QueryParam("limit")); err == nil && v > 0 {
			limit = v
		}
		l, err := h.Manager().ListLauncherRuns(common.Actor(c), c.Param("org"), name(c), limit)
		return common.Reply(c, l, err)
	}
}

// Run creates the task or the pipeline of the launcher with the identity
// of its owner and returns the run. The launchers are started only by
// this command.
//
// POST /api/v1/orgs/:org/launchers/:name/run
func Run(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		mgr := h.Manager()
		prep, err := mgr.PrepareRun(common.Actor(c), c.Param("org"), name(c))
		if err != nil {
			return common.Error(c, err)
		}
		err = Execute(h, prep)
		if err != nil {
			prep.Run.Error = err.Error()
		}
		if serr := mgr.SaveRun(prep.Run); serr != nil && err == nil {
			err = serr
		}
		h.Logger().WithFields(logrus.Fields{
			"component": "launcher",
			"launcher":  prep.Launcher.Name,
			"run":       prep.Run.ID,
			"by":        prep.Run.By,
			"owner":     prep.Run.Owner,
			"task":      prep.Run.TaskID,
			"pipeline":  prep.Run.PipelineID,
		}).Info("Launcher started")
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusCreated, prep.Run)
	}
}

// Execute creates and sends the task (or the pipeline) of a prepared
// run: the resources are resolved with the permissions of the owner.
func Execute(h *api.Handler, prep *orgmanager.PreparedRun) error {
	taskID, pipelineID, err := ExecuteDefinition(h, prep, prep.Launcher.Owner, prep.Launcher.ProjectID)
	prep.Run.TaskID, prep.Run.PipelineID = taskID, pipelineID
	return err
}

// ExecuteDefinition creates and sends the task (or the pipeline) of the
// prepared definition with the identity of prep.Owner (launchers,
// workflows of the repositories).
func ExecuteDefinition(h *api.Handler, prep *orgmanager.PreparedRun, owner, project string) (string, string, error) {
	m, mgr, db := h.Core, h.Manager(), h.DB()

	if t := prep.Task; t != nil {
		if err := mgr.ResolveTaskResources(prep.Owner, t); err != nil {
			return "", "", err
		}
		if err := m.CreateTask(t); err != nil {
			return "", "", err
		}
		_, err := m.SendTask(t.ID)
		return t.ID, "", err
	}

	p := prep.Pipeline
	queue := "general"
	if df, _ := db.Driver.GetSettingByKey(setting.SYSTEM_TASKS_DEFAULT_QUEUE); df.Value != "" {
		queue = df.Value
	}
	if p.Queue == "" {
		p.Queue = queue
	}
	for name := range p.Tasks {
		if !p.IsTaskUsed(name) {
			delete(p.Tasks, name)
			continue
		}
		t := p.Tasks[name]
		t.Status = setting.TASK_STATE_WAIT
		if t.Queue == "" {
			t.Queue = queue
		}
		if err := mgr.ResolveTaskResources(prep.Owner, &t); err != nil {
			return "", "", err
		}
		if err := m.CreateTask(&t); err != nil {
			return "", "", err
		}
		if _, err := m.PrepareTaskQueue(t); err != nil {
			return "", "", err
		}
		p.Tasks[name] = t
	}
	p.Owner, p.ProjectID = owner, project
	id, err := db.Driver.CreatePipeline(p.ToMap(false))
	if err != nil {
		return "", "", err
	}
	for _, t := range p.Tasks {
		if err := db.Driver.UpdateTask(t.ID, map[string]interface{}{"pipeline_id": id}); err != nil {
			return "", id, err
		}
	}
	_, err = m.ProcessPipeline(id)
	return "", id, err
}
