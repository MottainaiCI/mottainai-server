/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package orgsapi exposes the REST API of organizations and projects.
package orgsapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	auditapi "github.com/MottainaiCI/mottainai-server/pkg/api/v1/audit"
	quotas "github.com/MottainaiCI/mottainai-server/pkg/api/v1/quotas"
	userapi "github.com/MottainaiCI/mottainai-server/pkg/api/v1/user"
	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	"github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	quota "github.com/MottainaiCI/mottainai-server/pkg/quota"

	echo "github.com/labstack/echo/v5"
)

type OrganizationForm struct {
	Name        string `json:"name" binding:"Required"`
	Description string `json:"description"`
}

type MemberForm struct {
	// User: id or name (user is an alias of user_id).
	UserID string `json:"user_id"`
	User   string `json:"user"`
	// Organization: manager|member, project: admin|member.
	// Empty to remove the user.
	Role string `json:"role"`
}

type ResourceForm struct {
	Kind string `json:"kind" binding:"Required"`
	ID   string `json:"id" binding:"Required"`
	// link (default) or unlink
	Action string `json:"action"`
}

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})
	r := v1.Schema.GetOrganizationRoute
	g := m.App

	r("show_all").ToEcho(g, context.DB(ListOrganizations), reqSignIn)
	r("create").ToEcho(g, jsonForm(func(f OrganizationForm, ctx *context.Context, db *database.Database) {
		createOrganization(h, f, ctx, db)
	}), reqSignIn)
	r("show").ToEcho(g, context.DB(ShowOrganization), reqSignIn)
	r("delete").ToEcho(g, context.DB(func(ctx *context.Context, db *database.Database) {
		deleteOrganization(h, ctx, db)
	}), reqSignIn)
	r("set_member").ToEcho(g, jsonForm(SetOrganizationMember), reqSignIn)
	r("managers").ToEcho(g, context.DB(ListOrganizationManagers), reqSignIn)
	r("namespace_backends").ToEcho(g, context.DB(ListOrganizationBackends), reqSignIn)
	r("namespace_backends_set").ToEcho(g, jsonForm(SetOrganizationBackends), reqSignIn)
	r("suggest").ToEcho(g, context.DB(SuggestOrganizations), reqSignIn)
	r("audit").ToEcho(g, context.DB(ListOrganizationAudit), reqSignIn)

	r("project_show_all").ToEcho(g, context.DB(ListProjects), reqSignIn)
	r("project_create").ToEcho(g, jsonForm(CreateProject), reqSignIn)
	r("project_show").ToEcho(g, context.DB(ShowProject), reqSignIn)
	r("project_update").ToEcho(g, jsonForm(UpdateProject), reqSignIn)
	r("project_delete").ToEcho(g, context.DB(DeleteProject), reqSignIn)
	r("project_set_member").ToEcho(g, jsonForm(SetProjectMember), reqSignIn)
	r("project_resource").ToEcho(g, jsonForm(ProjectResource), reqSignIn)

	r("project_tasks").ToEcho(g, context.DB(ListProjectTasks), reqSignIn)
	r("project_pipelines").ToEcho(g, context.DB(ListProjectPipelines), reqSignIn)

	r("acl_show_all").ToEcho(g, context.DB(ListOrganizationACLs), reqSignIn)
	r("acl_show").ToEcho(g, context.DB(ShowACL), reqSignIn)
	r("acl_set").ToEcho(g, jsonForm(SetACL), reqSignIn)
	r("acl_delete").ToEcho(g, context.DB(DeleteACL), reqSignIn)

}

// jsonForm adapts a handler with a JSON body (the body is decoded as
// JSON whatever the Content-Type, like the old binding.Json). An empty
// body is an empty form. The form is validated with the binding tags.
func jsonForm[T any](h func(T, *context.Context, *database.Database)) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := context.FromEcho(ec)
		var f T
		if body := ec.Request().Body; body != nil {
			if err := json.NewDecoder(body).Decode(&f); err != nil && !errors.Is(err, io.EOF) {
				return echo.NewHTTPError(http.StatusBadRequest, "invalid JSON body: "+err.Error())
			}
		}
		if err := binding.Validate(&f); err != nil {
			return echo.NewHTTPError(http.StatusUnprocessableEntity, err.Error())
		}
		h(f, c, c.DB())
		return nil
	}
}

