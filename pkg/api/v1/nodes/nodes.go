/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodesapi

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})
	reqManager := context.Toggle(&context.ToggleOptions{ManagerRequired: true})
	// Only the agents authenticated with an agent token: the
	// handlers reject the users.
	reqAgent := context.Toggle(&context.ToggleOptions{AgentAllowed: true})

	g := m.App
	// The managers see and manage the nodes of their organizations, the
	// superadmins all the nodes (see also /api/orgs/:org/nodes).
	v1.Schema.GetNodeRoute("show_all").ToEcho(g, context.DB(ShowAll), reqSignIn, reqManager)
	v1.Schema.GetNodeRoute("show").ToEcho(g, context.DB(Show), reqSignIn, reqManager)
	v1.Schema.GetNodeRoute("delete").ToEcho(g, context.DBE(Remove), reqSignIn, reqManager)

	// Agent API
	v1.Schema.GetNodeRoute("self_tasks").ToEcho(g, context.DB(SelfTasks), reqAgent)
	v1.Schema.GetNodeRoute("register").ToEcho(g, context.Form(RegisterNode), reqAgent)
}
