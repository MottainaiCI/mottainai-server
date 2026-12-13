/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package githubapp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// --- store ---

type memStore struct {
	docs     map[string]map[string]map[string]interface{}
	orgs     map[string]organization.Organization
	projects map[string]project.Project
	users    map[string]user.User
}

func cp(d map[string]interface{}) map[string]interface{} {
	b, _ := json.Marshal(d)
	ans := map[string]interface{}{}
	json.Unmarshal(b, &ans)
	return ans
}

func (m *memStore) GetDocument(c, id string) (map[string]interface{}, error) {
	if d, ok := m.docs[c][id]; ok {
		return cp(d), nil
	}
	return nil, nil
}
func (m *memStore) PutDocument(c, id string, d map[string]interface{}) error {
	if m.docs[c] == nil {
		m.docs[c] = map[string]map[string]interface{}{}
	}
	m.docs[c][id] = cp(d)
	return nil
}
func (m *memStore) InsertDocument(c, id string, d map[string]interface{}) error {
	if _, ok := m.docs[c][id]; ok {
		return dbcommon.ErrDuplicate
	}
	return m.PutDocument(c, id, d)
}
func (m *memStore) DeleteDocument(c, id string) error { delete(m.docs[c], id); return nil }
func (m *memStore) FindDocuments(c string, f dbcommon.Filter, _ string) ([]dbcommon.DocItem, error) {
	ans := []dbcommon.DocItem{}
	for id, d := range m.docs[c] {
		ok := true
		for k, v := range f {
			if fmt.Sprint(d[k]) != fmt.Sprint(v) {
				ok = false
			}
		}
		if ok {
			ans = append(ans, dbcommon.DocItem{Id: id, Content: cp(d)})
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Id < ans[j].Id })
	return ans, nil
}
func (m *memStore) EnsureCollection(string, [][]string) error { return nil }

func (m *memStore) GetOrganizationByName(name string) (organization.Organization, error) {
	for _, o := range m.orgs {
		if o.Name == name {
			return o, nil
		}
	}
	return organization.Organization{}, errors.New("not found")
}
func (m *memStore) GetOrganization(id string) (organization.Organization, error) {
	return m.orgs[id], nil
}
func (m *memStore) GetProjectByName(orgID, name string) (project.Project, error) {
	for _, p := range m.projects {
		if p.OrgID == orgID && p.Name == name {
			return p, nil
		}
	}
	return project.Project{}, errors.New("not found")
}
func (m *memStore) GetProject(id string) (project.Project, error) { return m.projects[id], nil }
func (m *memStore) GetUser(id string) (user.User, error)          { return m.users[id], nil }
func (m *memStore) GetUserByIdentity(provider, id string) (user.User, error) {
	for _, u := range m.users {
		if i, ok := u.Identities[provider]; ok && i.ID == id {
			return u, nil
		}
	}
	return user.User{}, errors.New("not found")
}

func newStore() *memStore {
	s := &memStore{docs: map[string]map[string]map[string]interface{}{},
		orgs:     map[string]organization.Organization{},
		projects: map[string]project.Project{},
		users:    map[string]user.User{}}
	s.orgs["o1"] = organization.Organization{ID: "o1", Name: "acme", Managers: []string{"mgr"}, Members: []string{"mgr", "dev", "out"}}
	s.projects["p1"] = project.Project{ID: "p1", OrgID: "o1", Name: "web", Members: []string{"dev"}}
	s.users["mgr"] = user.User{ID: "mgr", Name: "mgr"}
	s.users["dev"] = user.User{ID: "dev", Name: "dev", Identities: map[string]user.Identity{"github": {ID: "100", Provider: "github"}}}
	s.users["out"] = user.User{ID: "out", Name: "out", Identities: map[string]user.Identity{"github": {ID: "200", Provider: "github"}}}
	return s
}

// --- fake GitHub ---

type fakeGitHub struct {
	mu        sync.Mutex
	pem       string
	checkRuns []map[string]interface{}
	tokenReqs []map[string]interface{}
	userInsts []int64
}

