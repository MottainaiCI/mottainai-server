/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// fakeGitlab is a minimal GitLab API: the pipeline advances of a step at
// every read of the pipeline.
type fakeGitlab struct {
	mu    sync.Mutex
	step  int
	steps []struct {
		status string
		jobs   []gitlabJob
	}
	trigger map[string]interface{}
	tokens  []string
	paths   []string
	cancel  bool
}

func (f *fakeGitlab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens = append(f.tokens, r.Header.Get("PRIVATE-TOKEN"))
	f.paths = append(f.paths, r.URL.EscapedPath())
	if r.Header.Get("PRIVATE-TOKEN") != "secret" {
		w.WriteHeader(401)
		w.Write([]byte(`{"message":"401 Unauthorized"}`))
		return
	}
	p := r.URL.EscapedPath()
	switch {
	case r.Method == "POST" && p == "/api/v4/projects/group%2Fproj/pipeline":
		json.NewDecoder(r.Body).Decode(&f.trigger)
		w.WriteHeader(201)
		w.Write([]byte(`{"id":42,"status":"created","ref":"main","sha":"abc","web_url":"http://gl/p/42"}`))
	case r.Method == "GET" && p == "/api/v4/projects/group%2Fproj/pipelines/42":
		s := f.steps[f.step]
		json.NewEncoder(w).Encode(gitlabPipeline{ID: 42, Status: s.status, Ref: "main", SHA: "abc"})
	case r.Method == "GET" && p == "/api/v4/projects/group%2Fproj/pipelines/42/jobs":
		s := f.steps[f.step]
		json.NewEncoder(w).Encode(s.jobs)
		if f.step < len(f.steps)-1 {
			f.step++
		}
	case r.Method == "POST" && p == "/api/v4/projects/group%2Fproj/pipelines/42/cancel":
		f.cancel = true
		w.Write([]byte(`{"id":42,"status":"canceled"}`))
	default:
		w.WriteHeader(404)
	}
}

func newFakeGitlab() *fakeGitlab {
	f := &fakeGitlab{}
	add := func(status string, jobs ...gitlabJob) {
		f.steps = append(f.steps, struct {
			status string
			jobs   []gitlabJob
		}{status, jobs})
	}
	add("pending", gitlabJob{ID: 1, Name: "build", Stage: "build", Status: "pending"},
		gitlabJob{ID: 2, Name: "test", Stage: "test", Status: "created"})
	add("running", gitlabJob{ID: 1, Name: "build", Stage: "build", Status: "running"},
		gitlabJob{ID: 2, Name: "test", Stage: "test", Status: "created"})
	add("running", gitlabJob{ID: 1, Name: "build", Stage: "build", Status: "running"},
		gitlabJob{ID: 2, Name: "test", Stage: "test", Status: "created"})
	add("success", gitlabJob{ID: 1, Name: "build", Stage: "build", Status: "success", Duration: 3.5},
		gitlabJob{ID: 2, Name: "test", Stage: "test", Status: "success", Duration: 1})
	return f
}

