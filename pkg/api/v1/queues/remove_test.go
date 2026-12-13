/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"testing"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
)

func TestQueueUsers(t *testing.T) {
	nodesList := []nodes.Node{
		{ID: "n1", Hostname: "h1", Queues: map[string]int{"docker": 1}},
		{ID: "n2", Hostname: "h2", AgentQueues: map[string]int{"lxd": 1},
			Queues:         map[string]int{"other": 1},
			QueuesOverride: &nodes.QueuesConfig{Queues: map[string]int{"other": 1}}},
		{ID: "n3", Hostname: "h3",
			QueuesOverride: &nodes.QueuesConfig{Queues: map[string]int{"vm": 1}}},
	}
	tokens := []nodes.AgentToken{
		{ID: "t1", Name: "ci", QueuesOverride: &nodes.QueuesConfig{Queues: map[string]int{"vm": 2}}},
		{ID: "t2", Name: "plain"},
	}

	for name, expected := range map[string]int{
		"docker": 1, // effective queue
		"lxd":    1, // agent config overridden by the admin
		"vm":     2, // node and token override
		"free":   0,
	} {
		if got := QueueUsers(name, nodesList, tokens); len(got) != expected {
			t.Errorf("%s: expected %d users, got %v", name, expected, got)
		}
	}
}

func TestQueueIsEmpty(t *testing.T) {
	q := queues.Queue{}
	if !q.IsEmpty() {
		t.Fatal("expected empty queue")
	}
	q.PipelinesWaiting = []string{"p1"}
	if q.IsEmpty() {
		t.Fatal("queue with pipelines reported as empty")
	}
}