func (f *fakeGitHub) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		auth := r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == "POST" && r.URL.Path == "/app-manifests/CODE/conversions":
			json.NewEncoder(w).Encode(map[string]interface{}{"id": 77, "slug": "acme-ci", "name": "acme-ci",
				"client_id": "Iv1.x", "client_secret": "csecret", "webhook_secret": "whsecret", "pem": f.pem,
				"owner": map[string]interface{}{"login": "acme-gh"}, "html_url": "https://github.com/apps/acme-ci"})
		case r.Method == "GET" && r.URL.Path == "/app/installations/42":
			if !strings.HasPrefix(auth, "Bearer ey") {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"id": 42, "repository_selection": "selected",
				"account": map[string]interface{}{"login": "acme-gh", "type": "Organization"}})
		case r.Method == "POST" && r.URL.Path == "/app/installations/42/access_tokens":
			var req map[string]interface{}
			json.Unmarshal(body, &req)
			f.tokenReqs = append(f.tokenReqs, req)
			json.NewEncoder(w).Encode(map[string]interface{}{"token": "ghs_inst", "expires_at": "2099-01-01T00:00:00Z"})
		case r.Method == "POST" && r.URL.Path == "/login/oauth/access_token":
			v, _ := url.ParseQuery(string(body))
			if v.Get("code") != "OAUTH" || v.Get("client_secret") != "csecret" {
				json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"access_token": "ghu_user"})
		case r.Method == "GET" && r.URL.Path == "/user":
			json.NewEncoder(w).Encode(map[string]interface{}{"login": "mgr-gh", "id": 300})
		case r.Method == "GET" && r.URL.Path == "/user/installations":
			var l []map[string]interface{}
			for _, id := range f.userInsts {
				l = append(l, map[string]interface{}{"id": id})
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"total_count": len(l), "installations": l})
		case r.Method == "GET" && r.URL.Path == "/installation/repositories":
			json.NewEncoder(w).Encode(map[string]interface{}{"total_count": 2, "repositories": []map[string]interface{}{
				{"full_name": "acme-gh/site"}, {"full_name": "acme-gh/tools"}}})
		case r.Method == "POST" && r.URL.Path == "/repos/acme-gh/site/check-runs":
			var req map[string]interface{}
			json.Unmarshal(body, &req)
			req["_method"] = "create"
			f.checkRuns = append(f.checkRuns, req)
			json.NewEncoder(w).Encode(map[string]interface{}{"id": 9})
		case r.Method == "PATCH" && r.URL.Path == "/repos/acme-gh/site/check-runs/9":
			var req map[string]interface{}
			json.Unmarshal(body, &req)
			req["_method"] = "update"
			f.checkRuns = append(f.checkRuns, req)
			json.NewEncoder(w).Encode(map[string]interface{}{"id": 9})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}
}

func newTestService(t *testing.T) (*Service, *memStore, *fakeGitHub, string) {
	t.Helper()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	gh := &fakeGitHub{pem: pemKey, userInsts: []int64{42}}
	srv := httptest.NewServer(gh.handler(t))
	t.Cleanup(srv.Close)
	st := newStore()
	master := make([]byte, 32)
	rand.Read(master)
	s := &Service{Store: st, Keys: NewKeys(master),
		BuildURL: func(p string) string { return "https://ci.example.com" + p }}
	return s, st, gh, srv.URL
}

var mgr = orgmanager.Actor{ID: "mgr"}

