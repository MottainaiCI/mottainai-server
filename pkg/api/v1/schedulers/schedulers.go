/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package schedulers is the API of the schedulers: the schedulers send
// an heartbeat with the queues that they monitor and receive the queues
// to monitor; the managers of the organization see the schedulers and
// remap their queues at runtime.
package schedulers

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
)

// Register registers the routes of the schedulers.
func Register(h *api.Handler) {
	g := h.Group()
	s := v1.Schema.GetSchedulerRoute
	s("heartbeat").ToEcho(g, Heartbeat(h), common.SignIn)
	s("show_all").ToEcho(g, ListAll(h), common.SignIn, common.Admin)

	r := v1.Schema.GetOrganizationRoute
	r("scheduler_show_all").ToEcho(g, List(h), common.SignIn)
	r("scheduler_show").ToEcho(g, Show(h), common.SignIn)
	r("scheduler_delete").ToEcho(g, Delete(h), common.SignIn)
	r("scheduler_queues_set").ToEcho(g, SetQueues(h), common.SignIn)
	r("scheduler_queues_clear").ToEcho(g, ClearQueues(h), common.SignIn)
}

// Heartbeat registers the scheduler and returns the queues to monitor.
//
// PUT /api/v1/schedulers/:id
func Heartbeat(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		hb, err := common.BindJSON[queues.SchedulerHeartbeat](c)
		if err != nil {
			return common.Error(c, err)
		}
		a, err := h.Manager().SchedulerHeartbeat(common.Actor(c), c.Param("id"), hb)
		if err == nil {
			a.DefaultQueue = "general"
			if q, serr := h.DB().Driver.GetSettingByKey(setting.SYSTEM_TASKS_DEFAULT_QUEUE); serr == nil && q.Value != "" {
				a.DefaultQueue = q.Value
			}
		}
		return common.Reply(c, a, err)
	}
}

// ListAll returns the schedulers of all the organizations (superadmin).
//
// GET /api/v1/schedulers
func ListAll(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := h.Manager().AllSchedulers(common.Actor(c))
		return common.Reply(c, list, err)
	}
}

// List returns the schedulers of the organization with the queues that
// they monitor.
//
// GET /api/v1/orgs/:org/schedulers
func List(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := h.Manager().ListSchedulers(common.Actor(c), c.Param("org"))
		return common.Reply(c, list, err)
	}
}

// Show returns a scheduler of the organization.
//
// GET /api/v1/orgs/:org/schedulers/:id
func Show(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		s, err := h.Manager().ShowScheduler(common.Actor(c), c.Param("org"), c.Param("id"))
		return common.Reply(c, s, err)
	}
}

// Delete removes the registration of a scheduler.
//
// DELETE /api/v1/orgs/:org/schedulers/:id
func Delete(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return common.Reply(c, nil, h.Manager().DeleteScheduler(common.Actor(c), c.Param("org"), c.Param("id")))
	}
}

// SetQueues remaps the queues monitored by the scheduler: the scheduler
// applies them at the next heartbeat.
//
// PUT /api/v1/orgs/:org/schedulers/:id/queues
func SetQueues(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[queues.SchedulerQueues](c)
		if err != nil {
			return common.Error(c, err)
		}
		s, err := h.Manager().SetSchedulerQueues(common.Actor(c), c.Param("org"), c.Param("id"), spec)
		return common.Reply(c, s, err)
	}
}

// ClearQueues restores the queues of the configuration of the
// scheduler.
//
// DELETE /api/v1/orgs/:org/schedulers/:id/queues
func ClearQueues(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		s, err := h.Manager().ClearSchedulerQueues(common.Actor(c), c.Param("org"), c.Param("id"))
		return common.Reply(c, s, err)
	}
}
