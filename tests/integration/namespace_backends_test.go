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
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestNamespaceBackends checks through the API the namespaces on an
// additional backend (dir), the sync between backends, the read-only
// namespaces and the migration.
func TestNamespaceBackends(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	localRoot := t.TempDir()
	helpers.BeforeStart = func(c *setting.Config) {
		c.GetStorage().NamespaceBackends = map[string]setting.NamespaceBackendConfig{
			"local": {Type: "dir", Path: localRoot},
		}
	}
	if err := helpers.StartServer(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := setting.NewConfig(nil)
		c.GetStorage().Type = blobstore.BackendDir
		blobstore.Setup(c)
	})
	c, err := helpers.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	rc := client.RefContext{Org: "org-test", Project: "project-test"}

	if l, err := client.NamespaceBackends(c); err != nil || len(l) != 2 || l[0].Name != "default" || l[1].Name != "local" {
		t.Fatalf("backends: %v %v", l, err)
	}
	if _, err := client.OrgSetNamespaceBackends(c, rc.Org, []string{"default", "local"}, ""); err != nil {
		t.Fatal(err)
	}
	scratch, err := client.NamespaceCreate(c, client.NamespaceSpec{Organization: rc.Org, Project: rc.Project,
		Scope: "project", Name: "scratch", Backend: "local"})
	if err != nil || scratch.Backend != "local" || !strings.HasPrefix(scratch.LocalPath, localRoot) {
		t.Fatalf("namespace on local: %+v %v", scratch, err)
	}
	critical, err := client.NamespaceCreate(c, client.NamespaceSpec{Organization: rc.Org, Project: rc.Project,
		Scope: "project", Name: "critical"})
	if err != nil {
		t.Fatal(err)
	}
	f := path.Join(dir, "pkg.txt")
	os.WriteFile(f, []byte("data"), 0644)
	if err := c.UploadNamespaceFile(scratch.ID, f, "/"); err != nil {
		t.Fatal(err)
	}
	// Plain file on the local backend (rsync).
	if data, err := os.ReadFile(path.Join(scratch.LocalPath, "pkg.txt")); err != nil || string(data) != "data" {
		t.Fatalf("file on the local backend: %v", err)
	}
	// Served by the file server.
	tok := helpers.Tokens[0].Key
	req, _ := http.NewRequest(http.MethodGet, helpers.Config.GetWeb().AppURL+"/namespace/"+scratch.Path+"/pkg.txt", nil)
	req.Header.Set("Authorization", "token "+tok)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("file server: %v %v", resp, err)
	}

	// Sync between backends: local -> default.
	if code := callBody(t, "POST", "/api/v1/namespaces/"+critical.ID+"/sync", tok, "application/json",
		`{"source":"`+scratch.ID+`"}`); code != 200 {
		t.Fatalf("sync between backends: %d", code)
	}
	if _, err := os.Stat(path.Join(helpers.Config.GetStorage().NamespacePath, critical.Path, "pkg.txt")); err != nil {
		t.Fatalf("file not synced on the default backend: %v", err)
	}

	// Read-only.
	if code := callBody(t, "PUT", "/api/v1/namespaces/"+critical.ID, tok, "application/json", `{"read_only":true}`); code != 200 {
		t.Fatalf("read-only: %d", code)
	}
	if err := c.UploadNamespaceFile(critical.ID, f, "/"); err == nil {
		t.Fatal("upload on a read-only namespace")
	}

	// Migration local -> default.
	if _, err := client.NamespaceMigrate(c, scratch.ID, rc, "default", true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		n, err := client.NamespaceShow(c, scratch.ID, rc)
		if err != nil {
			t.Fatal(err)
		}
		if n.Migration == nil {
			if n.Backend != "" || !strings.HasPrefix(n.LocalPath, helpers.Config.GetStorage().NamespacePath) {
				t.Fatalf("migrated namespace: %+v", n)
			}
			break
		}
		if n.Migration.Status == "failed" || time.Now().After(deadline) {
			t.Fatalf("migration: %+v", n.Migration)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if data, err := os.ReadFile(path.Join(helpers.Config.GetStorage().NamespacePath, scratch.Path, "pkg.txt")); err != nil || string(data) != "data" {
		t.Fatalf("file not migrated: %v", err)
	}
}
