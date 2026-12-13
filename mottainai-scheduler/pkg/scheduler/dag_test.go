/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scheduler

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"

	config "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/config"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func TestElaboratePipelineDag(t *testing.T) {
	var mu sync.Mutex
	calls := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/queues/name/q" {
			w.Write([]byte(`"q1"`))
			return
		}
		w.Write([]byte(`{"processed":"true","status":"ok"}`))
	}))
	defer srv.Close()

	cfg := config.NewConfig(nil)
	cfg.Unmarshal()
	cfg.GetWeb().AppURL = srv.URL
	s := NewDefaultTaskScheduler(cfg)

	mk := func(id, status, result string) tasks.Task {
		return tasks.Task{ID: id, Status: status, Result: result, Queue: "q"}
	}
	p := &tasks.Pipeline{ID: "p1",
		Tasks: map[string]tasks.Task{
			"a":       mk("ta", setting.TASK_STATE_DONE, setting.TASK_RESULT_SUCCESS),
			"b":       mk("tb", setting.TASK_STATE_DONE, setting.TASK_RESULT_FAILED),
			"c":       mk("tc", setting.TASK_STATE_WAIT, ""),
			"d":       mk("td", setting.TASK_STATE_WAIT, ""),
			"waiting": mk("tw", setting.TASK_STATE_WAIT, ""),
		},
		Dag: map[string][]string{
			"a": {}, "b": {},
			"c":       {"a"},
			"d":       {"b"},
			"waiting": {"a"},
		},
	}
	q := queues.Queue{Qid: "q1", Name: "q", OrgID: "o1", Waiting: []string{"tw"}}
	done, err := s.elaboratePipelineDag(p, q, []queues.Queue{q})
	if err != nil || done {
		t.Fatalf("unexpected result %v %v", done, err)
	}
	sort.Strings(calls)
	want := []string{
		// d fails (depends on b)
		"DELETE /api/v1/queues/q1/tasks/td",
		"POST /api/v1/tasks/td/output",
		"POST /api/v1/tasks/td/update",
		// c is ready; "waiting" is already in the queue
		"POST /api/v1/queues/q1/tasks/tc",
	}
	sort.Strings(want)
	if len(calls) < len(want) {
		t.Fatalf("unexpected calls %v", calls)
	}
	got := map[string]bool{}
	for _, c := range calls {
		got[c] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Fatalf("missing call %s in %v", w, calls)
		}
	}
	if got["POST /api/v1/queues/q1/tasks/tw"] {
		t.Fatal("task already in queue sent again")
	}
}
