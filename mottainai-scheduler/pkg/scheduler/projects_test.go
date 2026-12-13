/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scheduler

import (
	"encoding/json"
	"testing"

	specs "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/specs"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	fakes "github.com/MottainaiCI/mottainai-server/tests/fakes"
)

// The tasks are assigned only to the nodes whose agent token allows the
// project; the other tasks stay waiting.
func TestElaborateQueueProjects(t *testing.T) {
	list := []nodes.Node{
		// Only the project web.
		{TokenID: "t1", NodeID: "a", OrgID: "acme", Queues: map[string]int{"docker": 2}, Concurrency: 2,
			Projects: []string{"web"}},
		// All the projects.
		{TokenID: "t2", NodeID: "b", OrgID: "acme", Queues: map[string]int{"docker": 1}, Concurrency: 1},
	}
	agents := map[string]nodes.Node{}
	nq := []queues.NodeQueues{}
	for _, n := range list {
		agents[NodeKey(n.TokenID, n.NodeID)] = n
		nq = append(nq, queues.NodeQueues{AgentKey: n.TokenID, NodeId: n.NodeID, Queues: map[string][]string{}})
	}
	projects := map[string]string{"w1": "web", "w2": "web", "c1": "ci", "c2": "ci", "w3": "web"}
	fake := &fakes.FakeHttpClient{}
	fake.GetTaskStub = func(id string) ([]byte, error) {
		return json.Marshal(tasks.Task{ID: id, ProjectID: projects[id], Status: "waiting"})
	}
	s := &DefaultTaskScheduler{Fetcher: fake, Agents: agents, DefaultQueue: "general"}

	q := queues.Queue{Name: "docker", OrgID: "acme", Qid: "q1", Waiting: []string{"c1", "w1", "c2", "w2", "w3"}}
	ans, err := s.elaborateQueue(q, nq)
	if err != nil {
		t.Fatal(err)
	}
	a, b := ans[NodeKey("t1", "a")], ans[NodeKey("t2", "b")]
	// b (any project, 1 slot) takes c1; a (web, 2 slots) takes w1 and w2;
	// c2 has no node and w3 no slot: they stay waiting.
	if len(a) != 2 || a[0] != "w1" || a[1] != "w2" || len(b) != 1 || b[0] != "c1" {
		t.Fatalf("unexpected assignment %v", ans)
	}
}

func TestPickNode(t *testing.T) {
	agents := map[string]nodes.Node{
		"a": {Projects: []string{"web"}},
		"b": {},
	}
	slots := []struct {
		project, want string
	}{{"ci", "b"}, {"ci", ""}, {"web", "a"}, {"web", ""}}
	s := slotsOf(map[string]int{"a": 1, "b": 1})
	for _, c := range slots {
		if got := PickNode(s, agents, c.project); got != c.want {
			t.Fatalf("%s: got %q want %q", c.project, got, c.want)
		}
	}
}

func slotsOf(m map[string]int) []specs.NodeSlots {
	ans := []specs.NodeSlots{}
	for _, k := range []string{"a", "b"} {
		ans = append(ans, specs.NodeSlots{Key: k, AvailableSlot: m[k]})
	}
	return ans
}
