/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	token "github.com/MottainaiCI/mottainai-server/pkg/token"
	"sort"
	"strings"
	"time"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
)

// AgentStore is the subset of the database driver used to manage the
// agent tokens and the nodes of the organizations.
type AgentStore interface {
	GetAgentToken(id string) (*nodes.AgentToken, error)
	UpsertAgentToken(t *nodes.AgentToken) error
	DeleteAgentToken(id string) error
	GetAgentTokensByOrg(orgID string) ([]nodes.AgentToken, error)

	GetNode(docID string) (nodes.Node, error)
	UpsertNode(n *nodes.Node) error
	DeleteNode(docID string) error
	GetNodesByOrg(orgID string) ([]nodes.Node, error)
	GetNodesByToken(tokenID string) ([]nodes.Node, error)

	GetNodeQueuesByKey(akey, nodeid string) (queues.NodeQueues, error)
	DeleteNodeQueues(docId string) error
}

// AgentTokenSpec is the request to create an agent token.
type AgentTokenSpec struct {
	Name        string `json:"name" form:"name"`
	Description string `json:"description" form:"description"`
	// Optional expiration: a duration (e.g. 720h, 30d) or a RFC3339 date.
	Expires string `json:"expires,omitempty" form:"expires"`
}

// AgentTokenCreated is the result of the creation of a token: the token
// in clear is returned only here.
type AgentTokenCreated struct {
	nodes.AgentToken
	Token string `json:"token"`
}

// QueuesSpec is the request to override the queues of the agents.
type QueuesSpec struct {
	Queues      map[string]int `json:"queues"`
	Concurrency int            `json:"concurrency"`
}

func (s *QueuesSpec) toConfig(a Actor) (*nodes.QueuesConfig, error) {
	if s == nil {
		return nil, wrap(ErrInvalid, "missing queues")
	}
	q := &nodes.QueuesConfig{
		Queues:      map[string]int{},
		Concurrency: s.Concurrency,
		UpdatedBy:   a.ID,
		UpdatedTime: time.Now().UTC().Format(time.RFC3339),
	}
	for k, v := range s.Queues {
		q.Queues[strings.TrimSpace(k)] = v
	}
	if err := q.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	return q, nil
}

// ParseExpires converts the expiration in input to a RFC3339 date. It
// accepts a duration (with the "d" suffix for days) or a RFC3339 date.
// An empty string means no expiration.
func ParseExpires(s string, now time.Time) (string, error) {
	exp, err := token.ParseExpires(s, now)
	if err != nil {
		return "", wrap(ErrInvalid, "%s", err.Error())
	}
	return exp, nil
}

// orgForAgents returns the organization if the actor can read (admin
// false) or administer (admin true) its agents.
func (m *Manager) orgForAgents(a Actor, orgName string, admin bool) (*organization.Organization, AgentStore, error) {
	s := AgentStore(m.Driver)
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, nil, err
	}
	if (a.ID == "" && !a.SysAdmin) || !a.CanManageOrgScope(org.ID) {
		return nil, nil, ErrForbidden
	}
	allowed := a.SysAdmin || org.IsManager(a.ID)
	if !admin && !allowed {
		allowed = org.IsMember(a.ID)
	}
	if !allowed {
		return nil, nil, ErrForbidden
	}
	return org, s, nil
}

func (m *Manager) getOrgToken(s AgentStore, org *organization.Organization, id string) (*nodes.AgentToken, error) {
	t, err := s.GetAgentToken(id)
	if err != nil {
		return nil, err
	}
	if t == nil || t.OrgID != org.ID {
		return nil, wrap(ErrNotFound, "agent token %s", id)
	}
	return t, nil
}

func (m *Manager) getOrgNode(s AgentStore, org *organization.Organization, id string) (*nodes.Node, error) {
	n, err := s.GetNode(id)
	if err != nil || n.ID == "" || n.OrgID != org.ID {
		return nil, wrap(ErrNotFound, "node %s", id)
	}
	return &n, nil
}

// ---------------------------------------------------------------------
// Agent tokens
// ---------------------------------------------------------------------

