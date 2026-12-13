/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apitoken

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})

	g := m.App
	v1.Schema.GetTokenRoute("show").ToEcho(g, context.DB(ShowAll), reqSignIn)
	v1.Schema.GetTokenRoute("create").ToEcho(g, context.DB(Create), reqSignIn)
	v1.Schema.GetTokenRoute("delete").ToEcho(g, context.DBE(Remove), reqSignIn)
	v1.Schema.GetTokenRoute("renew").ToEcho(g, context.FormE(Renew), reqSignIn)
}