func TestGitlabTriggerAndPoll(t *testing.T) {
	f := newFakeGitlab()
	srv := httptest.NewServer(f)
	defer srv.Close()

	api := &gitlabAPI{BaseURL: srv.URL + "/", Token: "secret"}
	p, err := api.TriggerPipeline("group/proj", "main", map[string]string{"B": "2", "A": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != 42 || p.WebURL != "http://gl/p/42" {
		t.Fatalf("unexpected pipeline %+v", p)
	}
	if f.trigger["ref"] != "main" {
		t.Fatalf("unexpected trigger body %v", f.trigger)
	}
	vars, _ := json.Marshal(f.trigger["variables"])
	if !strings.Contains(string(vars), `"key":"A","value":"1"`) || strings.Index(string(vars), `"A"`) > strings.Index(string(vars), `"B"`) {
		t.Fatalf("unexpected variables %s", vars)
	}

	w := &gitlabWatch{API: api, Project: "group/proj", Pipeline: p.ID}
	var all []gitlabJobChange
	polls := 0
	for {
		changes, _, done, err := w.Poll()
		if err != nil {
			t.Fatal(err)
		}
		polls++
		all = append(all, changes...)
		if done {
			break
		}
		if polls > 10 {
			t.Fatal("pipeline never completed")
		}
	}
	if polls != 4 {
		t.Fatalf("expected 4 polls, got %d", polls)
	}
	// build: pending, running, success; test: created, success.
	if len(all) != 5 {
		t.Fatalf("expected 5 job changes, got %d: %+v", len(all), all)
	}
	if all[2].Job.Name != "build" || all[2].Prev != "pending" || all[2].Job.Status != "running" {
		t.Fatalf("unexpected change %+v", all[2])
	}
	if s := gitlabSummary(w.LastJobs); s["success"] != 2 || len(s) != 1 {
		t.Fatalf("unexpected summary %v", s)
	}
	rep := gitlabReportContent(w.Last, w.LastJobs)
	b, _ := json.Marshal(rep)
	if !strings.Contains(string(b), `"stage":"build"`) || !strings.Contains(string(b), `"duration":3.5`) {
		t.Fatalf("unexpected report %s", b)
	}

	if err := api.CancelPipeline("group/proj", 42); err != nil || !f.cancel {
		t.Fatalf("cancel failed: %v", err)
	}
}

func TestGitlabAPIErrorWithoutToken(t *testing.T) {
	f := newFakeGitlab()
	srv := httptest.NewServer(f)
	defer srv.Close()

	api := &gitlabAPI{BaseURL: srv.URL, Token: "wrong-token-value"}
	_, err := api.TriggerPipeline("group/proj", "main", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "wrong-token-value") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestGitlabConfig(t *testing.T) {
	task := &tasks.Task{ID: "t1", Branch: "dev", Properties: []string{
		"url=https://gitlab.example.com/", "project=group/proj", "max_builds=1", "poll_interval=2s",
	}}
	env := map[string]string{
		"GITLAB_TOKEN": "api", "GITLAB_RUNNER_TOKEN": "glrt-x",
		"GITLAB_VAR_FOO": "bar", "OTHER": "x", "RUNNER_TAG_LIST": "a,b",
	}
	c, err := newGitlabConfig(task, env, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.URL != "https://gitlab.example.com" || c.Ref != "dev" || c.Token != "api" ||
		c.RunnerToken != "glrt-x" || c.PollInterval != 2*time.Second || c.RunnerImage != gitlabDefaultRunnerImage {
		t.Fatalf("unexpected config %+v", c)
	}
	if len(c.Variables) != 1 || c.Variables["FOO"] != "bar" {
		t.Fatalf("unexpected variables %v", c.Variables)
	}
	cmd, cenv := c.runnerCommand("t1")
	if strings.Contains(strings.Join(cmd, " "), "glrt-x") {
		t.Fatal("runner token in the command line")
	}
	if !strings.Contains(strings.Join(cmd, " "), "--max-builds 1") || cmd[0] != "run-single" {
		t.Fatalf("unexpected command %v", cmd)
	}
	if strings.Join(cenv, ",") != "CI_SERVER_TOKEN=glrt-x,RUNNER_TAG_LIST=a,b" {
		t.Fatalf("unexpected runner env %v", cenv)
	}

	// The docker executor of the runner requires docker_in_docker.
	task.Properties = append(task.Properties, "runner_executor=docker")
	if _, err := newGitlabConfig(task, env, false); err == nil {
		t.Fatal("expected error with runner_executor docker")
	}
	if _, err := newGitlabConfig(task, env, true); err != nil {
		t.Fatal(err)
	}

	// Missing tokens.
	if _, err := newGitlabConfig(task, map[string]string{"GITLAB_TOKEN": "api"}, true); err == nil {
		t.Fatal("expected error without runner token")
	}
	task.Properties = append(task.Properties, "runner=false")
	if _, err := newGitlabConfig(task, map[string]string{"GITLAB_TOKEN": "api"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := newGitlabConfig(task, map[string]string{}, true); err == nil {
		t.Fatal("expected error without api token")
	}
}

func TestGitlabTaskEnv(t *testing.T) {
	task := &tasks.Task{Environment: []string{"A=1", "B=x=y", "GITLAB_TOKEN=plain"}}
	env := ciTaskEnv(task, map[string]string{"GITLAB_TOKEN": "secret"})
	if env["A"] != "1" || env["B"] != "x=y" || env["GITLAB_TOKEN"] != "secret" {
		t.Fatalf("unexpected env %v", env)
	}
}
