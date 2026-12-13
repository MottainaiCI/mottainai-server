/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"strings"
	"time"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// AgentIdentity is the identity of an agent authenticated with an agent
// token of an organization.
type AgentIdentity struct {
	Token *nodes.AgentToken
	// Id of the agent process (header X-Mottainai-Node-Id).
	NodeID string
	// Node registered with the token and the node id. It's nil before the
	// first registration.
	Node *nodes.Node
}

// OrgID returns the organization of the agent.
func (a *AgentIdentity) OrgID() string {
	if a == nil || a.Token == nil {
		return ""
	}
	return a.Token.OrgID
}

// agentCredentials returns the agent token of the request. Only the
// Authorization header is accepted: the token never goes in the URL.
func agentCredentials(authHeader string) (string, bool) {
	f := strings.Fields(authHeader)
	if len(f) == 2 && strings.EqualFold(f[0], nodes.AgentAuthScheme) {
		return f[1], true
	}
	return "", false
}

// SignedInAgent authenticates the agent of the request. It returns nil if
// the request doesn't use an agent token or if the token isn't valid.
func SignedInAgent(authHeader, nodeID string, d database.DatabaseDriver) *AgentIdentity {
	raw, ok := agentCredentials(authHeader)
	if !ok {
		return nil
	}
	id, secret, err := nodes.ParseAgentToken(raw)
	if err != nil {
		return nil
	}
	t, err := d.GetAgentToken(id)
	if err != nil || t == nil {
		return nil
	}
	if err := t.Verify(secret, time.Now().UTC()); err != nil {
		return nil
	}
	ans := &AgentIdentity{Token: t, NodeID: strings.TrimSpace(nodeID)}
	if ans.NodeID != "" {
		if n, err := d.GetNode(nodes.NodeDocID(t.ID, ans.NodeID)); err == nil && n.TokenID == t.ID {
			ans.Node = &n
		}
	}
	return ans
}

// IsAgent returns true if the request is done by an authenticated agent.
func (c *Context) IsAgent() bool { return c.Agent != nil && c.Agent.Token != nil }

// CheckAgentNode returns true if the agent has a registered node. It
// writes the response on failure.
func (c *Context) CheckAgentNode() bool {
	if c.IsAgent() && c.Agent.Node != nil {
		return true
	}
	c.NoPermission()
	return false
}

// TaskOrgID returns the organization of the project of the task.
func TaskOrgID(d database.DatabaseDriver, t *task.Task) string {
	if t == nil || t.ProjectID == "" {
		return ""
	}
	p, err := d.GetProject(t.ProjectID)
	if err != nil {
		return ""
	}
	return p.OrgID
}

// AgentCanAccessTask returns true if the task belongs to a project of the
// organization of the agent allowed by its token (projects override) and
// it's assigned to the node of the agent: the task is in a queue of the
// node or it's running on the node.
func (c *Context) AgentCanAccessTask(t *task.Task) bool {
	if !c.IsAgent() || c.Agent.Node == nil || t == nil || t.ID == "" {
		return false
	}
	d := database.Instance().Driver
	org := TaskOrgID(d, t)
	if org == "" || org != c.Agent.OrgID() || c.Agent.Node.OrgID != org {
		return false
	}
	// The projects override of the token.
	if !c.Agent.Token.AllowsProject(t.ProjectID) {
		return false
	}
	if t.Node != "" {
		return t.Node == c.Agent.Node.ID
	}
	nq, err := d.GetNodeQueuesByKey(c.Agent.Node.TokenID, c.Agent.Node.NodeID)
	if err != nil {
		return false
	}
	for _, tasks := range nq.Queues {
		for _, id := range tasks {
			if id == t.ID {
				return true
			}
		}
	}
	return false
}

// AgentCanReadTaskArtefacts returns true if the agent can download the
// artefacts of the task (e.g. the root task of the task in execution):
// the task must belong to a project of the organization of the agent.
func (c *Context) AgentCanReadTaskArtefacts(t *task.Task) bool {
	if !c.IsAgent() || c.Agent.Node == nil || t == nil || t.ID == "" {
		return false
	}
	org := TaskOrgID(database.Instance().Driver, t)
	return org != "" && org == c.Agent.OrgID()
}

// AgentCanReadNamespace returns true if the agent can download the
// namespace: the namespace belongs to the organization of the agent or
// it's public.
func (c *Context) AgentCanReadNamespace(id string) bool {
	if !c.IsAgent() || c.Agent.Node == nil || id == "" {
		return false
	}
	db := database.Instance()
	n, err := orgmanager.NewManager(db.Driver).LookupNamespace(id, orgmanager.RefContext{})
	if err != nil {
		return false
	}
	return n.OrgID == c.Agent.OrgID() || n.IsPublic()
}