func TestCrypto(t *testing.T) {
	k := NewKeys([]byte("0123456789abcdef0123456789abcdef"))
	sealed, err := k.Seal("a1", "private_key", "secret")
	if err != nil || sealed == "" || strings.Contains(sealed, "secret") {
		t.Fatalf("seal: %q %v", sealed, err)
	}
	if v, err := k.Open("a1", "private_key", sealed); err != nil || v != "secret" {
		t.Fatalf("open: %q %v", v, err)
	}
	// Bound to app and field.
	if _, err := k.Open("a2", "private_key", sealed); err == nil {
		t.Fatal("value opened with another app id")
	}
	if _, err := k.Open("a1", "client_secret", sealed); err == nil {
		t.Fatal("value opened with another field")
	}
	if _, err := NewKeys(nil).Seal("a", "f", "v"); !errors.Is(err, ErrNoMasterKey) {
		t.Fatalf("expected ErrNoMasterKey: %v", err)
	}

	st, _ := k.SignState(State{Kind: "install", AppID: "a1", UserID: "u"})
	if s, err := k.VerifyState(st, "install"); err != nil || s.AppID != "a1" {
		t.Fatalf("verify: %v %v", s, err)
	}
	if _, err := k.VerifyState(st, "manifest"); err == nil {
		t.Fatal("state accepted with another kind")
	}
	if _, err := k.VerifyState(st[:len(st)-2]+"xx", "install"); err == nil {
		t.Fatal("tampered state accepted")
	}
	expired, _ := k.SignState(State{Kind: "install", Expires: 1})
	if _, err := k.VerifyState(expired, "install"); err == nil {
		t.Fatal("expired state accepted")
	}
}

