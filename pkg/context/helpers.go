/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"runtime"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	storage "github.com/MottainaiCI/mottainai-server/pkg/storage"
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

var noperm = map[string]string{
	"message": "It seems you don't have enough permissions to perform this operation, i'm sorry.",
}

// CanAccessTask returns true if the user could manage the task (it
// doesn't write the response): owner, superadmin or member of the
// project, inside the scope of the token.
func (c *Context) CanAccessTask(t *task.Task) bool {
	if c.User == nil || t == nil || !c.InTokenScope(t.ProjectID) {
		return false
	}
	return c.User.IsAdmin() || c.User.ID == t.Owner ||
		c.HasProjectAccess(t.ProjectID, project.PermWrite)
}

func (c *Context) CheckPlanPermissions(plan *task.Plan) bool {
	return c.CheckTaskPermissions(plan.Task)
}

func (c *Context) CheckPipelinePermissions(pip *task.Pipeline) bool {
	if !c.InTokenScope(pip.ProjectID) {
		c.NoPermission()
		return false
	}
	if c.User.IsAdmin() {
		return true
	}

	// Return true if Admin or Owner of it
	if c.User.ID == pip.Owner {
		return true
	}

	// Members of the project of the pipeline
	if c.HasProjectAccess(pip.ProjectID, project.PermWrite) {
		return true
	}

	c.NoPermission()
	return false
}

func (c *Context) CheckUser() bool {
	if c.User != nil {
		return true
	}
	c.NoPermission()
	return false
}

// IsSuperAdmin returns true if the caller is a signed in superadmin.
func (c *Context) IsSuperAdmin() bool {
	return !c.IsAgent() && c.IsLogged && c.User != nil && c.User.IsAdmin()
}

// CanReadTask returns true if the user can read the task: superadmin,
// owner of the task or read access on the project of the task. It
// doesn't write the response.
func (c *Context) CanReadTask(t *task.Task) bool {
	if c.User == nil {
		return false
	}
	return c.User.IsAdmin() || c.User.ID == t.Owner ||
		c.HasProjectAccess(t.ProjectID, project.PermRead)
}

// AssociatedProjectIDs returns the projects whose tasks the user sees in
// the lists (see orgmanager.AssociatedProjectIDs).
func (c *Context) AssociatedProjectIDs() []string {
	db := database.Instance()
	if db == nil || db.Driver == nil || c.User == nil {
		return []string{}
	}
	return orgmanager.NewManager(db.Driver).AssociatedProjectIDs(c.Actor())
}

func (c *Context) CheckTaskPermissions(task *task.Task) bool {
	if !c.CheckUser() {
		return false
	}
	if !c.InTokenScope(task.ProjectID) {
		c.NoPermission()
		return false
	}

	if c.User.IsAdmin() {
		return true
	}

	// Return true if Admin or Owner of it
	if c.User.ID == task.Owner {
		return true
	}

	// Members of the project of the task
	if c.HasProjectAccess(task.ProjectID, project.PermWrite) {
		return true
	}

	c.NoPermission()
	return false
}

// CheckStoragePermissions returns true if the user can read the storage
// (owner, superadmin or ACL). It doesn't write the response.
func (c *Context) CheckStoragePermissions(storage *storage.Storage) bool {
	return c.HasStorageAccess(storage, acl.PermRead)
}

// API Helpers
func (c *Context) APIActionFailed(id, objType, err, data string, statusCode int) {
	c.APIEventReport(event.APIResponse{
		ObjType:   objType,
		Processed: "true",
		Status:    "ko",
		Data:      data,
		ID:        id,
		Error:     err,
	}, statusCode)
}

func (c *Context) APIActionSuccess() {
	c.APIEventReport(event.APIResponse{ObjType: "action", Processed: "true", Status: "ok"}, 200)
}

func (c *Context) APICreationSuccess(id, objType string) {
	c.APIEventReport(event.APIResponse{ID: id, ObjType: objType, Processed: "true", Status: "ok"}, 200)
}

func (c *Context) APIPayload(id, objType, data string) {
	c.APIEventReport(event.APIResponse{Data: data, ID: id, ObjType: objType, Processed: "true", Status: "ok"}, 200)
}

func (c *Context) APIEventData(data string) {
	c.APIEventReport(event.APIResponse{Data: data, Processed: "true", Status: "ok"}, 200)
}

func (c *Context) APIEventReport(e event.APIResponse, statusCode int) {
	pc, _, _, ok := runtime.Caller(2)
	details := runtime.FuncForPC(pc)
	if ok && details != nil {
		// TODO: do this only with debug enable
		e.Event = details.Name()
	}
	c.JSON(statusCode, e)
}
