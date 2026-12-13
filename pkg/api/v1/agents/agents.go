/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package agents is the API of the agents of the organizations: the
// agent tokens and the agents (nodes) registered with them. The
// managers of the organization see the agents and manage the queues
// that they support.
package agents

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"

	echo "github.com/labstack/echo/v5"
)

// Register registers the routes of agent tokens and agents.
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetOrganizationRoute

	r("agent_token_show_all").ToEcho(g, ListAgentTokens(h), common.SignIn)
	r("agent_token_create").ToEcho(g, CreateAgentToken(h), common.SignIn)
	r("agent_token_show").ToEcho(g, ShowAgentToken(h), common.SignIn)
	r("agent_token_delete").ToEcho(g, DeleteAgentToken(h), common.SignIn)
	r("agent_token_revoke").ToEcho(g, RevokeAgentToken(h), common.SignIn)
	r("agent_token_expiration").ToEcho(g, SetAgentTokenExpiration(h), common.SignIn)
	r("agent_token_queues_set").ToEcho(g, SetAgentTokenQueues(h), common.SignIn)
	r("agent_token_queues_clear").ToEcho(g, ClearAgentTokenQueues(h), common.SignIn)
	r("agent_token_projects_set").ToEcho(g, SetAgentTokenProjects(h), common.SignIn)
	r("agent_token_projects_clear").ToEcho(g, ClearAgentTokenProjects(h), common.SignIn)

	r("node_show_all").ToEcho(g, ListAgents(h), common.SignIn)
	r("node_show").ToEcho(g, ShowAgent(h), common.SignIn)
	r("node_delete").ToEcho(g, DeleteAgent(h), common.SignIn)
	r("node_queues_set").ToEcho(g, SetAgentQueues(h), common.SignIn)
	r("node_queues_clear").ToEcho(g, ClearAgentQueues(h), common.SignIn)
	r("remote_show_all").ToEcho(g, ListRemotes(h), common.SignIn)
	r("node_remotes").ToEcho(g, ListRemotes(h), common.SignIn)
}

// ListRemotes returns the remotes reachable by the agents of the
// organization through the ssh executor (members).
//
// GET /api/v1/orgs/:org/remotes?name=
// GET /api/v1/orgs/:org/agents/:id/remotes
func ListRemotes(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().ListRemotes(common.Actor(c), c.Param("org"), c.Param("id"), c.QueryParam("name"))
		return common.Reply(c, l, err)
	}
}

// ListAgentTokens returns the agent tokens of the organization.
//
// GET /api/v1/orgs/:org/agent-tokens
func ListAgentTokens(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := h.Manager().ListAgentTokens(common.Actor(c), c.Param("org"))
		return common.Reply(c, list, err)
	}
}

// CreateAgentToken creates an agent token: the token in clear is
// returned only here.
//
// POST /api/v1/orgs/:org/agent-tokens
func CreateAgentToken(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.AgentTokenSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		t, err := h.Manager().CreateAgentToken(common.Actor(c), c.Param("org"), spec)
		return common.Reply(c, t, err)
	}
}

// ShowAgentToken returns an agent token.
//
// GET /api/v1/orgs/:org/agent-tokens/:id
func ShowAgentToken(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		t, err := h.Manager().ShowAgentToken(common.Actor(c), c.Param("org"), c.Param("id"))
		return common.Reply(c, t, err)
	}
}

// DeleteAgentToken removes an agent token and its agents.
//
// DELETE /api/v1/orgs/:org/agent-tokens/:id
func DeleteAgentToken(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return common.Reply(c, nil, h.Manager().DeleteAgentToken(common.Actor(c), c.Param("org"), c.Param("id")))
	}
}

// RevokeAgentToken revokes an agent token.
//
// POST /api/v1/orgs/:org/agent-tokens/:id/revoke
func RevokeAgentToken(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		t, err := h.Manager().RevokeAgentToken(common.Actor(c), c.Param("org"), c.Param("id"))
		return common.Reply(c, t, err)
	}
}

