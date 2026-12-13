/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/ghodss/yaml"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
)

func AllPipelines(ctx *context.Context, db *database.Database, communityMode bool) ([]task.Pipeline, []task.Pipeline) {

	var all []task.Pipeline
	var mine []task.Pipeline

	if (communityMode && !ctx.Actor().IsScoped()) || ctx.User.IsAdmin() {
		all = db.Driver.AllPipelines(db.Config)
	}
	mine, _ = db.Driver.AllUserPipelines(db.Config, ctx.User.ID)
	// A scoped token sees only the pipelines of its scope.
	inScope := func(l []task.Pipeline) []task.Pipeline {
		ans := []task.Pipeline{}
		for _, p := range l {
			if ctx.InTokenScope(p.ProjectID) {
				ans = append(ans, p)
			}
		}
		return ans
	}
	all, mine = inScope(all), inScope(mine)

	sort.Slice(all[:], func(i, j int) bool {
		return all[i].CreatedTime > all[j].CreatedTime
	})

	sort.Slice(mine[:], func(i, j int) bool {
		return mine[i].CreatedTime > mine[j].CreatedTime
	})
	return all, mine
}

func ShowAllPipelines(ctx *context.Context, db *database.Database) {
	if !ctx.IsLogged {
		ctx.NoPermission()
		return
	}

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()

	all, mine := AllPipelines(ctx, db, cMode)

	if cMode || ctx.User.IsAdmin() {
		ctx.JSON(200, all)
	} else {
		ctx.JSON(200, mine)
	}

}

func APIPipelineShow(ctx *context.Context, db *database.Database) error {
	if !ctx.IsLogged {
		ctx.NoPermission()
		return nil
	}

	pip, err := PipelineShow(ctx, db)
	if err != nil {
		return err
	}

	ctx.JSON(200, pip)
	return nil
}

func PipelineShow(ctx *context.Context, db *database.Database) (*task.Pipeline, error) {
	id := ctx.Param("id")
	pip, err := db.Driver.GetPipeline(db.Config, id)
	if err != nil {
		return &task.Pipeline{}, err
	}

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()

	if !cMode && !ctx.CheckPipelinePermissions(&pip) {
		return &task.Pipeline{}, errors.New("More permissions are required for this user")
	}

	for k, t := range pip.Tasks {
		ta, err := db.Driver.GetTask(db.Config, t.ID)
		if err != nil {
			return &task.Pipeline{}, err
		}
		pip.Tasks[k] = ta
	}

	return &pip, nil
}

func PipelineYaml(ctx *context.Context, db *database.Database) string {
	if !ctx.IsLogged {
		ctx.NoPermission()
		return ""
	}

	id := ctx.Param("id")
	task, err := db.Driver.GetPipeline(db.Config, id)
	if err != nil {
		ctx.NotFound()
		return ""
	}

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()

	if !cMode && !ctx.CheckPipelinePermissions(&task) {
		return ""
	}

	y, err := yaml.Marshal(task)
	if err != nil {
		ctx.ServerError(err.Error(), err)
		return ""
	}

	return string(y)
}

