/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package gitea

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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

// fakeGitea is the API of a Gitea/Forgejo instance.
type fakeGitea struct {
	mu       sync.Mutex
	token    string
	requests []request
}

func (f *fakeGitea) find(method, prefix string) []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ans []request
	for _, r := range f.requests {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			ans = append(ans, r)
		}
	}
	return ans
}

func (f *fakeGitea) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "token "+f.token {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"message":"token is required"}`))
			return
		}
		data, _ := io.ReadAll(r.Body)
		var body map[string]interface{}
		json.Unmarshal(data, &body)
		f.requests = append(f.requests, request{Method: r.Method, Path: r.URL.Path, Body: body})
		enc := json.NewEncoder(w)
		page := r.URL.Query().Get("page")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/user":
			enc.Encode(map[string]interface{}{"id": 1, "login": "ci-bot"})
		case r.Method == "GET" && r.URL.Path == "/api/v1/user/orgs":
			if page != "1" {
				enc.Encode([]interface{}{})
				return
			}
			enc.Encode([]map[string]interface{}{{"id": 2, "username": "acme-git"}})
		case r.Method == "GET" && r.URL.Path == "/api/v1/orgs/acme-git/repos":
			if r.URL.Query().Get("limit") != "50" || page != "1" {
				enc.Encode([]interface{}{})
				return
			}
			enc.Encode([]map[string]interface{}{
				{"id": 11, "full_name": "acme-git/site", "owner": map[string]interface{}{"login": "acme-git"}},
				{"id": 12, "full_name": "acme-git/tools", "owner": map[string]interface{}{"login": "acme-git"}},
			})
		case r.Method == "GET" && r.URL.Path == "/api/v1/user/repos":
			enc.Encode([]map[string]interface{}{
				{"id": 20, "full_name": "ci-bot/own", "owner": map[string]interface{}{"login": "ci-bot"}},
				{"id": 11, "full_name": "acme-git/site", "owner": map[string]interface{}{"login": "acme-git"}},
			})
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/hooks"):
			w.WriteHeader(http.StatusCreated)
			enc.Encode(map[string]interface{}{"id": 5})
		case r.Method == "DELETE" && strings.Contains(r.URL.Path, "/hooks/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "POST" && strings.Contains(r.URL.Path, "/statuses/"):
			w.WriteHeader(http.StatusCreated)
			enc.Encode(map[string]interface{}{"id": 1})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

var mgr = orgmanager.Actor{ID: "mgr"}

func testProvider(t *testing.T, platform *Provider) (*Provider, *teststore.Store, *fakeGitea, string) {
	t.Helper()
	f := &fakeGitea{token: "gtok"}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	st := teststore.New()
	master := make([]byte, 32)
	rand.Read(master)
	platform.BaseProvider = scmtoken.NewBaseProviderWith(platform, st, githubapp.NewKeys(master),
		func(path string) string { return "https://ci.example.com" + path })
	return platform, st, f, srv.URL
}

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func pushPayload(repo string, id int64) []byte {
	owner := strings.SplitN(repo, "/", 2)[0]
	name := strings.SplitN(repo, "/", 2)[1]
	b, _ := json.Marshal(map[string]interface{}{
		"ref": "refs/heads/main", "before": "aaa", "after": "0123456789abcdef0123456789abcdef01234567",
		"repository": map[string]interface{}{"id": id, "name": name, "full_name": repo,
			"owner":     map[string]interface{}{"login": owner},
			"clone_url": "https://git.example.com/" + repo + ".git"},
		"sender": map[string]interface{}{"id": 7, "login": "alice"},
	})
	return b
}

func eventRequest(body []byte, headers map[string]string) *http.Request {
	r := httptest.NewRequest("POST", "/api/v1/integrations/gitea/x/webhook", bytes.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

func TestSignature(t *testing.T) {
	body := []byte(`{"a":1}`)
	sig := sign("s3cret", body)
	if !ValidSignature("s3cret", body, sig) || !ValidSignature("s3cret", body, "sha256="+sig) {
		t.Fatal("valid signature rejected")
	}
	if ValidSignature("other", body, sig) || ValidSignature("", body, sig) || ValidSignature("s3cret", body, "zz") {
		t.Fatal("invalid signature accepted")
	}
	p := newProvider(forge.Forgejo, "Forgejo")
	h := http.Header{}
	h.Set("X-Forgejo-Signature", sig)
	if !p.VerifySignature("s3cret", h, body) {
		t.Fatal("forgejo header rejected")
	}
	h = http.Header{}
	h.Set("X-Gitea-Signature", sig)
	if !p.VerifySignature("s3cret", h, body) || p.VerifySignature("s3cret", http.Header{}, body) {
		t.Fatal("gitea header")
	}
}

func TestGiteaFlow(t *testing.T) {
	p, st, f, base := testProvider(t, newProvider(forge.Gitea, "Gitea"))
	ctx := context.Background()

	// Only the managers, valid token.
	if _, err := p.Create(ctx, orgmanager.Actor{ID: "dev"}, "acme", json.RawMessage(`{"url":"`+base+`","token":"gtok"}`)); !errors.Is(err, integration.ErrForbidden) {
		t.Fatalf("expected forbidden: %v", err)
	}
	if _, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"url":"`+base+`","token":"bad"}`)); !errors.Is(err, integration.ErrInvalid) {
		t.Fatalf("expected invalid token: %v", err)
	}
	if _, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"token":"gtok"}`)); !errors.Is(err, integration.ErrInvalid) {
		t.Fatalf("expected url mandatory: %v", err)
	}
	res, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"name":"forge","url":"`+base+`/","token":"gtok","identity_provider":"gitea"}`))
	if err != nil {
		t.Fatal(err)
	}
	v := res.Integration
	if res.Browser != nil || v.Provider != "gitea" || v.Status != scmtoken.StatusActive ||
		v.URLs["webhook"] != "https://ci.example.com/api/v1/integrations/gitea/"+v.ID+"/webhook" ||
		v.URLs["token_settings"] != base+"/user/settings/applications" {
		t.Fatalf("unexpected view %+v", v)
	}
	if d := v.Details.(scmtoken.IntegrationDetails); d.Login != "ci-bot" || d.URL != base || !d.HasToken || !d.HasWebhookSecret {
		t.Fatalf("unexpected details %+v", d)
	}
	raw, _ := json.Marshal(st.Docs[scmtoken.IntegrationsColl][v.ID])
	if strings.Contains(string(raw), "gtok") {
		t.Fatal("token stored in clear")
	}
	if l, err := p.List(mgr, "acme"); err != nil || len(l) != 1 {
		t.Fatalf("list: %+v %v", l, err)
	}
	step, err := p.Connect(mgr, "acme", v.ID)
	if err != nil || step.URL != base+"/user/settings/applications" {
		t.Fatalf("connect: %+v %v", step, err)
	}

	// Connections: the user of the token and its organizations.
	conns, err := p.Connections(mgr, "acme", v.ID)
	if err != nil || len(conns) != 2 || conns[0].ID != "ci-bot" || conns[1].ID != "acme-git" ||
		conns[1].AccountType != "organization" || !conns[1].Verified {
		t.Fatalf("connections: %+v %v", conns, err)
	}
	repos, err := p.Repositories(ctx, mgr, "acme", v.ID, "acme-git")
	if err != nil || len(repos) != 2 || repos[0].Repo != "acme-git/site" || repos[0].Mapped {
		t.Fatalf("repos: %+v %v", repos, err)
	}
	if repos, err := p.Repositories(ctx, mgr, "acme", v.ID, "ci-bot"); err != nil || len(repos) != 1 || repos[0].Repo != "ci-bot/own" {
		t.Fatalf("user repos: %+v %v", repos, err)
	}
	if _, err := p.Repositories(ctx, mgr, "acme", v.ID, "other"); !errors.Is(err, integration.ErrNotFound) {
		t.Fatalf("expected not found namespace: %v", err)
	}

	// Mapping: the webhook is created with the URL and the secret.
	if _, err := p.SetRepositories(mgr, "acme", v.ID, "acme-git", []integration.RepoSpec{{Repo: "acme-git/missing", Project: "web"}}); !errors.Is(err, integration.ErrInvalid) {
		t.Fatalf("expected invalid repository: %v", err)
	}
	conn, err := p.SetRepositories(mgr, "acme", v.ID, "acme-git", []integration.RepoSpec{{Repo: "ACME-git/site", Project: "web"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(conn.Repositories) != 1 || conn.Repositories[0].Repo != "acme-git/site" || conn.LinkedBy != "mgr" {
		t.Fatalf("unexpected connection %+v", conn)
	}
	hooks := f.find("POST", "/api/v1/repos/acme-git/site/hooks")
	if len(hooks) != 1 {
		t.Fatalf("hooks: %+v", hooks)
	}
	hb := hooks[0].Body
	cfg := hb["config"].(map[string]interface{})
	secret := cfg["secret"].(string)
	if hb["type"] != "gitea" || cfg["url"] != v.URLs["webhook"] || len(secret) != 64 || cfg["content_type"] != "json" {
		t.Fatalf("unexpected hook %+v", hb)
	}
	// Same mapping: the hook is kept.
	if _, err := p.SetRepositories(mgr, "acme", v.ID, "acme-git", []integration.RepoSpec{{Repo: "acme-git/site", Project: "web", Filter: "main"}}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.find("POST", "/api/v1/repos/acme-git/site/hooks")); n != 1 {
		t.Fatalf("hook created again: %d", n)
	}

	// Events.
	body := pushPayload("acme-git/site", 11)
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(body, map[string]string{"X-Gitea-Event": "push",
		"X-Gitea-Signature": sign("wrong", body)}), integration.EventOptions{}); !errors.Is(err, integration.ErrInvalidSignature) {
		t.Fatalf("expected invalid signature: %v", err)
	}
	other := pushPayload("acme-git/tools", 12)
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(other, map[string]string{"X-Gitea-Event": "push",
		"X-Gitea-Signature": sign(secret, other)}), integration.EventOptions{}); !errors.Is(err, integration.ErrIgnored) {
		t.Fatalf("expected ignored (not mapped): %v", err)
	}
	ev, err := p.HandleEvent(ctx, v.ID, eventRequest(body, map[string]string{"X-Gitea-Event": "push",
		"X-Gitea-Signature": sign(secret, body)}), integration.EventOptions{StatusContext: "mottainai"})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Project.ID != "p1" || ev.Filter != "main" || ev.LinkedBy != "mgr" || ev.IdentityProvider != "gitea" ||
		ev.Context.User != "7" || ev.Context.Forge != forge.Gitea ||
		ev.SourceRef != "integration:gitea:"+v.ID+":acme-git/site" {
		t.Fatalf("unexpected event %+v %+v", ev, ev.Context)
	}
	if u, pass, err := ev.CloneAuth(ctx); err != nil || u != "ci-bot" || pass != "gtok" {
		t.Fatalf("clone auth: %s %s %v", u, pass, err)
	}

	// Status reported with the token.
	if err := ev.Reporter.SetStatus(ev.Context, forge.NewStatus(forge.StateRunning, "running", "https://ci/t/1")); err != nil {
		t.Fatal(err)
	}
	sts := f.find("POST", "/api/v1/repos/acme-git/site/statuses/0123456789abcdef0123456789abcdef01234567")
	if len(sts) != 1 || sts[0].Body["state"] != "pending" || sts[0].Body["context"] != "mottainai" ||
		sts[0].Body["target_url"] != "https://ci/t/1" {
		t.Fatalf("statuses: %+v", sts)
	}

	// Source credentials only for the mapped project.
	ref := strings.TrimPrefix(ev.SourceRef, "integration:gitea:")
	if c, err := p.SourceCredentials(ctx, ref, "o1", "p1"); err != nil || string(c) != "auth:ci-bot:gtok" {
		t.Fatalf("source credentials: %q %v", c, err)
	}
	if _, err := p.SourceCredentials(ctx, ref, "o1", "p2"); err == nil {
		t.Fatal("credentials for another project")
	}
	if _, err := p.SourceCredentials(ctx, ref, "o2", "p1"); err == nil {
		t.Fatal("credentials for another organization")
	}

	// Clone token.
	if _, err := p.Update(ctx, mgr, "acme", v.ID, json.RawMessage(`{"clone_token":"ro","clone_username":"reader"}`)); err != nil {
		t.Fatal(err)
	}
	if c, err := p.SourceCredentials(ctx, ref, "o1", "p1"); err != nil || string(c) != "auth:reader:ro" {
		t.Fatalf("clone token: %q %v", c, err)
	}

	// Unmapping removes the webhook.
	conn, err = p.SetRepositories(mgr, "acme", v.ID, "acme-git", nil)
	if err != nil || len(conn.Repositories) != 0 {
		t.Fatalf("unmap: %+v %v", conn, err)
	}
	if d := f.find("DELETE", "/api/v1/repos/acme-git/site/hooks/5"); len(d) != 1 {
		t.Fatalf("hook not removed: %+v", d)
	}
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(body, map[string]string{"X-Gitea-Event": "push",
		"X-Gitea-Signature": sign(secret, body)}), integration.EventOptions{}); !errors.Is(err, integration.ErrIgnored) {
		t.Fatalf("expected ignored after unmap: %v", err)
	}

	// Disconnect and delete remove the hooks.
	if _, err := p.SetRepositories(mgr, "acme", v.ID, "acme-git", []integration.RepoSpec{{Repo: "acme-git/tools", Project: "api"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.Disconnect(mgr, "acme", v.ID, "acme-git"); err != nil {
		t.Fatal(err)
	}
	if d := f.find("DELETE", "/api/v1/repos/acme-git/tools/hooks/5"); len(d) != 1 {
		t.Fatalf("hook not removed on disconnect: %+v", d)
	}
	if err := p.Disconnect(mgr, "acme", v.ID, "acme-git"); !errors.Is(err, integration.ErrNotFound) {
		t.Fatalf("expected not found: %v", err)
	}
	if _, err := p.SetRepositories(mgr, "acme", v.ID, "acme-git", []integration.RepoSpec{{Repo: "acme-git/site", Project: "web"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete(mgr, "acme", v.ID); err != nil {
		t.Fatal(err)
	}
	if d := f.find("DELETE", "/api/v1/repos/acme-git/site/hooks/5"); len(d) != 2 {
		t.Fatalf("hook not removed on delete: %+v", d)
	}
	if len(st.Docs[scmtoken.ConnectionsColl]) != 0 || len(st.Docs[scmtoken.IntegrationsColl]) != 0 {
		t.Fatal("documents not removed")
	}
	if _, err := p.HandleEvent(ctx, v.ID, eventRequest(body, nil), integration.EventOptions{}); !errors.Is(err, integration.ErrNotFound) {
		t.Fatalf("expected not found: %v", err)
	}
}

func TestForgejo(t *testing.T) {
	p, _, f, base := testProvider(t, newProvider(forge.Forgejo, "Forgejo"))
	ctx := context.Background()
	if p.Type() != ForgejoType || p.Label() != "Forgejo" {
		t.Fatalf("type %s label %s", p.Type(), p.Label())
	}
	res, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"url":"`+base+`","token":"gtok"}`))
	if err != nil {
		t.Fatal(err)
	}
	id := res.Integration.ID
	if _, err := p.SetRepositories(mgr, "acme", id, "acme-git", []integration.RepoSpec{{Repo: "acme-git/site", Project: "web"}}); err != nil {
		t.Fatal(err)
	}
	hooks := f.find("POST", "/api/v1/repos/acme-git/site/hooks")
	if len(hooks) != 1 || hooks[0].Body["type"] != "forgejo" {
		t.Fatalf("hooks: %+v", hooks)
	}
	secret := hooks[0].Body["config"].(map[string]interface{})["secret"].(string)
	body := pushPayload("acme-git/site", 11)
	// Only the Forgejo headers.
	ev, err := p.HandleEvent(ctx, id, eventRequest(body, map[string]string{"X-Forgejo-Event": "push",
		"X-Forgejo-Signature": sign(secret, body)}), integration.EventOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Context.Forge != forge.Forgejo || ev.SourceRef != "integration:forgejo:"+id+":acme-git/site" {
		t.Fatalf("unexpected event %+v", ev.Context)
	}
	// A Forgejo integration isn't visible from the Gitea provider.
	gp := newProvider(forge.Gitea, "Gitea")
	gp.BaseProvider = scmtoken.NewBaseProviderWith(gp, p.Store, p.Keys, p.BuildURL)
	if _, err := gp.Show(mgr, "acme", id); !errors.Is(err, integration.ErrNotFound) {
		t.Fatalf("expected not found from gitea: %v", err)
	}
	if l, _ := gp.List(mgr, "acme"); len(l) != 0 {
		t.Fatalf("gitea list: %+v", l)
	}
}
