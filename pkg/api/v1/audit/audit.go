/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package auditapi exposes the audit trail of the operations (see
// pkg/audit).
package auditapi

import (
	"strconv"

	echo "github.com/labstack/echo/v5"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
)

// Register registers the routes of the module.
func Register(h *api.Handler) {
	v1.Schema.GetAuditRoute("show_all").ToEcho(h.Group(), List(h), common.SignIn)
}

// QueryFrom returns the filter of the trail from the query parameters.
func QueryFrom(c *echo.Context) audit.Query {
	q := audit.Query{
		UserID:     c.QueryParam("user_id"),
		Action:     c.QueryParam("action"),
		Source:     c.QueryParam("source"),
		Resource:   c.QueryParam("resource"),
		ResourceID: c.QueryParam("resource_id"),
		TaskID:     c.QueryParam("task_id"),
		Search:     c.QueryParam("search"),
	}
	q.Page, _ = strconv.Atoi(c.QueryParam("page"))
	q.PageSize, _ = strconv.Atoi(c.QueryParam("page_size"))
	return q
}

// List returns the audit trail: superadmins all the events, the other
// users their operations.
//
// GET /api/v1/audit
func List(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().AuditTrail(common.Actor(c), QueryFrom(c))
		return common.Reply(c, l, err)
	}
}
