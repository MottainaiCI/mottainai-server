/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/http"
	"os"
	"path"
	"strings"
	"testing"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestNamespaceFiles checks the file server of the namespaces: ETag and
// conditional requests, Cache-Control from the options of the
// namespace, public namespaces, global aliases.
func TestNamespaceFiles(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	if err := helpers.StartServer(dir); err != nil {
		t.Fatal(err)
	}
	c, err := helpers.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	rc := client.RefContext{Org: "org-test", Project: "project-test"}

	ttl := 600
	n, err := client.NamespaceCreate(c, client.NamespaceSpec{
		Organization: rc.Org, Project: rc.Project, Scope: "project", Name: "repo",
		Cache: &namespace.CacheOptions{TTL: &ttl, Rules: []namespace.CacheRule{{Pattern: `\.json$`, TTL: 0}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n.Path != "org-test/project-test/ns/repo" {
		t.Fatalf("unexpected path %s", n.Path)
	}

	for name, content := range map[string]string{"pkg.tar": "tar content", "index.json": "{}"} {
		f := path.Join(dir, name)
		if err := os.WriteFile(f, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		if err := c.UploadNamespaceFile(n.ID, f, "/"); err != nil {
			t.Fatal(err)
		}
	}

	base := helpers.Config.GetWeb().AppURL
	get := func(p, tok, etag string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+p, nil)
		if tok != "" {
			req.Header.Set("Authorization", "token "+tok)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	tok := helpers.Tokens[0].Key
	file := "/namespace/" + n.Path + "/pkg.tar"

	// Private: anonymous users don't see it.
	if resp := get(file, "", ""); resp.StatusCode != 404 {
		t.Fatalf("private namespace served to anonymous: %d", resp.StatusCode)
	}
	resp := get(file, tok, "")
	etag := resp.Header.Get("ETag")
	if resp.StatusCode != 200 || etag == "" || resp.Header.Get("Cache-Control") != "private, max-age=600" {
		t.Fatalf("unexpected response %d %v", resp.StatusCode, resp.Header)
	}
	if resp := get(file, tok, etag); resp.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 with the ETag, got %d", resp.StatusCode)
	}
	if resp := get("/namespace/"+n.Path+"/index.json", tok, ""); resp.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("unexpected cache control of the rule %s", resp.Header.Get("Cache-Control"))
	}

	// Public: anonymous access and shared caches.
	public := namespace.VisibilityPublic
	if _, err := client.NamespaceUpdateOptions(c, n.ID, rc, client.NamespaceUpdate{Visibility: &public}); err != nil {
		t.Fatal(err)
	}
	resp = get(file, "", "")
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "public, max-age=600" ||
		resp.Header.Get("ETag") != etag {
		t.Fatalf("unexpected public response %d %v", resp.StatusCode, resp.Header)
	}

	// The relative components never escape the namespace.
	if _, err := client.NamespaceCreate(c, client.NamespaceSpec{
		Organization: rc.Org, Project: rc.Project, Name: "private"}); err != nil {
		t.Fatal(err)
	}
	f := path.Join(dir, "secret.txt")
	if err := os.WriteFile(f, []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadNamespaceFile("org-test/project-test/~test/private", f, "/"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/namespace/" + n.Path + "/../../users/test/private/secret.txt",
		"/namespace/" + n.Path + "/%2e%2e/%2e%2e/users/test/private/secret.txt",
		"/namespace/" + n.Path + "/..%2f..%2fusers%2ftest%2fprivate%2fsecret.txt",
	} {
		req, _ := http.NewRequest(http.MethodGet, base+"/x", nil)
		req.URL.Opaque = "//" + req.URL.Host + strings.TrimPrefix(helpers.Config.GetWeb().BuildURI(p), "")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == 200 {
			t.Fatalf("path traversal %s served", p)
		}
	}

	// Symlinks: stored as links, never followed.
	if err := c.UploadNamespaceSymlink(n.ID, "/", "latest.tar", "pkg.tar"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../../users/test/private/secret.txt", "/etc/passwd"} {
		if err := c.UploadNamespaceSymlink(n.ID, "/", "evil", bad); err == nil {
			t.Fatalf("symlink to %s accepted", bad)
		}
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, _ := http.NewRequest(http.MethodGet, base+"/namespace/"+n.Path+"/latest.tar", nil)
	req.Header.Set("Authorization", "token "+tok)
	lresp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	lresp.Body.Close()
	if lresp.StatusCode != http.StatusFound || !strings.HasSuffix(lresp.Header.Get("Location"), "/namespace/"+n.Path+"/pkg.tar") {
		t.Fatalf("unexpected symlink response %d %s", lresp.StatusCode, lresp.Header.Get("Location"))
	}
	entries, err := client.NamespaceEntries(c, n.ID, rc)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.Path == "/latest.tar" && e.Symlink == "pkg.tar" {
			found = true
		}
	}
	if !found {
		t.Fatalf("symlink not listed %+v", entries)
	}
	// The download recreates the link.
	ddir := t.TempDir()
	c.SetRefContext(rc)
	if err := c.DownloadArtefactsFromNamespace(n.ID, ddir, nil); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(path.Join(ddir, "latest.tar")); err != nil || target != "pkg.tar" {
		t.Fatalf("symlink not recreated: %s %v", target, err)
	}

	// Global alias.
	if _, err := client.AliasSet(c, "stable-repo", "repo", rc); err != nil {
		t.Fatal(err)
	}
	if resp := get("/direct/stable-repo/pkg.tar", "", ""); resp.StatusCode != 200 || resp.Header.Get("ETag") != etag {
		t.Fatalf("alias not served: %d", resp.StatusCode)
	}
	other, err := client.NamespaceCreate(c, client.NamespaceSpec{
		Organization: rc.Org, Project: rc.Project, Name: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.AliasSet(c, "stable-repo", other.ID, rc); err == nil ||
		!strings.Contains(err.Error(), "already used") {
		t.Fatalf("expected conflict for an alias already used, got %v", err)
	}
	if resp := get("/direct/missing/pkg.tar", "", ""); resp.StatusCode != 404 {
		t.Fatalf("unknown alias: %d", resp.StatusCode)
	}

	// Statistics: the platform is reserved to the superadmin.
	_, bobTok := newUser(t, "bob")
	if code := call(t, "GET", "/api/v1/stats/platform", bobTok, nil); code != 403 {
		t.Fatalf("platform statistics visible to an user: %d", code)
	}
	if code := call(t, "GET", "/api/v1/orgs/org-test/stats", bobTok, nil); code != 404 && code != 403 {
		t.Fatalf("organization statistics visible to an external user: %d", code)
	}
	if code := call(t, "GET", "/api/v1/stats", bobTok, nil); code != 200 {
		t.Fatalf("user statistics: %d", code)
	}
	if code := call(t, "GET", "/api/v1/stats/platform", tok, nil); code != 200 {
		t.Fatalf("platform statistics for the superadmin: %d", code)
	}
}