func Pipeline(m *mottainai.Mottainai, ctx *context.Context, db *database.Database, o task.PipelineForm) error {
	var tasks map[string]task.Task

	if !ctx.IsLogged {
		ctx.NoPermission()
		return nil
	}
	if o.Pipeline == nil {
		ctx.APIActionFailed("", "pipeline", "Invalid pipeline: missing pipeline definition", "", http.StatusBadRequest)
		return nil
	}

	d := gob.NewDecoder(bytes.NewBuffer([]byte(o.Tasks)))
	if err := d.Decode(&tasks); err != nil {
		return err
	}

	opts := o.Pipeline
	opts.Tasks = tasks
	opts.Reset()
	if o.DagJSON != "" {
		if err := json.Unmarshal([]byte(o.DagJSON), &opts.Dag); err != nil {
			ctx.APIActionFailed("", "pipeline", "Invalid dag: "+err.Error(), "", http.StatusBadRequest)
			return nil
		}
	}
	if err := opts.ValidateDag(); err != nil {
		ctx.APIActionFailed("", "pipeline", "Invalid dag: "+err.Error(), "", http.StatusBadRequest)
		return nil
	}

	// The tasks inherit the project of the pipeline: it's mandatory.
	if strings.TrimSpace(opts.ProjectID) == "" {
		ctx.APIActionFailed("", "pipeline", errProjectRequired.Error(), "", http.StatusBadRequest)
		return nil
	}
	for name, t := range opts.Tasks {
		if err := t.ValidateSecrets(); err != nil {
			ctx.APIActionFailed("", "pipeline", "Invalid secrets of task "+name+": "+err.Error(), "",
				http.StatusBadRequest)
			return nil
		}
	}

	projectID, err := resolveProject(ctx, opts.ProjectID)
	if err != nil {
		return err
	}
	opts.ProjectID = projectID

	task2Delete := []string{}

	// Retrieve default queue
	defaultQueue := "general"
	df, _ := db.Driver.GetSettingByKey(
		setting.SYSTEM_TASKS_DEFAULT_QUEUE,
	)

	if df.Value != "" {
		defaultQueue = df.Value
	}

	if opts.Queue == "" {
		opts.Queue = defaultQueue
	}

	// XX: aggiornare i task!
	for i := range opts.Tasks {
		if !opts.IsTaskUsed(i) {
			task2Delete = append(task2Delete, i)
			continue
		}

		f := opts.Tasks[i]
		f.Reset()

		if ctx.IsLogged {
			f.Owner = ctx.User.ID
		}
		// The tasks belong to the project of the pipeline.
		f.ProjectID = opts.ProjectID

		if err := resolveTaskResources(ctx, db, &f); err != nil {
			checkResourcesResponse(ctx, err)
			return nil
		}
		f.Status = setting.TASK_STATE_WAIT

		if f.Queue == "" {
			f.Queue = defaultQueue
		}

		err := m.CreateTask(&f)
		if err != nil {
			return err
		}

		_, err = m.PrepareTaskQueue(f)
		if err != nil {
			return err
		}

		opts.Tasks[i] = f
	}

	if len(task2Delete) > 0 {
		for _, t := range task2Delete {
			delete(opts.Tasks, t)
		}
	}

	if ctx.IsLogged {
		opts.Owner = ctx.User.ID
	}

	fields := opts.ToMap(false)

	docID, err := db.Driver.CreatePipeline(fields)
	if err != nil {
		return err
	}

	// Update pipeline ID in every tasks
	for _, t := range opts.Tasks {
		err := db.Driver.UpdateTask(t.ID, map[string]interface{}{
			"pipeline_id": docID,
		})
		if err != nil {
			return err
		}
	}

	m.ProcessPipeline(docID)

	ctx.APICreationSuccess(docID, "pipeline")
	return nil
}

func PipelineDelete(m *mottainai.Mottainai, ctx *context.Context, db *database.Database) error {
	if !ctx.IsLogged {
		ctx.NoPermission()
		return nil
	}

	id := ctx.Param("id")
	pips, err := db.Driver.GetPipeline(db.Config, id)
	if err != nil {
		ctx.NotFound()
		return nil
	}

	if !ctx.CheckPipelinePermissions(&pips) {
		ctx.NoPermission()
		return nil
	}

	err = db.Driver.DeletePipeline(id)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()

	return nil
}

func PipelineCompleted(m *mottainai.Mottainai, ctx *context.Context, db *database.Database) error {
	updtime := time.Now().UTC().Format("20060102150405")
	id := ctx.Param("id")

	if id == "" {
		return errors.New("Invalid pipeline id")
	}

	pips, err := db.Driver.GetPipeline(db.Config, id)
	if err != nil || pips.ID == "" {
		ctx.NotFound()
		return nil
	}

	if !ctx.CheckPipelinePermissions(&pips) {
		ctx.NoPermission()
		return nil
	}

	err = db.Driver.UpdatePipeline(id, map[string]interface{}{
		"end_time":    updtime,
		"update_time": updtime,
	})
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()

	return nil
}
