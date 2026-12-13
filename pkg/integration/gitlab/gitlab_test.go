/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package gitlab

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	githubapp "github.com/MottainaiCI/mottainai-server/pkg/integration/githubapp"
	teststore "github.com/MottainaiCI/mottainai-server/pkg/integration/internal/teststore"
	scmtoken "github.com/MottainaiCI/mottainai-server/pkg/integration/scmtoken"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

type request struct {
	Method, Path string
	Body         map[string]interface{}
}

// fakeGitLab is the API of a GitLab instance.
type fakeGitLab struct {
	mu       sync.Mutex
	requests []request
}

func (f *fakeGitLab) find(method, path string) []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ans []request
	for _, r := range f.requests {
		if r.Method == method && r.Path == path {
			ans = append(ans, r)
		}
	}
	return ans
}

func (f *fakeGitLab) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("PRIVATE-TOKEN") != "gltok" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}
		data, _ := io.ReadAll(r.Body)
		var body map[string]interface{}
		json.Unmarshal(data, &body)
		f.requests = append(f.requests, request{Method: r.Method, Path: r.URL.Path, Body: body})
		enc := json.NewEncoder(w)
		first := r.URL.Query().Get("page") == "1"
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v4/user":
			enc.Encode(map[string]interface{}{"id": 3, "username": "ci-bot"})
		case r.Method == "GET" && r.URL.Path == "/api/v4/namespaces":
			enc.Encode([]map[string]interface{}{
				{"id": 3, "kind": "user", "full_path": "ci-bot"},
				{"id": 9, "kind": "group", "full_path": "acme/platform"},
			})
		case r.Method == "GET" && r.URL.Path == "/api/v4/groups/9/projects":
			if !first || r.URL.Query().Get("include_subgroups") != "true" || r.URL.Query().Get("per_page") != "100" {
				enc.Encode([]interface{}{})
				return
			}
			enc.Encode([]map[string]interface{}{
				{"id": 101, "path_with_namespace": "acme/platform/site"},
				{"id": 102, "path_with_namespace": "acme/platform/sub/tools"},
			})
		case r.Method == "GET" && r.URL.Path == "/api/v4/users/ci-bot/projects":
			enc.Encode([]map[string]interface{}{{"id": 200, "path_with_namespace": "ci-bot/own"}})
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/hooks"):
			w.WriteHeader(http.StatusCreated)
			enc.Encode(map[string]interface{}{"id": 8})
		case r.Method == "DELETE" && strings.Contains(r.URL.Path, "/hooks/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "POST" && strings.Contains(r.URL.Path, "/statuses/"):
			w.WriteHeader(http.StatusCreated)
			enc.Encode(map[string]interface{}{"id": 1, "status": body["state"]})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

var mgr = orgmanager.Actor{ID: "mgr"}

const sha = "0123456789abcdef0123456789abcdef01234567"

func pushPayload(path string, id int64) []byte {
	b, _ := json.Marshal(map[string]interface{}{
		"object_kind": "push", "ref": "refs/heads/main", "before": "aaa", "after": sha, "checkout_sha": sha,
		"user_id": 7, "user_username": "alice", "total_commits_count": 1,
		"project": map[string]interface{}{"id": id, "name": path[strings.LastIndex(path, "/")+1:],
			"path_with_namespace": path, "git_http_url": "https://gitlab.example.com/" + path + ".git"},
		"repository": map[string]interface{}{"name": "site"},
	})
	return b
}

func eventRequest(body []byte, event, token string) *http.Request {
	r := httptest.NewRequest("POST", "/api/v1/integrations/gitlab/x/webhook", bytes.NewReader(body))
	r.Header.Set("X-Gitlab-Event", event)
	if token != "" {
		r.Header.Set("X-Gitlab-Token", token)
	}
	return r
}

func TestVerifySignature(t *testing.T) {
	p := &Provider{}
	h := http.Header{}
	h.Set("X-Gitlab-Token", "s3cret")
	if !p.VerifySignature("s3cret", h, nil) {
		t.Fatal("valid token rejected")
	}
	if p.VerifySignature("other", h, nil) || p.VerifySignature("", http.Header{}, nil) {
		t.Fatal("invalid token accepted")
	}
}

func TestGitLabFlow(t *testing.T) {
	f := &fakeGitLab{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	st := teststore.New()
	master := make([]byte, 32)
	rand.Read(master)
	p := &Provider{}
	p.BaseProvider = scmtoken.NewBaseProviderWith(p, st, githubapp.NewKeys(master),
		func(path string) string { return "https://ci.example.com" + path })
	ctx := context.Background()

	if _, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"url":"`+srv.URL+`","token":"bad"}`)); !errors.Is(err, integration.ErrInvalid) {
		t.Fatalf("expected invalid token: %v", err)
	}
	res, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"url":"`+srv.URL+`","token":"gltok"}`))
	if err != nil {
		t.Fatal(err)
	}
	v := res.Integration
	if v.Provider != "gitlab" || v.URLs["webhook"] != "https://ci.example.com/api/v1/integrations/gitlab/"+v.ID+"/webhook" {
		t.Fatalf("unexpected view %+v", v)
	}

	// Connections: the namespaces (numeric ids).
	conns, err := p.Connections(mgr, "acme", v.ID)
	if err != nil || len(conns) != 2 || conns[1].ID != "9" || conns[1].Account != "acme/platform" || conns[1].AccountType != "group" {
		t.Fatalf("connections: %+v %v", conns, err)
	}
	repos, err := p.Repositories(ctx, mgr, "acme", v.ID, "9")
	if err != nil || len(repos) != 2 || repos[0].Repo != "acme/platform/site" || repos[1].Repo != "acme/platform/sub/tools" {
		t.Fatalf("repos: %+v %v", repos, err)
	}
	if repos, err := p.Repositories(ctx, mgr, "acme", v.ID, "3"); err != nil || len(repos) != 1 || repos[0].Repo != "ci-bot/own" {
		t.Fatalf("user repos: %+v %v", repos, err)
	}

	// Mapping creates the project hook with the secret token.
	if _, err := p.SetRepositories(mgr, "acme", v.ID, "9", []integration.RepoSpec{{Repo: "acme/platform/site", Project: "web"}}); err != nil {
		t.Fatal(err)
	}
	hooks := f.find("POST", "/api/v4/projects/101/hooks")
	if len(hooks) != 1 {
		t.Fatalf("hooks: %+v", f.requests)
	}
	hb := hooks[0].Body
	secret, _ := hb["token"].(string)
	if hb["url"] != v.URLs["webhook"] || len(secret) != 64 || hb["push_events"] != true ||
		hb["merge_requests_events"] != true || hb["tag_push_events"] != true {
		t.Fatalf("unexpected hook %+v", hb)
	}

	body := pushPayload("acme/platform/site", 101)
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(body, "Push Hook", "wrong"), integration.EventOptions{}); !errors.Is(err, integration.ErrInvalidSignature) {
		t.Fatalf("expected invalid token: %v", err)
	}
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(body, "Push Hook", ""), integration.EventOptions{}); !errors.Is(err, integration.ErrInvalidSignature) {
		t.Fatalf("expected missing token: %v", err)
	}
	other := pushPayload("acme/platform/sub/tools", 102)
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(other, "Push Hook", secret), integration.EventOptions{}); !errors.Is(err, integration.ErrIgnored) {
		t.Fatalf("expected ignored: %v", err)
	}
	// Renamed project: matched by id.
	renamed := pushPayload("acme/platform/website", 101)
	ev, err := p.HandleEvent(ctx, v.ID, eventRequest(renamed, "Push Hook", secret), integration.EventOptions{StatusContext: "mottainai"})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Project.ID != "p1" || ev.LinkedBy != "mgr" || ev.Context.Forge != forge.GitLab || ev.Context.ProjectID != "101" ||
		ev.SourceRef != "integration:gitlab:"+v.ID+":acme/platform/site" {
		t.Fatalf("unexpected event %+v %+v", ev, ev.Context)
	}
	if u, pass, err := ev.CloneAuth(ctx); err != nil || u != "oauth2" || pass != "gltok" {
		t.Fatalf("clone auth: %s %s %v", u, pass, err)
	}
	// Merge requests only when enabled.
	mr, _ := json.Marshal(map[string]interface{}{"object_kind": "merge_request",
		"project": map[string]interface{}{"id": 101, "path_with_namespace": "acme/platform/site"},
		"object_attributes": map[string]interface{}{"iid": 4, "state": "opened", "source_branch": "feat",
			"author_id": 7, "last_commit": map[string]interface{}{"id": sha}}})
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(mr, "Merge Request Hook", secret), integration.EventOptions{}); !errors.Is(err, integration.ErrIgnored) {
		t.Fatalf("expected ignored MR: %v", err)
	}
	if ev, err := p.HandleEvent(ctx, v.ID, eventRequest(mr, "Merge Request Hook", secret), integration.EventOptions{PullRequests: true}); err != nil || !ev.Context.IsPullRequest() {
		t.Fatalf("MR: %+v %v", ev, err)
	}

	// Status reported on the project.
	if err := ev.Reporter.SetStatus(ev.Context, forge.NewStatus(forge.StateSuccess, "done", "https://ci/t/1")); err != nil {
		t.Fatal(err)
	}
	sts := f.find("POST", "/api/v4/projects/101/statuses/"+sha)
	if len(sts) != 1 || sts[0].Body["state"] != "success" || sts[0].Body["name"] != "mottainai" ||
		sts[0].Body["target_url"] != "https://ci/t/1" {
		t.Fatalf("statuses: %+v", sts)
	}

	ref := strings.TrimPrefix(ev.SourceRef, "integration:gitlab:")
	if c, err := p.SourceCredentials(ctx, ref, "o1", "p1"); err != nil || string(c) != "auth:oauth2:gltok" {
		t.Fatalf("source credentials: %q %v", c, err)
	}
	if _, err := p.SourceCredentials(ctx, ref, "o1", "p2"); err == nil {
		t.Fatal("credentials for another project")
	}

	// Remapping to another repository moves the hook.
	if _, err := p.SetRepositories(mgr, "acme", v.ID, "9", []integration.RepoSpec{{Repo: "acme/platform/sub/tools", Project: "api"}}); err != nil {
		t.Fatal(err)
	}
	if len(f.find("DELETE", "/api/v4/projects/101/hooks/8")) != 1 || len(f.find("POST", "/api/v4/projects/102/hooks")) != 1 {
		t.Fatalf("hooks not moved: %+v", f.requests)
	}
	if err := p.Delete(mgr, "acme", v.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.find("DELETE", "/api/v4/projects/102/hooks/8")) != 1 {
		t.Fatal("hook not removed on delete")
	}
}

func TestDefaultURL(t *testing.T) {
	p := &Provider{}
	if p.DefaultURL() != "https://gitlab.com" || p.TokenSettingsURL("https://gitlab.com") != "https://gitlab.com/-/user_settings/personal_access_tokens" {
		t.Fatal("urls")
	}
	r := httptest.NewRequest("GET", "/", nil)
	p.SetAuth(r, "x")
	if r.Header.Get("PRIVATE-TOKEN") != "x" {
		t.Fatal("auth header")
	}
}
