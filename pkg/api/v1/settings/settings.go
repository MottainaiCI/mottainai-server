/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package settingsapi

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

type Setting struct {
	Key   string `form:"key"`
	Value string `form:"value"`
}

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})
	reqAdmin := context.Toggle(&context.ToggleOptions{AdminRequired: true})

	g := m.App
	v1.Schema.GetSettingRoute("show_all").ToEcho(g, context.DB(ShowAll), reqSignIn, reqAdmin)
	v1.Schema.GetSettingRoute("create").ToEcho(g, context.DBFormE(APICreate), reqSignIn, reqAdmin)
	v1.Schema.GetSettingRoute("remove").ToEcho(g, context.DBE(func(c *context.Context, db *database.Database) error {
		return APIRemove(db, c)
	}), reqSignIn, reqAdmin)
	v1.Schema.GetSettingRoute("update").ToEcho(g, context.DBFormE(APIUpdate), reqSignIn, reqAdmin)
}
