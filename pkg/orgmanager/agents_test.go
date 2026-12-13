/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"testing"
	"time"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
)

// agentsFixture creates the organization acme with alice owner, bob
// admin, carol member (dave is not a member).
func agentsFixture(t *testing.T) (*Manager, *memStore, map[string]Actor) {
	m, store, u := newManager(t)
	actors := map[string]Actor{}
	for k, v := range u {
		actors[k] = Actor{ID: v}
	}
	if _, err := m.CreateOrganization(actors["alice"], "acme", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateOrganization(actors["dave"], "other", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetOrganizationRole(actors["alice"], "acme", u["bob"], "manager"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetOrganizationRole(actors["alice"], "acme", u["carol"], "member"); err != nil {
		t.Fatal(err)
	}
	return m, store, actors
}

func registerNode(t *testing.T, store *memStore, tok *nodes.AgentToken, nodeID string) *nodes.Node {
	n := &nodes.Node{
		NodeID:           nodeID,
		OrgID:            tok.OrgID,
		TokenID:          tok.ID,
		Hostname:         "host-" + nodeID,
		AgentQueues:      map[string]int{"docker": 1},
		AgentConcurrency: 1,
	}
	stored, _ := store.GetAgentToken(tok.ID)
	n.ApplyQueues(stored)
	if err := store.UpsertNode(n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAgentTokensPermissions(t *testing.T) {
	m, store, a := agentsFixture(t)

	// Members and outsiders can't manage the tokens.
	for _, who := range []string{"carol", "dave"} {
		if _, err := m.CreateAgentToken(a[who], "acme", AgentTokenSpec{Name: "x"}); !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s: expected forbidden, got %v", who, err)
		}
		if _, err := m.ListAgentTokens(a[who], "acme"); !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s: expected forbidden, got %v", who, err)
		}
	}
	if _, err := m.CreateAgentToken(Actor{}, "acme", AgentTokenSpec{Name: "x"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("anonymous: expected forbidden, got %v", err)
	}

	created, err := m.CreateAgentToken(a["bob"], "acme", AgentTokenSpec{Name: "builders", Expires: "30d"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Token == "" || created.KeyHash != "" || created.ExpiresAt == "" {
		t.Fatalf("unexpected token %+v", created)
	}
	if _, err := m.CreateAgentToken(a["alice"], "acme", AgentTokenSpec{Name: "builders"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := m.CreateAgentToken(a["alice"], "acme", AgentTokenSpec{Name: "old", Expires: "-1h"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}

	// The secret works only with the stored hash.
	id, secret, err := nodes.ParseAgentToken(created.Token)
	if err != nil || id != created.ID {
		t.Fatalf("invalid token %s: %v", created.Token, err)
	}
	stored, _ := store.GetAgentToken(id)
	if err := stored.Verify(secret, time.Now()); err != nil {
		t.Fatal(err)
	}

	// System admins see the tokens; the hash is never returned.
	list, err := m.ListAgentTokens(Actor{ID: "sys", SysAdmin: true}, "acme")
	if err != nil || len(list) != 1 || list[0].KeyHash != "" {
		t.Fatalf("unexpected list %+v (%v)", list, err)
	}

	// The token of acme isn't visible from another organization.
	if _, err := m.ShowAgentToken(a["dave"], "other", created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}

	tok, err := m.RevokeAgentToken(a["alice"], "acme", created.ID)
	if err != nil || !tok.Revoked {
		t.Fatalf("unexpected revoke %+v (%v)", tok, err)
	}
	stored, _ = store.GetAgentToken(id)
	if err := stored.Verify(secret, time.Now()); !errors.Is(err, nodes.ErrAgentTokenRevoked) {
		t.Fatalf("expected revoked, got %v", err)
	}

	n := registerNode(t, store, stored, "n1")
	store.addNodeQueues(queues.NodeQueues{AgentKey: stored.ID, NodeId: "n1"})
	if err := m.DeleteAgentToken(a["carol"], "acme", created.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if err := m.DeleteAgentToken(a["alice"], "acme", created.ID); err != nil {
		t.Fatal(err)
	}
	if tk, _ := store.GetAgentToken(id); tk != nil {
		t.Fatal("token not deleted")
	}
	if _, err := store.GetNode(n.ID); err == nil {
		t.Fatal("node of the token not deleted")
	}
	if nq, _ := store.GetNodeQueuesByKey(stored.ID, "n1"); nq.ID != "" {
		t.Fatal("node queue of the token not deleted")
	}
}

func TestAgentQueuesOverride(t *testing.T) {
	m, store, a := agentsFixture(t)

	created, err := m.CreateAgentToken(a["alice"], "acme", AgentTokenSpec{Name: "builders"})
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := store.GetAgentToken(created.ID)
	n1 := registerNode(t, store, tok, "n1")
	n2 := registerNode(t, store, tok, "n2")

	spec := &QueuesSpec{Queues: map[string]int{"lxd": 2}, Concurrency: 3}
	if _, err := m.SetAgentTokenQueues(a["carol"], "acme", created.ID, spec); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := m.SetAgentTokenQueues(a["bob"], "acme", created.ID, &QueuesSpec{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	if _, err := m.SetAgentTokenQueues(a["bob"], "acme", created.ID, spec); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{n1.ID, n2.ID} {
		n, _ := store.GetNode(id)
		if n.QueuesSource != nodes.QueuesFromToken || n.Queues["lxd"] != 2 || n.Concurrency != 3 {
			t.Fatalf("token override not applied: %+v", n)
		}
	}

	// The node override wins over the token override.
	if _, err := m.SetNodeQueues(a["dave"], "acme", n1.ID, spec); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := m.SetNodeQueues(a["dave"], "other", n1.ID, spec); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	n, err := m.SetNodeQueues(a["alice"], "acme", n1.ID,
		&QueuesSpec{Queues: map[string]int{"kvm": 1}, Concurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	if n.QueuesSource != nodes.QueuesFromNode || n.Queues["kvm"] != 1 || n.HasQueue("lxd") {
		t.Fatalf("node override not applied: %+v", n)
	}

	// Clearing the token override restores the agent configuration of
	// n2 but not the node override of n1.
	if _, err := m.SetAgentTokenQueues(a["alice"], "acme", created.ID, nil); err != nil {
		t.Fatal(err)
	}
	got1, _ := store.GetNode(n1.ID)
	got2, _ := store.GetNode(n2.ID)
	if got1.QueuesSource != nodes.QueuesFromNode || got2.QueuesSource != nodes.QueuesFromAgent ||
		got2.Queues["docker"] != 1 {
		t.Fatalf("unexpected nodes %+v %+v", got1, got2)
	}

	if n, err = m.SetNodeQueues(a["alice"], "acme", n1.ID, nil); err != nil {
		t.Fatal(err)
	}
	if n.QueuesSource != nodes.QueuesFromAgent || n.QueuesOverride != nil {
		t.Fatalf("node override not cleared: %+v", n)
	}

	// Members can read the nodes, outsiders can't.
	if list, err := m.ListNodes(a["carol"], "acme"); err != nil || len(list) != 2 {
		t.Fatalf("unexpected list %+v (%v)", list, err)
	}
	if _, err := m.ListNodes(a["dave"], "acme"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if err := m.DeleteNode(a["carol"], "acme", n2.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if err := m.DeleteNode(a["bob"], "acme", n2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ShowNode(a["bob"], "acme", n2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestParseExpires(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"":                     "",
		"2d":                   "2026-01-03T00:00:00Z",
		"36h":                  "2026-01-02T12:00:00Z",
		"2026-06-01T00:00:00Z": "2026-06-01T00:00:00Z",
	}
	for in, want := range cases {
		got, err := ParseExpires(in, now)
		if err != nil || got != want {
			t.Fatalf("%q: got %q (%v), want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"abc", "-2d", "2025-01-01T00:00:00Z"} {
		if _, err := ParseExpires(in, now); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%q: expected invalid, got %v", in, err)
		}
	}
}

func TestAgentProjectsOverride(t *testing.T) {
	m, store, a := agentsFixture(t)
	if _, err := m.CreateProject(a["alice"], "acme", ProjectSpec{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateProject(a["alice"], "acme", ProjectSpec{Name: "ci"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateProject(a["dave"], "other", ProjectSpec{Name: "foreign"}); err != nil {
		t.Fatal(err)
	}
	org, _ := m.GetOrganization("acme")
	web, _ := store.GetProjectByName(org.ID, "web")
	ci, _ := store.GetProjectByName(org.ID, "ci")

	created, err := m.CreateAgentToken(a["alice"], "acme", AgentTokenSpec{Name: "builders"})
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := store.GetAgentToken(created.ID)
	n1 := registerNode(t, store, tok, "n1")
	if n1.Projects != nil || !n1.AllowsProject(web.ID) || !tok.AllowsProject(ci.ID) {
		t.Fatal("without override all the projects are allowed")
	}

	if _, err := m.SetAgentTokenProjects(a["carol"], "acme", created.ID, []string{"web"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("members can't change the token: %v", err)
	}
	for _, bad := range [][]string{{}, {"missing"}, {"foreign"}} {
		if _, err := m.SetAgentTokenProjects(a["bob"], "acme", created.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%v: expected invalid, got %v", bad, err)
		}
	}
	// Names or ids, without duplicates.
	tk, err := m.SetAgentTokenProjects(a["bob"], "acme", created.ID, []string{"web", web.ID})
	if err != nil {
		t.Fatal(err)
	}
	if tk.ProjectsOverride == nil || len(tk.ProjectsOverride.Projects) != 1 || tk.ProjectsOverride.Projects[0] != web.ID ||
		tk.ProjectsOverride.UpdatedBy != a["bob"].ID || tk.KeyHash != "" {
		t.Fatalf("unexpected token %+v", tk.ProjectsOverride)
	}
	stored, _ := store.GetAgentToken(created.ID)
	if !stored.AllowsProject(web.ID) || stored.AllowsProject(ci.ID) {
		t.Fatal("unexpected projects of the token")
	}
	// The nodes of the token are updated, also the new ones.
	node, _ := store.GetNode(n1.ID)
	if !node.AllowsProject(web.ID) || node.AllowsProject(ci.ID) {
		t.Fatalf("node not updated: %v", node.Projects)
	}
	if n2 := registerNode(t, store, stored, "n2"); n2.AllowsProject(ci.ID) {
		t.Fatal("new node without the projects of the token")
	}
	// A node override of the queues doesn't change the projects.
	if _, err := m.SetNodeQueues(a["bob"], "acme", n1.ID, &QueuesSpec{Queues: map[string]int{"lxd": 1}, Concurrency: 1}); err != nil {
		t.Fatal(err)
	}
	if node, _ := store.GetNode(n1.ID); node.AllowsProject(ci.ID) || node.Queues["lxd"] != 1 {
		t.Fatalf("projects lost with the node override: %v", node.Projects)
	}

	// Clear: all the projects.
	if tk, err := m.SetAgentTokenProjects(a["alice"], "acme", created.ID, nil); err != nil || tk.ProjectsOverride != nil {
		t.Fatalf("clear: %+v %v", tk, err)
	}
	if node, _ := store.GetNode(n1.ID); node.Projects != nil || !node.AllowsProject(ci.ID) {
		t.Fatalf("node not cleared: %v", node.Projects)
	}
}