func TestManifestInstallAndEvents(t *testing.T) {
	s, st, gh, ghURL := newTestService(t)
	ctx := context.Background()
	HTTPClient = http.DefaultClient

	// Only the managers.
	if _, err := s.StartManifest(orgmanager.Actor{ID: "dev"}, "acme", ManifestSpec{Name: "x"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden: %v", err)
	}

	start, err := s.StartManifest(mgr, "acme", ManifestSpec{Name: "acme-ci", GitHubOrg: "acme-gh",
		Endpoint: Endpoint{WebURL: ghURL, APIURL: ghURL, IdentityProvider: "github"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(start.Action, ghURL+"/organizations/acme-gh/settings/apps/new?state=") {
		t.Fatalf("unexpected action %s", start.Action)
	}
	var manifest map[string]interface{}
	json.Unmarshal([]byte(start.Manifest), &manifest)
	base := "https://ci.example.com/api/v1/integrations/github-app/" + start.ID
	if manifest["hook_attributes"].(map[string]interface{})["url"] != base+"/webhook" ||
		manifest["setup_url"] != base+"/callback/setup" ||
		manifest["redirect_url"] != base+"/callback/manifest" ||
		manifest["request_oauth_on_install"] != true {
		t.Fatalf("unexpected manifest %s", start.Manifest)
	}

	app, err := s.CompleteManifest(ctx, start.ID, "CODE", start.State)
	if err != nil {
		t.Fatal(err)
	}
	if app.Status != StatusActive || app.AppID != 77 || app.Slug != "acme-ci" || app.Owner != "acme-gh" {
		t.Fatalf("unexpected app %+v", app)
	}
	// Credentials encrypted at rest.
	raw := st.docs[AppsColl][app.ID]
	data, _ := json.Marshal(raw)
	for _, secret := range []string{"csecret", "whsecret", "PRIVATE KEY"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("credential %s stored in clear", secret)
		}
	}
	if ws, _ := s.WebhookSecret(app); ws != "whsecret" {
		t.Fatalf("unexpected webhook secret %q", ws)
	}
	// The state can't be reused.
	if _, err := s.CompleteManifest(ctx, start.ID, "CODE", start.State); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict: %v", err)
	}

	// Installation: the GitHub user must access the installation.
	installURL, err := s.InstallURL(mgr, "acme", app.ID)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(installURL)
	state := u.Query().Get("state")
	if u.Path != "/apps/acme-ci/installations/new" || state == "" {
		t.Fatalf("unexpected install URL %s", installURL)
	}
	gh.userInsts = []int64{1}
	if _, err := s.CompleteSetup(ctx, app.ID, 42, "OAUTH", state); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden without access: %v", err)
	}
	gh.userInsts = []int64{42}
	inst, err := s.CompleteSetup(ctx, app.ID, 42, "OAUTH", state)
	if err != nil {
		t.Fatal(err)
	}
	if !inst.Verified || inst.LinkedBy != "mgr" || inst.GitHubLogin != "mgr-gh" || inst.Account != "acme-gh" || inst.OrgID != "o1" {
		t.Fatalf("unexpected installation %+v", inst)
	}

	// Repositories: explicit mapping.
	repos, err := s.InstallationRepos(ctx, mgr, "acme", app.ID, 42)
	if err != nil || len(repos) != 2 || repos[0].Mapped {
		t.Fatalf("unexpected repos %+v %v", repos, err)
	}
	if _, err := s.Resolve(app, 42, "acme-gh/site"); !errors.Is(err, ErrNotMapped) {
		t.Fatalf("unmapped repository resolved: %v", err)
	}
	if _, err := s.SetRepositories(mgr, "acme", app.ID, 42, []RepoSpec{{Repo: "acme-gh/site", Project: "missing"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid project: %v", err)
	}
	if _, err := s.SetRepositories(mgr, "acme", app.ID, 42, []RepoSpec{{Repo: "acme-gh/site", Project: "web"}}); err != nil {
		t.Fatal(err)
	}
	target, err := s.Resolve(app, 42, "acme-gh/site")
	if err != nil || target.Project.ID != "p1" {
		t.Fatalf("resolve: %+v %v", target, err)
	}

	// Owner: author linked and member, else the manager.
	ev := &integration.Event{Project: target.Project, IdentityProvider: app.IdentityProvider,
		LinkedBy: target.Installation.LinkedBy}
	if u, author, err := integration.ResolveOwner(st, ev, "100", false); err != nil || u.ID != "dev" || !author {
		t.Fatalf("owner of a linked author: %v %v %v", u, author, err)
	}
	if u, author, err := integration.ResolveOwner(st, ev, "200", false); err != nil || u.ID != "mgr" || author {
		t.Fatalf("owner of a non member: %v %v %v", u, author, err)
	}
	if _, _, err := integration.ResolveOwner(st, ev, "999", true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("internal only: %v", err)
	}

	// Source credentials: restricted token only for the mapped project.
	ref := SourceRef(app.ID, 42, "acme-gh/site")
	if ref != "integration:github-app:"+app.ID+":42:acme-gh/site" {
		t.Fatalf("unexpected source ref %s", ref)
	}
	registry := integration.NewRegistry(&Provider{Service: s})
	if _, err := registry.SourceCredentials(ctx, ref, "o1", "other"); err == nil {
		t.Fatal("credentials for another project")
	}
	creds, err := registry.SourceCredentials(ctx, ref, "o1", "p1")
	if err != nil || string(creds) != "auth:x-access-token:ghs_inst" {
		t.Fatalf("credentials: %q %v", creds, err)
	}
	last := gh.tokenReqs[len(gh.tokenReqs)-1]
	if fmt.Sprint(last["repositories"]) != "[site]" || fmt.Sprint(last["permissions"]) != "map[contents:read]" {
		t.Fatalf("token not restricted: %v", last)
	}

	// Check runs: created and then updated.
	c, _ := s.Client(app)
	checks := NewChecksForge(c, 42, "mottainai")
	gctx := &forge.GitContext{Owner: "acme-gh", Repo: "site", Commit: "abc", KindEvent: forge.EventPush}
	if err := checks.SetStatus(gctx, forge.NewStatus(forge.StatePending, "pending", "https://ci/t/1")); err != nil {
		t.Fatal(err)
	}
	if err := checks.SetStatus(gctx, forge.NewStatus(forge.StateSuccess, "done", "https://ci/t/1")); err != nil {
		t.Fatal(err)
	}
	if len(gh.checkRuns) != 2 || gh.checkRuns[0]["_method"] != "create" || gh.checkRuns[0]["status"] != "queued" ||
		gh.checkRuns[1]["_method"] != "update" || gh.checkRuns[1]["conclusion"] != "success" {
		t.Fatalf("unexpected check runs %v", gh.checkRuns)
	}

	// Events: repository removed and installation deleted.
	if err := s.InstallationEvent(app, "installation_repositories", "removed", 42, []string{"acme-gh/site"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(app, 42, "acme-gh/site"); !errors.Is(err, ErrNotMapped) {
		t.Fatal("mapping of a removed repository kept")
	}
	if err := s.InstallationEvent(app, "installation", "deleted", 42, nil); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.ListInstallations(mgr, "acme", app.ID); len(l) != 0 {
		t.Fatalf("installation not removed: %v", l)
	}
	if err := s.DeleteApp(mgr, "acme", app.ID); err != nil {
		t.Fatal(err)
	}
}

func TestImport(t *testing.T) {
	s, _, gh, _ := newTestService(t)
	if _, err := s.ImportApp(mgr, "acme", ImportSpec{AppID: 1, Slug: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid: %v", err)
	}
	v, err := s.ImportApp(mgr, "acme", ImportSpec{AppID: 5, Slug: "acme-ent", PrivateKey: gh.pem,
		WebhookSecret: "w", Endpoint: Endpoint{WebURL: "https://ghe.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	d := v.Details.(AppDetails)
	if d.APIURL != "https://ghe.example.com/api/v3/" || d.IdentityProvider != "" || !d.HasPrivateKey ||
		v.Provider != ProviderType || v.URLs["webhook"] != "https://ci.example.com/api/v1/integrations/github-app/"+v.ID+"/webhook" {
		t.Fatalf("unexpected view %+v", v)
	}
	name := "Enterprise"
	prov := "ghe"
	if v, err = s.UpdateApp(mgr, "acme", v.ID, UpdateSpec{Name: &name, IdentityProvider: &prov}); err != nil || v.Name != name || v.Details.(AppDetails).IdentityProvider != "ghe" {
		t.Fatalf("update: %+v %v", v, err)
	}
	if l, err := s.ListApps(mgr, "acme"); err != nil || len(l) != 1 {
		t.Fatalf("list: %v %v", l, err)
	}
	if _, err := s.ListApps(orgmanager.Actor{ID: "dev"}, "acme"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden: %v", err)
	}
}

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestValidSignature(t *testing.T) {
	body := []byte(`{"action":"created"}`)
	sig := sign("s3cret", body)
	if !ValidSignature("s3cret", body, sig) {
		t.Fatal("valid signature refused")
	}
	for _, c := range []struct{ secret, sig string }{
		{"other", sig}, {"", sig}, {"s3cret", "sha1=abc"}, {"s3cret", "sha256=zz"}, {"s3cret", ""},
	} {
		if ValidSignature(c.secret, body, c.sig) {
			t.Errorf("invalid signature accepted: %+v", c)
		}
	}
}

// TestProvider exercises the generic interface: creation (manifest and
// import), callbacks, connections and events.
func TestProvider(t *testing.T) {
	s, _, gh, ghURL := newTestService(t)
	HTTPClient = http.DefaultClient
	ctx := context.Background()
	var p integration.SCMProvider = &Provider{Service: s}

	if _, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"mode":"bad"}`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid mode: %v", err)
	}
	res, err := p.Create(ctx, mgr, "acme", json.RawMessage(`{"name":"acme-ci","web_url":"`+ghURL+`","api_url":"`+ghURL+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Integration.Status != StatusPending || res.Browser == nil || res.Browser.Method != "POST" || res.Browser.Fields["manifest"] == "" {
		t.Fatalf("unexpected create result %+v", res)
	}
	u, _ := url.Parse(res.Browser.URL)
	id := res.Integration.ID
	cb, err := p.Callback(ctx, id, StepManifest, url.Values{"code": {"CODE"}, "state": {u.Query().Get("state")}})
	if err != nil || cb.Action != "created" {
		t.Fatalf("manifest callback: %+v %v", cb, err)
	}
	if _, err := p.Callback(ctx, id, "bad", url.Values{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected unknown step: %v", err)
	}

	step, err := p.Connect(mgr, "acme", id)
	if err != nil || step.Method != "GET" {
		t.Fatalf("connect: %+v %v", step, err)
	}
	if _, err := p.Callback(ctx, id, StepSetup, url.Values{"installation_id": {"42"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("setup without state: %v", err)
	}
	su, _ := url.Parse(step.URL)
	cb, err = p.Callback(ctx, id, StepSetup, url.Values{"installation_id": {"42"}, "code": {"OAUTH"},
		"state": {su.Query().Get("state")}})
	if err != nil || cb.Action != "connected" {
		t.Fatalf("setup callback: %+v %v", cb, err)
	}
	conns, err := p.Connections(mgr, "acme", id)
	if err != nil || len(conns) != 1 || conns[0].ID != "42" || !conns[0].Verified || conns[0].ExternalLogin != "mgr-gh" {
		t.Fatalf("connections: %+v %v", conns, err)
	}
	if _, err := p.SetRepositories(mgr, "acme", id, "x", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid connection id: %v", err)
	}
	if c, err := p.SetRepositories(mgr, "acme", id, "42", []integration.RepoSpec{{Repo: "acme-gh/site", Project: "web"}}); err != nil || len(c.Repositories) != 1 {
		t.Fatalf("set repositories: %+v %v", c, err)
	}

	// Events.
	app, _ := s.LoadApp(id)
	secret, _ := s.WebhookSecret(app)
	event := func(kind string, payload map[string]interface{}, secret string) (*integration.Event, error) {
		body, _ := json.Marshal(payload)
		r := httptest.NewRequest("POST", "/hook", strings.NewReader(string(body)))
		r.Header.Set("X-GitHub-Event", kind)
		r.Header.Set("X-Hub-Signature-256", sign(secret, body))
		r.Header.Set("Content-Type", "application/json")
		return p.HandleEvent(ctx, id, r, integration.EventOptions{StatusContext: "mottainai", PullRequests: true})
	}
	push := func(repo string) map[string]interface{} {
		owner, name, _ := strings.Cut(repo, "/")
		return map[string]interface{}{
			"ref": "refs/heads/main", "after": "abc", "installation": map[string]interface{}{"id": 42},
			"repository": map[string]interface{}{"full_name": repo, "name": name, "clone_url": "https://github.com/" + repo + ".git",
				"owner": map[string]interface{}{"login": owner}},
			"head_commit": map[string]interface{}{"id": "abc"},
			"sender":      map[string]interface{}{"id": 100},
		}
	}
	if _, err := event("push", push("acme-gh/site"), "wrong"); !errors.Is(err, integration.ErrInvalidSignature) {
		t.Fatalf("expected invalid signature: %v", err)
	}
	if _, err := event("push", push("acme-gh/tools"), secret); !errors.Is(err, integration.ErrIgnored) {
		t.Fatalf("unmapped repository: %v", err)
	}
	if ev, err := event("ping", map[string]interface{}{}, secret); ev != nil || err != nil {
		t.Fatalf("ping: %v %v", ev, err)
	}
	ev, err := event("push", push("acme-gh/site"), secret)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Project.ID != "p1" || ev.Context.Commit != "abc" || ev.Context.User != "100" || ev.LinkedBy != "mgr" ||
		ev.IdentityProvider != "" || ev.SourceRef != SourceRef(id, 42, "acme-gh/site") {
		t.Fatalf("unexpected event %+v", ev)
	}
	if u, pass, err := ev.CloneAuth(ctx); err != nil || u != "x-access-token" || pass != "ghs_inst" {
		t.Fatalf("clone auth: %s %s %v", u, pass, err)
	}
	if err := ev.Reporter.SetStatus(ev.Context, forge.NewStatus(forge.StatePending, "pending", "")); err != nil || len(gh.checkRuns) != 1 {
		t.Fatalf("reporter: %v %v", err, gh.checkRuns)
	}

	// The installation deleted on GitHub is removed.
	if ev, err := event("installation", map[string]interface{}{"action": "deleted",
		"installation": map[string]interface{}{"id": 42}}, secret); ev != nil || err != nil {
		t.Fatalf("installation event: %v %v", ev, err)
	}
	if conns, _ := p.Connections(mgr, "acme", id); len(conns) != 0 {
		t.Fatalf("installation not removed: %+v", conns)
	}
	if l, err := integration.NewRegistry(p).List(mgr, "acme"); err != nil || len(l) != 1 || l[0].Provider != ProviderType {
		t.Fatalf("registry list: %+v %v", l, err)
	}
}