func manager(db *database.Database) *orgmanager.Manager {
	return orgmanager.NewManager(db.Driver)
}

func actor(ctx *context.Context) orgmanager.Actor {
	return ctx.Actor()
}

// reply writes the result or maps the error to the right status code.
func reply(ctx *context.Context, data interface{}, err error) {
	if err == nil {
		if data == nil {
			ctx.APIActionSuccess()
			return
		}
		ctx.JSON(http.StatusOK, data)
		return
	}

	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, orgmanager.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, orgmanager.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, orgmanager.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, orgmanager.ErrInvalid):
		status = http.StatusBadRequest
	}
	ctx.JSON(status, map[string]string{
		"status": "ko",
		"error":  err.Error(),
	})
}

// ListOrganizations returns a page of the organizations of the user
// (?page=&page_size=&search=). With ?all=true in community mode the
// list contains all the organizations of the platform (only name and
// description of the organizations where the user isn't a member).
func ListOrganizations(ctx *context.Context, db *database.Database) {
	list, err := manager(db).ListOrganizations(actor(ctx), userapi.ListOptions(ctx, db))
	reply(ctx, list, err)
}

// SuggestOrganizations is the autocomplete of the organizations.
//
// GET /api/v1/suggest/orgs?q=&limit=&all=
func SuggestOrganizations(ctx *context.Context, db *database.Database) {
	l, err := manager(db).SuggestOrganizations(actor(ctx), userapi.SuggestOptions(ctx, db))
	reply(ctx, l, err)
}

// ListOrganizationBackends returns the backends of the namespaces usable
// by the organization (form of creation of the namespaces).
//
// GET /api/v1/orgs/:org/namespace-backends
func ListOrganizationBackends(ctx *context.Context, db *database.Database) {
	l, err := manager(db).OrganizationBackends(actor(ctx), ctx.Param("org"))
	reply(ctx, l, err)
}

// SetOrganizationBackends sets the backends of the namespaces usable by
// the organization (superadmins).
//
// PUT /api/v1/orgs/:org/namespace-backends
func SetOrganizationBackends(f orgmanager.OrganizationBackendsSpec, ctx *context.Context, db *database.Database) {
	l, err := manager(db).SetOrganizationBackends(actor(ctx), ctx.Param("org"), f)
	reply(ctx, l, err)
}

// ListOrganizationManagers returns the managers of the organization
// (members).
func ListOrganizationManagers(ctx *context.Context, db *database.Database) {
	list, err := manager(db).OrganizationManagers(actor(ctx), ctx.Param("org"))
	reply(ctx, list, err)
}

// ListOrganizationAudit returns the audit trail of the organization
// (managers).
func ListOrganizationAudit(ctx *context.Context, db *database.Database) {
	q := auditapi.QueryFrom(ctx.Context)
	list, err := manager(db).OrganizationAudit(actor(ctx), ctx.Param("org"), q)
	reply(ctx, list, err)
}

// createOrganization creates the organization with the default quotas.
func createOrganization(h *api.Handler, f OrganizationForm, ctx *context.Context, db *database.Database) {
	org, err := manager(db).CreateOrganization(actor(ctx), f.Name, f.Description)
	if err != nil {
		reply(ctx, nil, err)
		return
	}
	if err := quotas.OnOrganizationCreated(ctx.Request().Context(), h, org); err != nil {
		reply(ctx, nil, err)
		return
	}
	ctx.APICreationSuccess(org.ID, "organization")
}

func ShowOrganization(ctx *context.Context, db *database.Database) {
	org, err := manager(db).ShowOrganizationView(actor(ctx), ctx.Param("org"))
	reply(ctx, org, err)
}

// deleteOrganization removes the organization and its quotas.
func deleteOrganization(h *api.Handler, ctx *context.Context, db *database.Database) {
	org, err := manager(db).GetOrganization(ctx.Param("org"))
	if err == nil {
		err = manager(db).DeleteOrganization(actor(ctx), ctx.Param("org"))
	}
	if err == nil {
		err = quotas.OnDeleted(ctx.Request().Context(), h, quota.KindOrg, org.ID)
	}
	reply(ctx, nil, err)
}

