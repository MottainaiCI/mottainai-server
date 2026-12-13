/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// fakeArgo is a minimal Argo Server: the workflow advances of a step at
// every read.
type fakeArgo struct {
	mu         sync.Mutex
	submit     map[string]interface{}
	event      map[string]interface{}
	selector   string
	lists      int
	step       int
	steps      []argoWorkflowStatus
	auth       []string
	terminated bool
}

func (f *fakeArgo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(401)
		return
	}
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/v1/workflows/ci/submit":
		json.NewDecoder(r.Body).Decode(&f.submit)
		w.Write([]byte(`{"metadata":{"name":"build-abcde","namespace":"ci"}}`))
	case r.Method == "POST" && r.URL.Path == "/api/v1/events/ci/push":
		json.NewDecoder(r.Body).Decode(&f.event)
		w.Write([]byte(`{}`))
	case r.Method == "GET" && r.URL.Path == "/api/v1/workflows/ci":
		f.selector = r.URL.Query().Get("listOptions.labelSelector")
		f.lists++
		if f.lists < 3 {
			w.Write([]byte(`{"items":null}`))
			return
		}
		now := time.Now().UTC()
		json.NewEncoder(w).Encode(argoWorkflowList{Items: []argoWorkflow{
			{Metadata: argoMetadata{Name: "old", CreationTimestamp: now.Add(-time.Hour).Format(time.RFC3339)}},
			{Metadata: argoMetadata{Name: "event-xyz", CreationTimestamp: now.Format(time.RFC3339)}},
		}})
	case r.Method == "GET" && r.URL.Path == "/api/v1/workflows/ci/build-abcde":
		json.NewEncoder(w).Encode(argoWorkflow{Metadata: argoMetadata{Name: "build-abcde"}, Status: f.steps[f.step]})
		if f.step < len(f.steps)-1 {
			f.step++
		}
	case r.Method == "PUT" && r.URL.Path == "/api/v1/workflows/ci/build-abcde/terminate":
		f.terminated = true
		w.Write([]byte(`{}`))
	default:
		w.WriteHeader(404)
	}
}

func newFakeArgo() *fakeArgo {
	node := func(id, typ, phase string) argoNode {
		return argoNode{ID: id, Name: id, DisplayName: id, Type: typ, Phase: phase, StartedAt: "2026-01-01T00:00:0" + id[len(id)-1:] + "Z"}
	}
	return &fakeArgo{steps: []argoWorkflowStatus{
		{Phase: "Pending"},
		{Phase: "Running", Progress: "0/2", Nodes: map[string]argoNode{
			"wf-0": node("wf-0", "Steps", "Running"), "wf-1": node("wf-1", "Pod", "Running")}},
		{Phase: "Running", Progress: "1/2", Nodes: map[string]argoNode{
			"wf-0": node("wf-0", "Steps", "Running"), "wf-1": node("wf-1", "Pod", "Succeeded"),
			"wf-2": node("wf-2", "Pod", "Running")}},
		{Phase: "Succeeded", Progress: "2/2", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: "2026-01-01T00:01:00Z",
			Nodes: map[string]argoNode{
				"wf-0": node("wf-0", "Steps", "Succeeded"), "wf-1": node("wf-1", "Pod", "Succeeded"),
				"wf-2": node("wf-2", "Pod", "Succeeded")},
			Outputs: &argoOutputs{Parameters: []argoParameter{{Name: "image", Value: "repo/img:1"}}}},
	}}
}

func argoTestTask(action string, props ...string) *tasks.Task {
	return &tasks.Task{ID: "task1", RepositoryID: "repo1", Workflow: "wf", Action: action,
		Branch: "main", Commit: "abc", Properties: append([]string{"url=http://argo/", "namespace=ci"}, props...)}
}