// ExpirationSpec is the new expiration of a token.
type ExpirationSpec struct {
	Expires string `json:"expires"`
}

// SetAgentTokenExpiration changes the expiration of an agent token.
//
// PUT /api/v1/orgs/:org/agent-tokens/:id/expiration
func SetAgentTokenExpiration(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[ExpirationSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		t, err := h.Manager().SetAgentTokenExpiration(common.Actor(c), c.Param("org"), c.Param("id"), spec.Expires)
		return common.Reply(c, t, err)
	}
}

// SetAgentTokenQueues overrides the queues of all the agents of the
// token.
//
// PUT /api/v1/orgs/:org/agent-tokens/:id/queues
func SetAgentTokenQueues(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.QueuesSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		t, err := h.Manager().SetAgentTokenQueues(common.Actor(c), c.Param("org"), c.Param("id"), &spec)
		return common.Reply(c, t, err)
	}
}

// ClearAgentTokenQueues removes the override of the queues.
//
// DELETE /api/v1/orgs/:org/agent-tokens/:id/queues
func ClearAgentTokenQueues(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		t, err := h.Manager().SetAgentTokenQueues(common.Actor(c), c.Param("org"), c.Param("id"), nil)
		return common.Reply(c, t, err)
	}
}

// ProjectsSpec is the body of SetAgentTokenProjects.
type ProjectsSpec struct {
	Projects []string `json:"projects"`
}

// SetAgentTokenProjects restricts the nodes of the token to the tasks of
// the projects (names or ids of the organization).
//
// PUT /api/v1/orgs/:org/agent-tokens/:id/projects
func SetAgentTokenProjects(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[ProjectsSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		projects := spec.Projects
		if projects == nil {
			projects = []string{}
		}
		t, err := h.Manager().SetAgentTokenProjects(common.Actor(c), c.Param("org"), c.Param("id"), projects)
		return common.Reply(c, t, err)
	}
}

// ClearAgentTokenProjects removes the projects override: the nodes of
// the token run the tasks of all the projects of the organization.
//
// DELETE /api/v1/orgs/:org/agent-tokens/:id/projects
func ClearAgentTokenProjects(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		t, err := h.Manager().SetAgentTokenProjects(common.Actor(c), c.Param("org"), c.Param("id"), nil)
		return common.Reply(c, t, err)
	}
}

// ListAgents returns the agents of the organization with the queues
// that they support.
//
// GET /api/v1/orgs/:org/agents
func ListAgents(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := h.Manager().ListNodes(common.Actor(c), c.Param("org"))
		return common.Reply(c, list, err)
	}
}

// ShowAgent returns an agent of the organization.
//
// GET /api/v1/orgs/:org/agents/:id
func ShowAgent(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, err := h.Manager().ShowNode(common.Actor(c), c.Param("org"), c.Param("id"))
		return common.Reply(c, n, err)
	}
}

// DeleteAgent removes an agent.
//
// DELETE /api/v1/orgs/:org/agents/:id
func DeleteAgent(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return common.Reply(c, nil, h.Manager().DeleteNode(common.Actor(c), c.Param("org"), c.Param("id")))
	}
}

// SetAgentQueues overrides the queues (and the concurrency) of the
// agent: the agent applies them at the next registration.
//
// PUT /api/v1/orgs/:org/agents/:id/queues
func SetAgentQueues(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.QueuesSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		n, err := h.Manager().SetNodeQueues(common.Actor(c), c.Param("org"), c.Param("id"), &spec)
		return common.Reply(c, n, err)
	}
}

// ClearAgentQueues removes the override of the queues of the agent.
//
// DELETE /api/v1/orgs/:org/agents/:id/queues
func ClearAgentQueues(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, err := h.Manager().SetNodeQueues(common.Actor(c), c.Param("org"), c.Param("id"), nil)
		return common.Reply(c, n, err)
	}
}