// CreateAgentToken creates a token of the organization. The token in
// clear is returned only by this call.
func (m *Manager) CreateAgentToken(a Actor, orgName string, spec AgentTokenSpec) (*AgentTokenCreated, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return nil, wrap(ErrInvalid, "missing token name")
	}
	list, err := s.GetAgentTokensByOrg(org.ID)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		if t.Name == name {
			return nil, wrap(ErrConflict, "agent token %s", name)
		}
	}
	now := time.Now().UTC()
	exp, err := ParseExpires(spec.Expires, now)
	if err != nil {
		return nil, err
	}

	t, secret, err := nodes.GenerateAgentToken(org.ID, name)
	if err != nil {
		return nil, err
	}
	t.Description = spec.Description
	t.CreatedBy = a.ID
	t.ExpiresAt = exp
	if err := s.UpsertAgentToken(t); err != nil {
		return nil, err
	}
	return &AgentTokenCreated{AgentToken: t.Public(), Token: secret}, nil
}

func (m *Manager) ListAgentTokens(a Actor, orgName string) ([]nodes.AgentToken, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	list, err := s.GetAgentTokensByOrg(org.ID)
	if err != nil {
		return nil, err
	}
	ans := make([]nodes.AgentToken, 0, len(list))
	for _, t := range list {
		ans = append(ans, t.Public())
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Name < ans[j].Name })
	return ans, nil
}

func (m *Manager) ShowAgentToken(a Actor, orgName, id string) (*nodes.AgentToken, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	t, err := m.getOrgToken(s, org, id)
	if err != nil {
		return nil, err
	}
	p := t.Public()
	return &p, nil
}

// RevokeAgentToken disables the token: the agents that use it are
// rejected from the next request.
func (m *Manager) RevokeAgentToken(a Actor, orgName, id string) (*nodes.AgentToken, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	t, err := m.getOrgToken(s, org, id)
	if err != nil {
		return nil, err
	}
	t.Revoked = true
	if err := s.UpsertAgentToken(t); err != nil {
		return nil, err
	}
	p := t.Public()
	return &p, nil
}

// SetAgentTokenExpiration changes the expiration of a token: a duration
// (e.g. 720h, 90d), a RFC3339 date or "never". An expired token could be
// renewed (a revoked token can't).
func (m *Manager) SetAgentTokenExpiration(a Actor, orgName, id, expires string) (*nodes.AgentToken, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	t, err := m.getOrgToken(s, org, id)
	if err != nil {
		return nil, err
	}
	if t.Revoked {
		return nil, wrap(ErrInvalid, "the agent token %s is revoked", t.Name)
	}
	expires = strings.TrimSpace(expires)
	exp := ""
	switch expires {
	case "":
		return nil, wrap(ErrInvalid, "missing expiration (a duration, a RFC3339 date or never)")
	case token.NeverExpires:
	default:
		if exp, err = ParseExpires(expires, time.Now().UTC()); err != nil {
			return nil, err
		}
	}
	t.ExpiresAt = exp
	if err := s.UpsertAgentToken(t); err != nil {
		return nil, err
	}
	p := t.Public()
	return &p, nil
}

// DeleteAgentToken removes the token with the nodes registered with it.
func (m *Manager) DeleteAgentToken(a Actor, orgName, id string) error {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return err
	}
	t, err := m.getOrgToken(s, org, id)
	if err != nil {
		return err
	}
	list, err := s.GetNodesByToken(t.ID)
	if err != nil {
		return err
	}
	for i := range list {
		if err := m.deleteNode(s, &list[i]); err != nil {
			return err
		}
	}
	return s.DeleteAgentToken(t.ID)
}

// SetAgentTokenQueues sets (spec != nil) or clears (spec == nil) the
// queues override of the token and recalculates the effective queues
// of its nodes.
func (m *Manager) SetAgentTokenQueues(a Actor, orgName, id string, spec *QueuesSpec) (*nodes.AgentToken, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	t, err := m.getOrgToken(s, org, id)
	if err != nil {
		return nil, err
	}
	t.QueuesOverride = nil
	if spec != nil {
		if t.QueuesOverride, err = spec.toConfig(a); err != nil {
			return nil, err
		}
	}
	if err := s.UpsertAgentToken(t); err != nil {
		return nil, err
	}

	list, err := s.GetNodesByToken(t.ID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].ApplyQueues(t)
		if err := s.UpsertNode(&list[i]); err != nil {
			return nil, err
		}
	}
	p := t.Public()
	return &p, nil
}

