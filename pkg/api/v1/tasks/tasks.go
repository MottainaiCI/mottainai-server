/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"encoding/json"
	"net/http"
	"strings"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	echo "github.com/labstack/echo/v5"
)

// yamlSuffix dispatches the routes "<path>/:id" and "<path>/:id.yaml"
// (the echo router doesn't support a suffix after a parameter): the
// YAML handler receives the id without the suffix.
func yamlSuffix(jsonH, yamlH echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		id := c.Param("id")
		if !strings.HasSuffix(id, ".yaml") {
			return jsonH(c)
		}
		pv := c.PathValues()
		values := make(echo.PathValues, len(pv))
		copy(values, pv)
		for i := range values {
			if values[i].Name == "id" {
				values[i].Value = strings.TrimSuffix(values[i].Value, ".yaml")
			}
		}
		c.SetPathValues(values)
		return yamlH(c)
	}
}

// withM adapts a handler that requires the server.
func withM(m *mottainai.Mottainai, h func(*mottainai.Mottainai, *context.Context, *database.Database) error) echo.HandlerFunc {
	return context.H(func(c *context.Context) error {
		return h(m, c, c.DB())
	})
}

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	// Load the storage master key at startup (warns when it's generated).
	// The encryption of the data sent to the agents is always enabled.
	initStorageKeyring(m.Config, m.Logger)

	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})
	// Routes used also by the agents (agent token): the handlers
	// check the access with ctx.CheckTaskAccess (agents only on the
	// tasks assigned to their node).
	reqSignInOrAgent := context.Toggle(&context.ToggleOptions{
		SignInRequired: true,
		AgentAllowed:   true,
	})

	g := m.App
	r := v1.Schema.GetTaskRoute

	r("show_all").ToEcho(g, context.DB(ShowAll))
	r("show_all_filtered").ToEcho(g, context.DB(func(c *context.Context, db *database.Database) {
		ShowAllFiltered(c, db, c.Config())
	}))
	r("create").ToEcho(g, context.H(func(c *context.Context) error {
		opts, ok := context.BindForm[agenttasks.Task](c)
		if !ok {
			return nil
		}
		return APICreate(m, c, c.DB(), opts)
	}), reqSignIn)
	// as_json and as_yaml (/api/tasks/:id.yaml) share the route.
	// TEMP: For now, as js  calls aren't with auth
	r("as_json").ToEcho(g, yamlSuffix(context.DB(GetTaskJson), context.DBS(GetTaskYaml)))
	r("stream_output").ToEcho(g, context.DBS(StreamOutputTask))
	r("tail_output").ToEcho(g, context.DBS(TailTask))
	r("start").ToEcho(g, withM(m, SendStartTask), reqSignIn)
	r("clone").ToEcho(g, withM(m, CloneTask), reqSignIn)
	r("status").ToEcho(g, context.DB(APIShowTaskByStatus), reqSignIn)
	r("stop").ToEcho(g, context.DB(APIStop), reqSignIn)
	r("delete").ToEcho(g, context.DBE(APIDelete), reqSignIn)
	r("update").ToEcho(g, context.FormE(UpdateTask), reqSignInOrAgent)
	r("append").ToEcho(g, context.FormE(AppendToTask), reqSignInOrAgent)
	r("update_field").ToEcho(g, context.Form(UpdateTaskField), reqSignInOrAgent)
	r("update_node").ToEcho(g, context.FormE(SetNode), reqSignInOrAgent)
	r("artefact_list").ToEcho(g, context.DBE(ArtefactList), reqSignInOrAgent)
	// Agent-only routes (handshake, storages and secrets of the task).
	r("storage_key").ToEcho(g, context.DB(func(c *context.Context, db *database.Database) {
		// The body is always JSON (like the old binding.Json).
		var f StorageKeyForm
		if err := json.NewDecoder(c.Request().Body).Decode(&f); err != nil {
			cryptError(c, http.StatusBadRequest, "invalid request: "+err.Error())
			return
		}
		StorageKeyExchange(f, c, db)
	}), reqSignInOrAgent)
	r("storage_download").ToEcho(g, context.DB(StorageDownload), reqSignInOrAgent)
	r("storage_files").ToEcho(g, context.DB(StorageFiles), reqSignInOrAgent)
	r("secrets").ToEcho(g, context.DB(TaskSecrets), reqSignInOrAgent)
	r("all_artefact_list").ToEcho(g, context.DB(AllArtefactList), reqSignIn)
	r("artefact_upload").ToEcho(g, context.FormE(ArtefactUpload), reqSignInOrAgent)
	r("artefact_archive").ToEcho(g, context.DBE(ArtefactArchive), reqSignInOrAgent)
	r("artefact_archive_upload").ToEcho(g, context.DBE(ArtefactArchiveUpload), reqSignInOrAgent)
	r("artefact_archive_export").ToEcho(g, context.DBE(ArtefactArchiveExport), reqSignInOrAgent)

	r("create_plan").ToEcho(g, context.H(func(c *context.Context) error {
		opts, ok := context.BindForm[agenttasks.Plan](c)
		if !ok {
			return nil
		}
		return Plan(m, c, c.DB(), opts)
	}), reqSignIn)
	r("plan_list").ToEcho(g, context.DB(PlannedTasks), reqSignIn)
	r("plan_delete").ToEcho(g, withM(m, PlanDelete), reqSignIn)
	r("plan_show").ToEcho(g, context.DBE(PlannedTask), reqSignIn)

	r("create_pipeline").ToEcho(g, context.H(func(c *context.Context) error {
		o, ok := context.BindForm[agenttasks.PipelineForm](c)
		if !ok {
			return nil
		}
		return Pipeline(m, c, c.DB(), o)
	}), reqSignIn)
	r("pipeline_list").ToEcho(g, context.DB(ShowAllPipelines), reqSignIn)
	r("pipeline_delete").ToEcho(g, withM(m, PipelineDelete), reqSignIn)
	// pipeline_show and pipeline_as_yaml (/api/tasks/pipeline/:id.yaml)
	// share the route.
	r("pipeline_show").ToEcho(g, yamlSuffix(context.DBE(APIPipelineShow), context.DBS(PipelineYaml)), reqSignIn)
	r("pipeline_completed").ToEcho(g, withM(m, PipelineCompleted), reqSignIn)
	// task_log (/artefact/:id/build_:id.log) is served by the static
	// handler of the artefacts.
}
