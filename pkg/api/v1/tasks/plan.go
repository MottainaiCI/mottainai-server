/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"errors"
	"net/http"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
)

func PlannedTasks(ctx *context.Context, db *database.Database) {
	// Only the plans that the user could manage.
	plans := []agenttasks.Plan{}
	for _, p := range db.Driver.AllPlans(db.Config) {
		if ctx.CanAccessTask(p.Task) {
			plans = append(plans, p)
		}
	}
	ctx.JSON(200, plans)
}

func PlannedTask(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")
	plan, err := db.Driver.GetPlan(db.Config, id)
	if err != nil {
		return err
	}
	if !ctx.CheckPlanPermissions(&plan) {
		ctx.NoPermission()
		return nil
	}

	ctx.JSON(200, plan)
	return nil
}

func Plan(m *mottainai.Mottainai, ctx *context.Context, db *database.Database, opts agenttasks.Plan) error {
	if opts.Task == nil {
		ctx.APIActionFailed("", "plan", "Invalid plan: missing task definition", "", http.StatusBadRequest)
		return nil
	}
	// The cron creates the tasks from opts.Task: project and secrets
	// are validated here.
	if !bindTaskSecrets(ctx, opts.Task) || !checkTaskInput(ctx, opts.Task, "plan") {
		return nil
	}
	opts.Reset()

	// Assign default task queue if not defined
	if opts.Queue == "" {
		// Retrieve default queue.
		defaultQueue, _ := db.Driver.GetSettingByKey(
			setting.SYSTEM_TASKS_DEFAULT_QUEUE,
		)

		if defaultQueue.Value == "" {
			opts.Queue = "general"
		} else {
			opts.Queue = defaultQueue.Value
		}
	}

	projectID, err := resolveProject(ctx, opts.ProjectID)
	if err != nil {
		return err
	}
	opts.ProjectID = projectID
	if ctx.IsLogged && opts.Owner == "" {
		opts.Owner = ctx.User.ID
	}

	if !ctx.CheckPlanPermissions(&opts) {
		ctx.NoPermission()
		return nil
	}
	if err := resolveTaskResources(ctx, db, opts.Task); err != nil {
		checkResourcesResponse(ctx, err)
		return nil
	}
	fields := opts.ToMap()

	docID, err := db.Driver.CreatePlan(fields)
	if err != nil {
		return err
	}

	m.ReloadCron()

	ctx.APICreationSuccess(docID, "plan")
	return nil
}

func PlanDeleteById(id string, db *database.Database, m *mottainai.Mottainai, ctx *context.Context) error {
	plan, err := db.Driver.GetPlan(db.Config, id)
	if err != nil {
		return err
	}

	if plan.ID == "" {
		return errors.New("Invalid plan id")
	}

	if !ctx.CheckPlanPermissions(&plan) {
		return errors.New("More permissions are required for this user")
	}

	err = db.Driver.DeletePlan(id)
	if err != nil {
		return err
	}

	m.ReloadCron()

	return nil
}

func PlanDelete(m *mottainai.Mottainai, ctx *context.Context, db *database.Database) error {
	err := PlanDeleteById(ctx.Param("id"), db, m, ctx)
	if err != nil {
		return err
	}
	ctx.APIActionSuccess()
	return nil
}