// user returns the user of the form (id or name).
func (f MemberForm) user() string {
	if f.User != "" {
		return f.User
	}
	return f.UserID
}

func SetOrganizationMember(f MemberForm, ctx *context.Context, db *database.Database) {
	org, err := manager(db).SetOrganizationRole(actor(ctx), ctx.Param("org"), f.user(), f.Role)
	reply(ctx, org, err)
}

func ListProjects(ctx *context.Context, db *database.Database) {
	projects, err := manager(db).VisibleProjects(actor(ctx), ctx.Param("org"))
	reply(ctx, projects, err)
}

func CreateProject(f orgmanager.ProjectSpec, ctx *context.Context, db *database.Database) {
	p, err := manager(db).CreateProject(actor(ctx), ctx.Param("org"), f)
	if err != nil {
		reply(ctx, nil, err)
		return
	}
	ctx.APICreationSuccess(p.ID, "project")
}

func ShowProject(ctx *context.Context, db *database.Database) {
	p, err := manager(db).ShowProject(actor(ctx), ctx.Param("org"), ctx.Param("project"))
	reply(ctx, p, err)
}

func UpdateProject(f orgmanager.ProjectSpec, ctx *context.Context, db *database.Database) {
	p, err := manager(db).UpdateProject(actor(ctx), ctx.Param("org"), ctx.Param("project"), f)
	reply(ctx, p, err)
}

func DeleteProject(ctx *context.Context, db *database.Database) {
	reply(ctx, nil, manager(db).DeleteProject(actor(ctx), ctx.Param("org"), ctx.Param("project")))
}

func SetProjectMember(f MemberForm, ctx *context.Context, db *database.Database) {
	p, err := manager(db).SetProjectRole(actor(ctx), ctx.Param("org"),
		ctx.Param("project"), f.user(), f.Role)
	reply(ctx, p, err)
}

func ProjectResource(f ResourceForm, ctx *context.Context, db *database.Database) {
	var link bool
	switch f.Action {
	case "", "link":
		link = true
	case "unlink":
		link = false
	default:
		reply(ctx, nil, errors.Join(orgmanager.ErrInvalid, errors.New("invalid action "+f.Action)))
		return
	}
	p, err := manager(db).LinkResource(actor(ctx), ctx.Param("org"),
		ctx.Param("project"), f.Kind, f.ID, link)
	reply(ctx, p, err)
}

func ListOrganizationACLs(ctx *context.Context, db *database.Database) {
	list, err := manager(db).OrganizationACLs(actor(ctx), ctx.Param("org"))
	reply(ctx, list, err)
}

func ShowACL(ctx *context.Context, db *database.Database) {
	v, err := manager(db).ShowACL(actor(ctx), ctx.Param("kind"), ctx.Param("resource"))
	reply(ctx, v, err)
}

func SetACL(f orgmanager.ACLSpec, ctx *context.Context, db *database.Database) {
	a, err := manager(db).SetACL(actor(ctx), ctx.Param("kind"), ctx.Param("resource"), f)
	reply(ctx, a, err)
}

func DeleteACL(ctx *context.Context, db *database.Database) {
	reply(ctx, nil, manager(db).DeleteACL(actor(ctx), ctx.Param("kind"), ctx.Param("resource")))
}

// ListProjectTasks returns the tasks of the project (project readers).
func ListProjectTasks(ctx *context.Context, db *database.Database) {
	p, err := manager(db).ShowProject(actor(ctx), ctx.Param("org"), ctx.Param("project"))
	if err != nil {
		reply(ctx, nil, err)
		return
	}
	list, err := db.Driver.GetTasksByProject(p.ID)
	reply(ctx, list, err)
}

// ListProjectPipelines returns the pipelines of the project (project readers).
func ListProjectPipelines(ctx *context.Context, db *database.Database) {
	p, err := manager(db).ShowProject(actor(ctx), ctx.Param("org"), ctx.Param("project"))
	if err != nil {
		reply(ctx, nil, err)
		return
	}
	list, err := db.Driver.GetPipelinesByProject(p.ID)
	reply(ctx, list, err)
}