// SetAgentTokenProjects sets (projects not nil) or clears (nil) the
// projects that the nodes of the token can run: the projects are names
// (or ids) of the organization. The nodes of the token are updated.
func (m *Manager) SetAgentTokenProjects(a Actor, orgName, id string, projects []string) (*nodes.AgentToken, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	t, err := m.getOrgToken(s, org, id)
	if err != nil {
		return nil, err
	}
	t.ProjectsOverride = nil
	if projects != nil {
		if len(projects) == 0 {
			return nil, wrap(ErrInvalid, "at least one project is required (clear the override to allow all the projects)")
		}
		ids := []string{}
		seen := map[string]bool{}
		for _, ref := range projects {
			p, err := m.Driver.GetProjectByName(org.ID, ref)
			if err != nil || p.ID == "" {
				pp := m.loadProject(ref)
				if pp == nil || pp.OrgID != org.ID {
					return nil, wrap(ErrInvalid, "project %s not found in the organization %s", ref, org.Name)
				}
				p = *pp
			}
			if !seen[p.ID] {
				seen[p.ID] = true
				ids = append(ids, p.ID)
			}
		}
		t.ProjectsOverride = &nodes.ProjectsConfig{Projects: ids, UpdatedBy: a.ID, UpdatedTime: now()}
	}
	if err := s.UpsertAgentToken(t); err != nil {
		return nil, err
	}
	list, err := s.GetNodesByToken(t.ID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].ApplyQueues(t)
		if err := s.UpsertNode(&list[i]); err != nil {
			return nil, err
		}
	}
	p := t.Public()
	return &p, nil
}

// ---------------------------------------------------------------------
// Nodes
// ---------------------------------------------------------------------

// ListNodes returns the nodes of the organization (members).
func (m *Manager) ListNodes(a Actor, orgName string) ([]nodes.Node, error) {
	org, s, err := m.orgForAgents(a, orgName, false)
	if err != nil {
		return nil, err
	}
	list, err := s.GetNodesByOrg(org.ID)
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Hostname != list[j].Hostname {
			return list[i].Hostname < list[j].Hostname
		}
		return list[i].ID < list[j].ID
	})
	return list, nil
}

func (m *Manager) ShowNode(a Actor, orgName, id string) (*nodes.Node, error) {
	org, s, err := m.orgForAgents(a, orgName, false)
	if err != nil {
		return nil, err
	}
	return m.getOrgNode(s, org, id)
}

func (m *Manager) deleteNode(s AgentStore, n *nodes.Node) error {
	nq, err := s.GetNodeQueuesByKey(n.TokenID, n.NodeID)
	if err == nil && nq.ID != "" {
		if err := s.DeleteNodeQueues(nq.ID); err != nil {
			return err
		}
	}
	_ = m.DeleteNodeRemotes(n.ID)
	return s.DeleteNode(n.ID)
}

// DeleteNode removes the node and its node queue. An agent still running
// registers again on the next keepalive.
func (m *Manager) DeleteNode(a Actor, orgName, id string) error {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return err
	}
	n, err := m.getOrgNode(s, org, id)
	if err != nil {
		return err
	}
	return m.deleteNode(s, n)
}

// SetNodeQueues sets (spec != nil) or clears (spec == nil) the queues
// override of the node. The agent applies it on the next keepalive.
func (m *Manager) SetNodeQueues(a Actor, orgName, id string, spec *QueuesSpec) (*nodes.Node, error) {
	org, s, err := m.orgForAgents(a, orgName, true)
	if err != nil {
		return nil, err
	}
	n, err := m.getOrgNode(s, org, id)
	if err != nil {
		return nil, err
	}
	n.QueuesOverride = nil
	if spec != nil {
		if n.QueuesOverride, err = spec.toConfig(a); err != nil {
			return nil, err
		}
	}
	t, err := s.GetAgentToken(n.TokenID)
	if err != nil {
		return nil, err
	}
	n.ApplyQueues(t)
	if err := s.UpsertNode(n); err != nil {
		return nil, err
	}
	return n, nil
}