func TestArgoSubmitAndFollow(t *testing.T) {
	f := newFakeArgo()
	srv := httptest.NewServer(f)
	defer srv.Close()

	task := argoTestTask("submit", "template=build")
	c, err := newArgoConfig(task, map[string]string{"ARGO_TOKEN": "tok", "ARGO_PARAM_b": "2", "ARGO_PARAM_a": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if c.URL != "http://argo" || c.Token != "tok" || len(c.Parameters) != 2 || c.Parameters[0] != "a=1" {
		t.Fatalf("unexpected config %+v", c)
	}
	api := &argoAPI{BaseURL: srv.URL, Namespace: "ci", Token: c.Token}
	name, err := api.Submit(c.Template, map[string]string{argoTaskLabel: "task1", argoRepoLabel: "repo1"}, c.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	if name != "build-abcde" {
		t.Fatalf("unexpected name %s", name)
	}
	if f.submit["resourceKind"] != "WorkflowTemplate" || f.submit["resourceName"] != "build" {
		t.Fatalf("unexpected submit %v", f.submit)
	}
	opts := f.submit["submitOptions"].(map[string]interface{})
	if opts["labels"] != "mottainai.io/repository=repo1,mottainai.io/task-id=task1" {
		t.Fatalf("unexpected labels %v", opts["labels"])
	}
	if ps := opts["parameters"].([]interface{}); len(ps) != 2 || ps[1] != "b=2" {
		t.Fatalf("unexpected parameters %v", ps)
	}

	w := &argoWatch{API: api, Name: name}
	var all []argoNodeChange
	phases := 0
	for i := 0; ; i++ {
		changes, phaseChanged, done, err := w.Poll()
		if err != nil {
			t.Fatal(err)
		}
		if phaseChanged {
			phases++
		}
		all = append(all, changes...)
		if done {
			break
		}
		if i > 10 {
			t.Fatal("workflow never completed")
		}
	}
	// Pending, Running 0/2, Running 1/2, Succeeded.
	if phases != 4 {
		t.Fatalf("expected 4 phase changes, got %d", phases)
	}
	// wf-0 Running, wf-1 Running, wf-1 Succeeded, wf-2 Running, wf-0 Succeeded, wf-2 Succeeded.
	if len(all) != 6 || all[0].Node.ID != "wf-0" || all[2].Prev != "Running" || all[2].Node.Phase != "Succeeded" {
		t.Fatalf("unexpected changes %+v", all)
	}
	if s := argoSummary(w.Last); s["Succeeded"] != 2 || len(s) != 1 {
		t.Fatalf("unexpected summary %v", s)
	}
	if o := argoOutputsMap(w.Last); o["image"] != "repo/img:1" {
		t.Fatalf("unexpected outputs %v", o)
	}
	rep := argoReportContent(w.Last)
	if rep["phase"] != "Succeeded" || len(rep["nodes"].([]map[string]interface{})) != 3 {
		t.Fatalf("unexpected report %v", rep)
	}

	if err := api.Terminate(name); err != nil || !f.terminated {
		t.Fatalf("terminate failed: %v", err)
	}
}

func TestArgoEventAndFind(t *testing.T) {
	f := newFakeArgo()
	srv := httptest.NewServer(f)
	defer srv.Close()

	task := argoTestTask("event", "discriminator=push", "foo=bar")
	c, err := newArgoConfig(task, map[string]string{"MYTOK": "tok", "ARGO_PARAM_x": "y"})
	if err != nil {
		t.Fatal(err)
	}
	api := &argoAPI{BaseURL: srv.URL, Namespace: "ci", Token: "Bearer tok"}
	if err := api.SendEvent(c.Discriminator, argoEventPayload(task, c)); err != nil {
		t.Fatal(err)
	}
	if f.event["task_id"] != "task1" || f.event["repository_id"] != "repo1" || f.event["commit"] != "abc" {
		t.Fatalf("unexpected event %v", f.event)
	}
	if f.event["parameters"].(map[string]interface{})["x"] != "y" ||
		f.event["properties"].(map[string]interface{})["foo"] != "bar" {
		t.Fatalf("unexpected event %v", f.event)
	}

	checks := 0
	name, err := argoFindWorkflow(api, argoTaskLabel+"=task1", time.Time{}, time.Millisecond,
		func() error { checks++; return nil }, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	if name != "event-xyz" || f.selector != "mottainai.io/task-id=task1" || checks != 2 {
		t.Fatalf("unexpected result %s %s %d", name, f.selector, checks)
	}

	// The stop interrupts the search.
	f.lists = 0
	_, err = argoFindWorkflow(api, "a=b", time.Time{}, time.Millisecond,
		func() error { return errArgoTimeout }, func(error) {})
	if !errors.Is(err, errArgoStopped) || !argoTimedout(err) {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestArgoPickWorkflowSince(t *testing.T) {
	now := time.Now().UTC()
	items := []argoWorkflow{
		{Metadata: argoMetadata{Name: "old", CreationTimestamp: now.Add(-time.Hour).Format(time.RFC3339)}},
	}
	if n := argoPickWorkflow(items, now); n != "" {
		t.Fatalf("old workflow picked: %s", n)
	}
	if n := argoPickWorkflow(items, time.Time{}); n != "old" {
		t.Fatalf("unexpected %s", n)
	}
}

func TestArgoConfigErrors(t *testing.T) {
	if _, err := newArgoConfig(argoTestTask("submit"), nil); err == nil {
		t.Fatal("expected error without template")
	}
	if _, err := newArgoConfig(argoTestTask("event"), nil); err == nil {
		t.Fatal("expected error without discriminator")
	}
	if _, err := newArgoConfig(argoTestTask("other", "template=x"), nil); err == nil {
		t.Fatal("expected error with unknown action")
	}
	if _, err := newArgoConfig(argoTestTask("submit", "template=x", "poll_interval=bad"), nil); err == nil {
		t.Fatal("expected error with invalid poll_interval")
	}
	c, err := newArgoConfig(argoTestTask("submit", "template=x", "timeout=90", "insecure=true"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Timeout != 90*time.Second || !c.Insecure || c.Token != "" {
		t.Fatalf("unexpected config %+v", c)
	}
}
