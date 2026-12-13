/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package userapi

import (
	"errors"
	"strconv"

	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

func UpdateUser(opts user.UserForm, ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	// TODO: Add check of the user in session and his
	// permission.

	u, err := db.Driver.GetUser(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	if len(opts.Email) > 0 {
		u.Email = opts.Email
	}
	if len(opts.Name) > 0 && opts.Name != u.Name {
		// The name of the users is unique in the platform.
		if other, err := db.Driver.GetUserByName(opts.Name); err == nil && other.ID != "" && other.ID != u.ID {
			ctx.APIActionFailed(id, "user", "the name "+opts.Name+" is already used", "", 409)
			return errors.New("user name already used")
		}
		u.Name = opts.Name
	}
	if len(opts.Password) > 0 {
		u.Password = opts.Password
		if err := u.SaltPassword(); err != nil {
			ctx.ServerError("Failed to hash the password", err)
			return err
		}
	}

	err = db.Driver.UpdateUser(id, u.ToMap())
	if err != nil {
		ctx.APIActionFailed("", "", err.Error(), "", 404)
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func SetAdmin(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	u, err := db.Driver.GetUser(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	u.MakeAdmin()

	err = db.Driver.UpdateUser(id, u.ToMap())
	if err != nil {
		ctx.NotFound()
		return err
	}

	return nil
}

func SetAdminUser(ctx *context.Context, db *database.Database) error {
	err := SetAdmin(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

// ErrLastSuperAdmin is returned removing the last superadmin.
var ErrLastSuperAdmin = errors.New("at least one superadmin is required")

// UnSetAdmin removes the superadmin profile. The last superadmin can't
// be removed.
func UnSetAdmin(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	u, err := db.Driver.GetUser(id)
	if err != nil {
		ctx.NotFound()
		return err
	}
	if u.IsAdmin() && CountSuperAdmins(db) <= 1 {
		ctx.APIActionFailed(id, "user", ErrLastSuperAdmin.Error(), "", 409)
		return ErrLastSuperAdmin
	}

	u.RemoveAdmin()

	err = db.Driver.UpdateUser(id, u.ToMap())
	if err != nil {
		ctx.NotFound()
		return err
	}
	return nil
}

func UnSetAdminUser(ctx *context.Context, db *database.Database) error {
	err := UnSetAdmin(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func Delete(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	user, err := db.Driver.GetUser(id)
	if err != nil {
		ctx.NotFound()
		return err
	}
	if user.IsAdmin() && CountSuperAdmins(db) <= 1 {
		return ErrLastSuperAdmin
	}

	tokens, _ := db.Driver.GetTokensByUserID(user.ID)

	for _, t := range tokens {
		db.Driver.DeleteToken(t.ID)
	}

	err = db.Driver.DeleteUser(id)
	if err != nil {
		ctx.NotFound()
		return err
	}
	return nil
}

func DeleteUser(ctx *context.Context, db *database.Database) error {

	err := Delete(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

// CountSuperAdmins returns the number of superadmins.
func CountSuperAdmins(db *database.Database) int {
	n := 0
	for _, u := range db.Driver.AllUsers() {
		if u.IsAdmin() {
			n++
		}
	}
	return n
}

// ListUsers returns the users visible by the user: all for the
// superadmins, the members of the managed organizations for the
// managers; the other users can't list the users.
//
// GET /api/v1/users?page=&page_size=&search= (paginated; in community
// mode the managers get the directory of all the users).
func ListUsers(c *context.Context, db *database.Database) {
	list, err := orgmanager.NewManager(db.Driver).ListUsers(c.Actor(), ListOptions(c, db), db.Driver.AllUsers)
	if err != nil {
		c.NoPermission()
		return
	}
	c.JSON(200, list)
}

// ListOptions returns the options of the paginated lists from the query
// (page, page_size, search, all) and the community mode.
func ListOptions(c *context.Context, db *database.Database) orgmanager.ListOptions {
	opts := orgmanager.ListOptions{Search: c.QueryParam("search"), Directory: c.QueryParam("all") == "true"}
	opts.Page, _ = strconv.Atoi(c.QueryParam("page"))
	opts.PageSize, _ = strconv.Atoi(c.QueryParam("page_size"))
	cMode, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	opts.Community = cMode.Value == "true"
	return opts
}

// SuggestOptions returns the options of the autocomplete from the query
// (q, limit, all).
func SuggestOptions(c *context.Context, db *database.Database) orgmanager.SuggestOptions {
	o := orgmanager.SuggestOptions{Query: c.QueryParam("q"), Directory: c.QueryParam("all") == "true"}
	o.Limit, _ = strconv.Atoi(c.QueryParam("limit"))
	o.Community = ListOptions(c, db).Community
	return o
}

// SuggestUsers is the autocomplete of the users.
//
// GET /api/v1/suggest/users?q=&limit=
func SuggestUsers(c *context.Context, db *database.Database) {
	l, err := orgmanager.NewManager(db.Driver).SuggestUsers(c.Actor(), SuggestOptions(c, db), db.Driver.AllUsers)
	if err != nil {
		c.NoPermission()
		return
	}
	c.JSON(200, l)
}

// ShowUser returns an user visible by the user (himself, the members of
// the managed organizations or all for the superadmins). The users that
// aren't visible aren't found.
func ShowUser(c *context.Context, db *database.Database) {
	id := c.Param("id")
	if !orgmanager.NewManager(db.Driver).CanSeeUser(c.Actor(), id) {
		c.NotFound()
		return
	}
	u, err := db.Driver.GetUser(id)
	if err != nil || u.ID == "" {
		c.NotFound()
		return
	}
	u.Sanitize()
	c.JSON(200, u)
}

func CreateUser(ctx *context.Context, db *database.Database, opts user.UserForm) error {
	var u *user.User = &user.User{
		Name:     opts.Name,
		Email:    opts.Email,
		Password: opts.Password,
		// The superadmin profile is given with set_admin, the manager
		// profile is automatic (manager of an organization).
		Admin:   "no",
		Manager: "no",
	}

	r, err := db.Driver.InsertAndSaltUser(u)
	if err != nil {
		return err
	}

	ctx.APICreationSuccess(r, "user")
	return nil
}

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})
	reqAdmin := context.Toggle(&context.ToggleOptions{AdminRequired: true})

	g := m.App
	// Visibility by role: superadmins all, managers the members of their
	// organizations, the other users only themselves.
	v1.Schema.GetUserRoute("show_all").ToEcho(g, context.DB(ListUsers), reqSignIn)
	v1.Schema.GetUserRoute("show").ToEcho(g, context.DB(ShowUser), reqSignIn)
	v1.Schema.GetUserRoute("suggest").ToEcho(g, context.DB(SuggestUsers), reqSignIn)
	v1.Schema.GetUserRoute("set_admin").ToEcho(g, context.DBE(SetAdminUser), reqSignIn, reqAdmin)
	v1.Schema.GetUserRoute("unset_admin").ToEcho(g, context.DBE(UnSetAdminUser), reqSignIn, reqAdmin)

	v1.Schema.GetUserRoute("delete").ToEcho(g, context.DBE(DeleteUser), reqSignIn, reqAdmin)
	v1.Schema.GetUserRoute("create").ToEcho(g, context.DBFormE(CreateUser), reqSignIn, reqAdmin)
	v1.Schema.GetUserRoute("edit").ToEcho(g, context.FormE(UpdateUser), reqSignIn, reqAdmin)
}
