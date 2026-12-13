/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scheduler

import (
	"testing"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
)

func testAgents() (map[string]nodes.Node, []queues.NodeQueues) {
	list := []nodes.Node{
		{TokenID: "t1", NodeID: "a", OrgID: "acme", Queues: map[string]int{"docker": 2}, Concurrency: 2},
		{TokenID: "t2", NodeID: "b", OrgID: "other", Queues: map[string]int{"docker": 4}, Concurrency: 4},
		{TokenID: "t1", NodeID: "c", OrgID: "acme", Queues: map[string]int{"lxd": 1}, Concurrency: 3},
	}
	agents := map[string]nodes.Node{}
	nq := []queues.NodeQueues{}
	for _, n := range list {
		agents[NodeKey(n.TokenID, n.NodeID)] = n
		nq = append(nq, queues.NodeQueues{AgentKey: n.TokenID, NodeId: n.NodeID,
			Queues: map[string][]string{"docker": {"x"}}})
	}
	// Node queue of a node not registered
	nq = append(nq, queues.NodeQueues{AgentKey: "t9", NodeId: "z"})
	return agents, nq
}

func TestAvailableSlotsOrganization(t *testing.T) {
	agents, nq := testAgents()

	slots := AvailableSlots(queues.Queue{Name: "docker", OrgID: "acme"}, nq, agents, "general")
	if len(slots) != 1 || slots[0].Key != NodeKey("t1", "a") || slots[0].AvailableSlot != 1 {
		t.Fatalf("unexpected slots %+v", slots)
	}

	slots = AvailableSlots(queues.Queue{Name: "docker", OrgID: "other"}, nq, agents, "general")
	if len(slots) != 1 || slots[0].Key != NodeKey("t2", "b") || slots[0].AvailableSlot != 3 {
		t.Fatalf("unexpected slots %+v", slots)
	}

	// Queue of an organization without agents.
	if slots = AvailableSlots(queues.Queue{Name: "docker", OrgID: "nobody"}, nq, agents, "general"); len(slots) != 0 {
		t.Fatalf("unexpected slots %+v", slots)
	}
	// Queue without organization.
	if slots = AvailableSlots(queues.Queue{Name: "docker"}, nq, agents, "general"); len(slots) != 0 {
		t.Fatalf("unexpected slots %+v", slots)
	}
}

func TestAvailableSlotsDefaultQueue(t *testing.T) {
	agents, nq := testAgents()
	slots := AvailableSlots(queues.Queue{Name: "general", OrgID: "acme"}, nq, agents, "general")
	if len(slots) != 2 {
		t.Fatalf("unexpected slots %+v", slots)
	}
	for _, s := range slots {
		if agents[s.Key].OrgID != "acme" || s.AvailableSlot != agents[s.Key].Concurrency {
			t.Fatalf("unexpected slot %+v", s)
		}
	}
}
