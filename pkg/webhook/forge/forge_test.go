/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forge

import (
	"crypto/hmac"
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

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

const (
	testSecret = "s3cr3t"
	testSha    = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
)

const giteaPushPayload = `{
  "ref": "refs/heads/develop",
  "before": "0000000000000000000000000000000000000001",
  "after": "4b825dc642cb6eb9a060e54bf8d69288fbee4904",
  "compare_url": "https://gitea.example.com/org/proj/compare/a...b",
  "commits": [{"id": "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "message": "fix"}],
  "head_commit": {"id": "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "message": "fix"},
  "repository": {
    "id": 1,
    "owner": {"id": 2, "login": "org", "username": "org"},
    "name": "proj",
    "full_name": "org/proj",
    "html_url": "https://gitea.example.com/org/proj",
    "ssh_url": "git@gitea.example.com:org/proj.git",
    "clone_url": "https://gitea.example.com/org/proj.git",
    "default_branch": "master"
  },
  "pusher": {"id": 3, "login": "alice", "username": "alice"},
  "sender": {"id": 3, "login": "alice", "username": "alice"}
}`

const forgejoPRPayload = `{
  "action": "synchronized",
  "number": 7,
  "pull_request": {
    "id": 70,
    "number": 7,
    "user": {"id": 5, "login": "bob"},
    "title": "Add feature",
    "state": "open",
    "merged": false,
    "base": {
      "label": "master", "ref": "master",
      "sha": "1111111111111111111111111111111111111111",
      "repo_id": 1,
      "repo": {"id": 1, "name": "proj", "full_name": "org/proj",
               "clone_url": "https://forgejo.example.com/org/proj.git"}
    },
    "head": {
      "label": "feature", "ref": "feature",
      "sha": "4b825dc642cb6eb9a060e54bf8d69288fbee4904",
      "repo_id": 9,
      "repo": {"id": 9, "name": "proj", "full_name": "bob/proj",
               "clone_url": "https://forgejo.example.com/bob/proj.git"}
    }
  },
  "repository": {
    "id": 1,
    "owner": {"id": 2, "login": "org"},
    "name": "proj",
    "full_name": "org/proj",
    "html_url": "https://forgejo.example.com/org/proj",
    "ssh_url": "git@forgejo.example.com:org/proj.git",
    "clone_url": "https://forgejo.example.com/org/proj.git"
  },
  "sender": {"id": 5, "login": "bob"}
}`

const giteaCreateTagPayload = `{
  "sha": "4b825dc642cb6eb9a060e54bf8d69288fbee4904",
  "ref": "v1.0.0",
  "ref_type": "tag",
  "repository": {
    "id": 1, "owner": {"id": 2, "login": "org"}, "name": "proj",
    "full_name": "org/proj",
    "clone_url": "https://gitea.example.com/org/proj.git"
  },
  "sender": {"id": 3, "login": "alice"}
}`

const githubPushPayload = `{
  "ref": "refs/heads/master",
  "before": "0000000000000000000000000000000000000001",
  "after": "4b825dc642cb6eb9a060e54bf8d69288fbee4904",
  "created": false,
  "deleted": false,
  "head_commit": {"id": "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "message": "fix"},
  "repository": {
    "id": 1,
    "name": "mottainai-server",
    "full_name": "MottainaiCI/mottainai-server",
    "owner": {"name": "MottainaiCI", "login": "MottainaiCI", "id": 10},
    "clone_url": "https://github.com/MottainaiCI/mottainai-server.git",
    "created_at": 1500000000,
    "pushed_at": 1500000001
  },
  "sender": {"login": "alice", "id": 42}
}`

func sign(body string) string {
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func newRequest(body string, headers map[string]string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/webhook/uid/x", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

func hasEnv(envs []string, env string) bool {
	for _, e := range envs {
		if e == env {
			return true
		}
	}
	return false
}

func TestGiteaPush(t *testing.T) {
	f, err := NewGiteaForge(&GiteaConfig{})
	if err != nil {
		t.Fatal(err)
	}

	req := newRequest(giteaPushPayload, map[string]string{
		"X-Gitea-Event":     "push",
		"X-Gitea-Signature": sign(giteaPushPayload),
	})
	ctx, err := f.Parse(req, &ParseOptions{Secret: testSecret})
	if err != nil {
		t.Fatal(err)
	}

	if ctx.Forge != Gitea || ctx.KindEvent != EventPush {
		t.Fatalf("unexpected forge/kind %s/%s", ctx.Forge, ctx.KindEvent)
	}
	if ctx.Owner != "org" || ctx.Repo != "proj" {
		t.Fatalf("unexpected owner/repo %s/%s", ctx.Owner, ctx.Repo)
	}
	if ctx.Commit != testSha || ctx.Checkout != testSha {
		t.Fatalf("unexpected commit %s", ctx.Commit)
	}
	if ctx.Ref != "refs/heads/develop" || ctx.FilterRef != "push-refs/heads/develop" {
		t.Fatalf("unexpected ref %s %s", ctx.Ref, ctx.FilterRef)
	}
	if ctx.CloneHTTPUrl != "https://gitea.example.com/org/proj.git" ||
		ctx.CloneSSHUrl != "git@gitea.example.com:org/proj.git" {
		t.Fatalf("unexpected clone urls %s %s", ctx.CloneHTTPUrl, ctx.CloneSSHUrl)
	}
	if ctx.User != "3" || ctx.PRNumber != 0 {
		t.Fatalf("unexpected user/pr %s %d", ctx.User, ctx.PRNumber)
	}
	for _, e := range []string{
		"GITEA_EVENT_TYPE=push",
		"GITEA_EVENT_REPO_NAME=proj",
		"GITEA_EVENT_REPO_OWNER=org",
		"GITEA_EVENT_REF=refs/heads/develop",
		"GITEA_EVENT_COMMIT=" + testSha,
		"GITEA_EVENT_USERNAME=alice",
	} {
		if !hasEnv(ctx.Envs, e) {
			t.Fatalf("env %s not found in %v", e, ctx.Envs)
		}
	}
}

func TestGiteaPushInvalidSignature(t *testing.T) {
	f, _ := NewGiteaForge(&GiteaConfig{})

	req := newRequest(giteaPushPayload, map[string]string{
		"X-Gitea-Event":     "push",
		"X-Gitea-Signature": sign(giteaPushPayload + "tampered"),
	})
	_, err := f.Parse(req, &ParseOptions{Secret: testSecret})
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}

	// Missing signature
	req = newRequest(giteaPushPayload, map[string]string{"X-Gitea-Event": "push"})
	_, err = f.Parse(req, &ParseOptions{Secret: testSecret})
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}
}

func TestGiteaTag(t *testing.T) {
	f, _ := NewGiteaForge(&GiteaConfig{})

	req := newRequest(giteaCreateTagPayload, map[string]string{
		"X-Gitea-Event":     "create",
		"X-Gitea-Signature": sign(giteaCreateTagPayload),
	})
	ctx, err := f.Parse(req, &ParseOptions{Secret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	if ctx.KindEvent != EventTag || ctx.Ref != "refs/tags/v1.0.0" || ctx.Commit != testSha {
		t.Fatalf("unexpected tag context %+v", ctx)
	}
	if !hasEnv(ctx.Envs, "GITEA_EVENT_TAG=v1.0.0") {
		t.Fatalf("tag env not found in %v", ctx.Envs)
	}

	// The push of the tag is ignored (handled by the create event)
	body := strings.Replace(giteaPushPayload, "refs/heads/develop", "refs/tags/v1.0.0", 1)
	req = newRequest(body, map[string]string{
		"X-Gitea-Event":     "push",
		"X-Gitea-Signature": sign(body),
	})
	_, err = f.Parse(req, &ParseOptions{Secret: testSecret})
	if !errors.Is(err, ErrEventIgnored) {
		t.Fatalf("expected event ignored, got %v", err)
	}
}

func TestForgejoPullRequest(t *testing.T) {
	f, err := NewForgejoForge(&GiteaConfig{})
	if err != nil {
		t.Fatal(err)
	}

	// Only the Forgejo headers.
	req := newRequest(forgejoPRPayload, map[string]string{
		"X-Forgejo-Event":     "pull_request",
		"X-Forgejo-Signature": sign(forgejoPRPayload),
	})
	ctx, err := f.Parse(req, &ParseOptions{Secret: testSecret, PullRequests: true})
	if err != nil {
		t.Fatal(err)
	}

	if ctx.Forge != Forgejo || ctx.KindEvent != EventPullRequest || !ctx.IsPullRequest() {
		t.Fatalf("unexpected forge/kind %s/%s", ctx.Forge, ctx.KindEvent)
	}
	if ctx.PRNumber != 7 || ctx.Checkout != "7" {
		t.Fatalf("unexpected PR number %d %s", ctx.PRNumber, ctx.Checkout)
	}
	if ctx.Commit != testSha || ctx.Owner != "org" || ctx.Repo != "proj" {
		t.Fatalf("unexpected commit/owner/repo %s %s %s", ctx.Commit, ctx.Owner, ctx.Repo)
	}
	if ctx.FilterRef != "pull_request-master" || ctx.Ref != "feature" {
		t.Fatalf("unexpected refs %s %s", ctx.FilterRef, ctx.Ref)
	}
	// Clone of the base repository (PR refs) and the source is the fork.
	if ctx.CloneHTTPUrl != "https://forgejo.example.com/org/proj.git" ||
		ctx.UserRepo != "https://forgejo.example.com/bob/proj.git" {
		t.Fatalf("unexpected urls %s %s", ctx.CloneHTTPUrl, ctx.UserRepo)
	}
	for _, e := range []string{
		"FORGEJO_EVENT_TYPE=pull_request",
		"FORGEJO_EVENT_PR_NUMBER=7",
		"FORGEJO_EVENT_COMMIT=" + testSha,
		"FORGEJO_EVENT_SOURCE_BRANCH=feature",
		"FORGEJO_EVENT_TARGET_BRANCH=master",
		"FORGEJO_EVENT_PR_ACTION=synchronized",
	} {
		if !hasEnv(ctx.Envs, e) {
			t.Fatalf("env %s not found in %v", e, ctx.Envs)
		}
	}

	// Forgejo also sends the Gitea headers.
	req = newRequest(forgejoPRPayload, map[string]string{
		"X-Forgejo-Event":     "pull_request",
		"X-Gitea-Event":       "pull_request",
		"X-Forgejo-Signature": sign(forgejoPRPayload),
		"X-Gitea-Signature":   sign(forgejoPRPayload),
	})
	if _, err = f.Parse(req, &ParseOptions{Secret: testSecret, PullRequests: true}); err != nil {
		t.Fatal(err)
	}
}

func TestForgejoPullRequestInvalid(t *testing.T) {
	f, _ := NewForgejoForge(&GiteaConfig{})

	req := newRequest(forgejoPRPayload, map[string]string{
		"X-Forgejo-Event":     "pull_request",
		"X-Forgejo-Signature": sign("{}"),
	})
	_, err := f.Parse(req, &ParseOptions{Secret: testSecret, PullRequests: true})
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}

	// Pull requests disabled
	req = newRequest(forgejoPRPayload, map[string]string{
		"X-Forgejo-Event":     "pull_request",
		"X-Forgejo-Signature": sign(forgejoPRPayload),
	})
	_, err = f.Parse(req, &ParseOptions{Secret: testSecret, PullRequests: false})
	if !errors.Is(err, ErrEventIgnored) {
		t.Fatalf("expected event ignored, got %v", err)
	}

	// Closed pull request
	body := strings.Replace(forgejoPRPayload, `"action": "synchronized"`, `"action": "closed"`, 1)
	req = newRequest(body, map[string]string{
		"X-Forgejo-Event":     "pull_request",
		"X-Forgejo-Signature": sign(body),
	})
	_, err = f.Parse(req, &ParseOptions{Secret: testSecret, PullRequests: true})
	if !errors.Is(err, ErrEventIgnored) {
		t.Fatalf("expected event ignored, got %v", err)
	}
}

func TestGitHubPush(t *testing.T) {
	f, err := NewGitHubForge(&GitHubConfig{})
	if err != nil {
		t.Fatal(err)
	}

	req := newRequest(githubPushPayload, map[string]string{
		"X-GitHub-Event":      "push",
		"X-Hub-Signature-256": "sha256=" + sign(githubPushPayload),
	})
	ctx, err := f.Parse(req, &ParseOptions{Secret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Forge != GitHub || ctx.KindEvent != EventPush {
		t.Fatalf("unexpected forge/kind %s/%s", ctx.Forge, ctx.KindEvent)
	}
	if ctx.Owner != "MottainaiCI" || ctx.Repo != "mottainai-server" || ctx.Commit != testSha {
		t.Fatalf("unexpected context %+v", ctx)
	}
	if ctx.FilterRef != "refs/heads/master" || ctx.User != "42" {
		t.Fatalf("unexpected filter/user %s %s", ctx.FilterRef, ctx.User)
	}
	if ctx.Uid != testSha+"mottainai-server" {
		t.Fatalf("unexpected uid %s", ctx.Uid)
	}
	for _, e := range []string{
		"GITHUB_EVENT_TYPE=push",
		"GITHUB_EVENT_REPO_NAME=mottainai-server",
		"GITHUB_EVENT_REF=" + testSha,
	} {
		if !hasEnv(ctx.Envs, e) {
			t.Fatalf("env %s not found in %v", e, ctx.Envs)
		}
	}

	req = newRequest(githubPushPayload, map[string]string{
		"X-GitHub-Event":      "push",
		"X-Hub-Signature-256": "sha256=" + sign("invalid"),
	})
	if _, err = f.Parse(req, &ParseOptions{Secret: testSecret}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}

	// Unsupported event
	req = newRequest(`{}`, map[string]string{
		"X-GitHub-Event":      "watch",
		"X-Hub-Signature-256": "sha256=" + sign(`{}`),
	})
	if _, err = f.Parse(req, &ParseOptions{Secret: testSecret}); !errors.Is(err, ErrEventIgnored) {
		t.Fatalf("expected event ignored, got %v", err)
	}
}

func TestGitLabPushToken(t *testing.T) {
	f, err := NewGitLabForge(&GitLabConfig{})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"object_kind":"push","before":"1","after":"` + testSha + `",
	  "ref":"refs/heads/master","checkout_sha":"` + testSha + `","user_id":4,
	  "user_name":"alice","project_id":42,
	  "project":{"id":42,"name":"proj","git_http_url":"https://gitlab.com/org/proj.git"},
	  "repository":{"name":"proj"},"total_commits_count":1}`

	req := newRequest(body, map[string]string{
		"X-Gitlab-Event": "Push Hook",
		"X-Gitlab-Token": testSecret,
	})
	ctx, err := f.Parse(req, &ParseOptions{Secret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	if ctx.ProjectID != "42" || ctx.Commit != testSha || ctx.KindEvent != EventPush {
		t.Fatalf("unexpected context %+v", ctx)
	}
	if !hasEnv(ctx.Envs, "GITLAB_EVENT_CHECKOUT_SHA="+testSha) {
		t.Fatalf("env not found in %v", ctx.Envs)
	}

	req = newRequest(body, map[string]string{
		"X-Gitlab-Event": "Push Hook",
		"X-Gitlab-Token": "wrong",
	})
	if _, err = f.Parse(req, &ParseOptions{Secret: testSecret}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}
}

type capturedRequest struct {
	Method string
	Path   string
	Auth   string
	Header http.Header
	Body   []byte
}

func newCaptureServer(t *testing.T, status int) (*httptest.Server, *[]capturedRequest) {
	var mutex sync.Mutex
	reqs := []capturedRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mutex.Lock()
		reqs = append(reqs, capturedRequest{
			Method: r.Method,
			Path:   r.URL.EscapedPath(),
			Auth:   r.Header.Get("Authorization"),
			Header: r.Header.Clone(),
			Body:   body,
		})
		mutex.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs
}

func TestGiteaForgejoSetStatus(t *testing.T) {
	for _, ft := range []string{Gitea, Forgejo} {
		t.Run(ft, func(t *testing.T) {
			srv, reqs := newCaptureServer(t, http.StatusCreated)

			f, err := newGiteaForge(ft, &GiteaConfig{
				URL:           srv.URL + "/",
				Token:         "tok3n",
				StatusContext: "mottainai",
			})
			if err != nil {
				t.Fatal(err)
			}
			if !f.IsStatusEnabled() {
				t.Fatal("status reporting not enabled")
			}

			ctx := &GitContext{Forge: ft, Owner: "org", Repo: "proj", Commit: testSha, KindEvent: EventPush}
			err = f.SetStatus(ctx, NewStatus(StateFailure, "Build failed.", "https://ci/tasks/display/1"))
			if err != nil {
				t.Fatal(err)
			}
			// running is mapped to pending
			if err = f.SetStatus(ctx, NewStatus(StateRunning, "Build running.", "")); err != nil {
				t.Fatal(err)
			}

			if len(*reqs) != 2 {
				t.Fatalf("expected 2 requests, got %d", len(*reqs))
			}
			r := (*reqs)[0]
			if r.Method != http.MethodPost || r.Path != "/api/v1/repos/org/proj/statuses/"+testSha {
				t.Fatalf("unexpected request %s %s", r.Method, r.Path)
			}
			if r.Auth != "token tok3n" {
				t.Fatalf("unexpected auth header %q", r.Auth)
			}
			if r.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("unexpected content type %q", r.Header.Get("Content-Type"))
			}

			var body map[string]string
			if err := json.Unmarshal(r.Body, &body); err != nil {
				t.Fatalf("invalid body %s: %s", string(r.Body), err)
			}
			if body["state"] != "failure" || body["target_url"] != "https://ci/tasks/display/1" ||
				body["description"] != "Build failed." || body["context"] != "mottainai" {
				t.Fatalf("unexpected body %v", body)
			}

			body = map[string]string{}
			json.Unmarshal((*reqs)[1].Body, &body)
			if body["state"] != "pending" {
				t.Fatalf("unexpected state %v", body)
			}
			if _, ok := body["target_url"]; ok {
				t.Fatalf("unexpected target_url %v", body)
			}
		})
	}
}

func TestGiteaSetStatusErrors(t *testing.T) {
	srv, reqs := newCaptureServer(t, http.StatusUnauthorized)
	f, err := NewGiteaForge(&GiteaConfig{URL: srv.URL, Token: "bad"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &GitContext{Forge: Gitea, Owner: "org", Repo: "proj", Commit: testSha, KindEvent: EventPush}
	if err = f.SetStatus(ctx, NewStatus(StatePending, "pending", "")); err == nil {
		t.Fatal("expected error")
	}
	if len(*reqs) == 0 {
		t.Fatal("no request received")
	}

	// Without token the status reporting is disabled.
	f, _ = NewGiteaForge(&GiteaConfig{URL: srv.URL})
	if f.IsStatusEnabled() {
		t.Fatal("status reporting must be disabled")
	}
	if err = f.SetStatus(ctx, NewStatus(StatePending, "pending", "")); err != nil {
		t.Fatal(err)
	}

	// Invalid url
	if _, err = NewGiteaForge(&GiteaConfig{URL: "gitea.example.com", Token: "t"}); err == nil {
		t.Fatal("expected error on url without schema")
	}
}

func TestGitLabSetStatus(t *testing.T) {
	srv, reqs := newCaptureServer(t, http.StatusCreated)
	f, err := NewGitLabForge(&GitLabConfig{URL: srv.URL, Token: "glpat", StatusContext: "mottainai"})
	if err != nil {
		t.Fatal(err)
	}

	ctx := &GitContext{Forge: GitLab, ProjectID: "42", Commit: testSha, KindEvent: EventMergeRequest}
	if err = f.SetStatus(ctx, NewStatus(StateRunning, "running", "https://ci/pipeline/1")); err != nil {
		t.Fatal(err)
	}
	r := (*reqs)[0]
	if r.Method != http.MethodPost || r.Path != "/api/v4/projects/42/statuses/"+testSha {
		t.Fatalf("unexpected request %s %s", r.Method, r.Path)
	}
	if r.Header.Get("Private-Token") != "glpat" {
		t.Fatalf("unexpected token header %v", r.Header)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatalf("invalid body %s", string(r.Body))
	}
	if body["state"] != "running" || body["name"] != "mottainai" ||
		body["target_url"] != "https://ci/pipeline/1" {
		t.Fatalf("unexpected body %v", body)
	}
}

func TestGitHubSetStatus(t *testing.T) {
	srv, reqs := newCaptureServer(t, http.StatusCreated)
	f, err := NewGitHubForge(&GitHubConfig{APIURL: srv.URL, Token: "ghp", StatusContext: "mottainai"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &GitContext{Forge: GitHub, Owner: "org", Repo: "proj", Commit: testSha, KindEvent: EventPush}
	if err = f.SetStatus(ctx, NewStatus(StateFailure, strings.Repeat("x", 200), "")); err != nil {
		t.Fatal(err)
	}
	r := (*reqs)[0]
	if r.Path != "/api/v3/repos/org/proj/statuses/"+testSha || r.Auth != "Bearer ghp" {
		t.Fatalf("unexpected request %s %s", r.Path, r.Auth)
	}
	var body map[string]string
	json.Unmarshal(r.Body, &body)
	if body["state"] != "failure" || body["context"] != "mottainai" ||
		len(body["description"]) != maxDescriptionLen {
		t.Fatalf("unexpected body %v", body)
	}
}

func TestRegistryFromConfig(t *testing.T) {
	t.Setenv("MOTTAINAI_WEB__GITEA_URL", "https://gitea.example.com")
	t.Setenv("MOTTAINAI_WEB__GITEA_TOKEN", "tok")
	t.Setenv("MOTTAINAI_WEB__FORGEJO_URL", "https://codeberg.org")

	config := setting.NewConfig(nil)
	config.Viper.SetEnvPrefix(setting.MOTTAINAI_ENV_PREFIX)
	config.Viper.AutomaticEnv()
	config.Viper.SetEnvKeyReplacer(strings.NewReplacer(".", "__"))
	if err := config.Unmarshal(); err != nil {
		t.Fatal(err)
	}

	web := config.GetWeb()
	if web.WebHookGitLabURL != DefaultGitLabURL || web.WebHookStatusContext != "mottainai" ||
		web.WebHookGiteaURL != "https://gitea.example.com" || web.WebHookGiteaToken != "tok" {
		t.Fatalf("unexpected web config %+v", web)
	}

	reg, err := NewRegistryFromConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(reg.GetTypes(), ",") != "forgejo,gitea,github,gitlab" {
		t.Fatalf("unexpected types %v", reg.GetTypes())
	}
	g, _ := reg.Get(Gitea)
	if !g.IsStatusEnabled() {
		t.Fatal("gitea status not enabled")
	}
	fj, _ := reg.Get(Forgejo)
	if fj.IsStatusEnabled() {
		t.Fatal("forgejo status enabled without token")
	}
	if _, err := reg.Get("bitbucket"); !errors.Is(err, ErrUnknownForge) {
		t.Fatalf("expected unknown forge, got %v", err)
	}
	if !IsValidType(Forgejo) || IsValidType("bitbucket") {
		t.Fatal("invalid IsValidType")
	}
}
