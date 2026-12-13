/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package instances is the API (superadmin) of the history of the
// server instances.
package instances

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	srvinstances "github.com/MottainaiCI/mottainai-server/pkg/instances"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"

	echo "github.com/labstack/echo/v5"
)

// Register registers the routes of the module.
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetInstanceRoute
	r("show_all").ToEcho(g, List(h), common.SignIn, common.Admin)
	r("show").ToEcho(g, Show(h), common.SignIn, common.Admin)
	r("delete").ToEcho(g, Delete(h), common.SignIn, common.Admin)
}

// List returns the server instances, newest first, without the
// configuration.
//
// GET /api/v1/instances?hostname=&service=&status=
func List(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := srvinstances.List(h.DB().Driver, srvinstances.Filter{
			Hostname: c.QueryParam("hostname"),
			Service:  c.QueryParam("service"),
			Status:   c.QueryParam("status"),
		})
		return common.Reply(c, list, err)
	}
}

// Show returns a server instance with its configuration.
//
// GET /api/v1/instances/:id
func Show(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		i, err := srvinstances.Get(h.DB().Driver, c.Param("id"))
		if err == nil && i == nil {
			err = orgmanager.ErrNotFound
		}
		return common.Reply(c, i, err)
	}
}

// Delete removes an instance from the history (not the alive ones).
//
// DELETE /api/v1/instances/:id
func Delete(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		found, alive, err := srvinstances.Delete(h.DB().Driver, c.Param("id"))
		switch {
		case err != nil:
		case !found:
			err = orgmanager.ErrNotFound
		case alive:
			err = echo.NewHTTPError(409, "the instance is alive")
		}
		return common.Reply(c, nil, err)
	}
}
