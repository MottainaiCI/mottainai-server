/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apisecret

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
	v1.Schema.GetSecretRoute("show_all").ToEcho(g, context.DB(ShowAll), reqSignIn)
	v1.Schema.GetSecretRoute("create").ToEcho(g, context.DBE(Create), reqSignIn)
	v1.Schema.GetSecretRoute("show").ToEcho(g, context.DBE(ShowSingle), reqSignIn)
	v1.Schema.GetSecretRoute("show_by_name").ToEcho(g, context.DBE(ShowByName), reqSignIn)
	v1.Schema.GetSecretRoute("delete").ToEcho(g, context.DBE(Remove), reqSignIn)
	v1.Schema.GetSecretRoute("set_field").ToEcho(g, context.DBFormE(SetSecretField), reqSignIn)
}
