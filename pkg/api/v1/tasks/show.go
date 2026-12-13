/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"sort"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	"github.com/ghodss/yaml"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

func GetTaskYaml(ctx *context.Context, db *database.Database) string {

	if !ctx.IsLogged {
		ctx.NoPermission()
		return ""
	}

	id := ctx.Param("id")
	task, err := db.Driver.GetTask(db.Config, id)
	if err != nil {
		ctx.NotFound()
		return ""
	}

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()

	if !cMode && !ctx.CheckTaskPermissions(&task) {
		ctx.NoPermission()
		return ""
	}

	y, err := yaml.Marshal(task)
	if err != nil {
		ctx.ServerError(err.Error(), err)
		return ""
	}

	return string(y)
}

func GetTaskJson(ctx *context.Context, db *database.Database) {

	if ctx.IsAgent() {
		// Agents can read only the tasks assigned to their node.
		task, err := db.Driver.GetTask(db.Config, ctx.Param("id"))
		if err != nil || task.ID == "" {
			ctx.NotFound()
			return
		}
		if !ctx.CheckTaskAccess(&task) {
			return
		}
		ctx.JSON(200, task)
		return
	}

	if !ctx.IsLogged {
		ctx.NoPermission()
		return
	}

	id := ctx.Param("id")
	task, err := db.Driver.GetTask(db.Config, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()

	if !cMode && !ctx.CheckTaskPermissions(&task) {
		ctx.NoPermission()
		return
	}
	ctx.JSON(200, task)
}

func APIShowTaskByStatus(ctx *context.Context, db *database.Database) {
	ctx.JSON(200, ShowTaskByStatus(ctx, db))
}

// TODO: We shouldn't have queries here but in the db interface
func ShowTaskByStatus(ctx *context.Context, db *database.Database) []task.Task {

	if !ctx.IsLogged {
		ctx.NoPermission()
		return []task.Task{}
	}

	status := ctx.Param("status")
	tasks, e := db.Driver.GetTaskByStatus(db.Config, status)
	if e != nil {
		return []task.Task{}
	}
	var res []task.Task

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()

	// Query result are document IDs
	for _, task := range tasks {
		// Read document

		if cMode || ctx.CanReadTask(&task) {
			res = append(res, task)
		}
	}
	return res
}

func StreamOutputTask(ctx *context.Context, db *database.Database) string {
	id := ctx.Param("id")
	pos := ctx.ParamInt("pos")

	if !ctx.IsLogged {
		ctx.NoPermission()
		return ""
	}

	task, err := db.Driver.GetTask(db.Config, id)
	if err != nil {
		ctx.NotFound()
		return ""
	}

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()
	if !cMode && !ctx.CheckTaskPermissions(&task) {
		ctx.NoPermission()

		return ""
	}

	return task.GetLogPart(pos, db.Config.GetStorage().ArtefactPath, db.Config.GetWeb().LockPath)
}

func TailTask(ctx *context.Context, db *database.Database) string {
	id := ctx.Param("id")
	pos := ctx.ParamInt("pos")

	if !ctx.IsLogged {
		ctx.NoPermission()
		return ""
	}

	task, err := db.Driver.GetTask(db.Config, id)
	if err != nil {
		ctx.NotFound()
		return ""
	}

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()
	if !cMode && !ctx.CheckTaskPermissions(&task) {
		ctx.NoPermission()
		return ""
	}

	return task.TailLog(pos, db.Config.GetStorage().ArtefactPath, db.Config.GetWeb().LockPath)
}

// noOwner never matches the owner of a task.
const noOwner = "-"

// scopedOwner returns the owner used to list the tasks: with a token
// bound to an organization or a project only the tasks of the projects
// in scope are listed (not the tasks of the user in other projects).
func scopedOwner(ctx *context.Context) string {
	if ctx.Actor().IsScoped() {
		return noOwner
	}
	return ctx.User.ID
}

func All(ctx *context.Context, db *database.Database) []task.Task {
	var all []task.Task

	if ctx.IsLogged {
		cMode, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
		if ctx.User.IsAdmin() || (cMode.Value == "true" && !ctx.Actor().IsScoped()) {
			all = db.Driver.AllTasks(db.Config)
		} else {
			all, _ = db.Driver.AllUserTask(db.Config, scopedOwner(ctx), ctx.AssociatedProjectIDs())
		}

	}

	sort.Slice(all[:], func(i, j int) bool {
		return all[i].CreatedTime > all[j].CreatedTime
	})

	return all
}

func AllFiltered(ctx *context.Context, settings *setting.Config, db *database.Database) (result dbcommon.TaskResult) {
	f := dbcommon.CreateTaskFilter(
		settings.GetWeb().MaxPageSize,
		ctx.QueryInt("pageIndex"),
		ctx.QueryInt("pageSize"),
		ctx.QueryParam("sort"),
		ctx.QueryParam("sortOrder"),
		ctx.QueryParam("status"),
		ctx.QueryParam("result"),
		ctx.QueryParam("image"),
		ctx.QueryParam("name"),
		ctx.QueryParam("id"),
	)

	if ctx.IsLogged {
		cMode, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
		if ctx.User.IsAdmin() || (cMode.Value == "true" && !ctx.Actor().IsScoped()) {
			result, _ = db.Driver.AllTasksFiltered(db.Config, f)
		} else {
			result, _ = db.Driver.AllUserFiltered(db.Config, scopedOwner(ctx), ctx.AssociatedProjectIDs(), f)
		}
	}

	return result
}

func ShowAll(ctx *context.Context, db *database.Database) {
	if ctx.IsLogged {
		all := All(ctx, db)
		ctx.JSON(200, all)
	}
}

func ShowAllFiltered(ctx *context.Context, db *database.Database, settings *setting.Config) {
	if ctx.IsLogged {
		result := AllFiltered(ctx, settings, db)
		ctx.JSON(200, result)
	}
}
