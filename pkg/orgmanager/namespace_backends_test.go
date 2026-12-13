/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// setupBackends configures the default dir backend and the additional
// backend "local" of the namespaces.
func setupBackends(t *testing.T, m *Manager) blobstore.Backend {
	t.Helper()
	cfg := setting.NewConfig(nil)
	st := cfg.GetStorage()
	st.Type = blobstore.BackendDir
	st.ArtefactPath, st.NamespacePath, st.StoragePath = t.TempDir(), t.TempDir(), t.TempDir()
	st.NamespaceBackends = map[string]setting.NamespaceBackendConfig{
		"local": {Type: blobstore.BackendDir, Path: t.TempDir()},
	}
	store, err := blobstore.Setup(cfg)
	if err != nil {
		t.Fatal(err)
	}
	blobstore.SetRouteLookup(m.NamespaceRouteByPath)
	blobstore.Router().TTL = 10 * time.Millisecond
	t.Cleanup(func() {
		c := setting.NewConfig(nil)
		c.GetStorage().Type = blobstore.BackendDir
		blobstore.Setup(c)
	})
	return store
}

func readNs(t *testing.T, store blobstore.Backend, key string) string {
	t.Helper()
	r, _, err := store.Get(context.Background(), blobstore.AreaNamespaces, key)
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	defer r.Close()
	data, _ := io.ReadAll(r)
	return string(data)
}

func TestNamespaceBackends(t *testing.T) {
	m, u, _ := setupAcme(t)
	store := setupBackends(t, m)
	alice, bob := Actor{ID: u["alice"]}, Actor{ID: u["bob"]}
	ctx := context.Background()

	if _, err := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci", Scope: "project",
		Name: "bad", Backend: "missing"}, store); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown backend: %v", err)
	}
	// The backends of the organization: only the default until the
	// superadmin enables the others.
	if _, err := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci", Scope: "project",
		Name: "scratch", Backend: "local"}, store); !errors.Is(err, ErrForbidden) {
		t.Fatalf("backend not enabled for the organization: %v", err)
	}
	if l, err := m.OrganizationBackends(bob, "acme"); err != nil || len(l) != 1 || l[0].Name != "default" || !l[0].Default || l[0].Path != "" {
		t.Fatalf("backends of the organization: %+v %v", l, err)
	}
	if _, err := m.SetOrganizationBackends(alice, "acme", OrganizationBackendsSpec{Backends: []string{"local"}}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a manager sets the backends: %v", err)
	}
	root := Actor{ID: "root", SysAdmin: true}
	if _, err := m.SetOrganizationBackends(root, "acme", OrganizationBackendsSpec{Backends: []string{"default", "nope"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown backend: %v", err)
	}
	if _, err := m.SetOrganizationBackends(root, "acme", OrganizationBackendsSpec{Backends: []string{"local"}, Default: "default"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("default not enabled: %v", err)
	}
	l, err := m.SetOrganizationBackends(root, "acme", OrganizationBackendsSpec{Backends: []string{"default", "local"}, Default: "local"})
	if err != nil || len(l) != 2 || l[1].Name != "local" || !l[1].Default || l[1].Type != "dir" {
		t.Fatalf("set backends: %+v %v", l, err)
	}
	if l, _ := m.OrganizationBackends(bob, "acme"); len(l) != 2 || l[0].Path != "" {
		t.Fatalf("backends seen by a member: %+v", l)
	}
	if l, _ := m.NamespaceBackends(root); len(l) != 2 || l[1].Path == "" {
		t.Fatalf("backends of the platform: %+v", l)
	}
	if _, err := m.NamespaceBackends(alice); !errors.Is(err, ErrForbidden) {
		t.Fatal("the platform backends are for the superadmins")
	}
	// The default backend of the organization is used without backend.
	if v, err := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci", Scope: "project",
		Name: "implicit"}, store); err != nil || v.Backend != "local" {
		t.Fatalf("default backend of the organization: %+v %v", v, err)
	}
	// A namespace on the local backend and one on the default (S3 in
	// production).
	scratch, err := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci", Scope: "project",
		Name: "scratch", Backend: "local"}, store)
	if err != nil || scratch.Backend != "local" || scratch.LocalPath == "" {
		t.Fatalf("namespace on local: %+v %v", scratch, err)
	}
	critical, err := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci", Scope: "project",
		Name: "critical", Backend: "default"}, store)
	if err != nil || critical.Backend != "" {
		t.Fatal(err)
	}
	putFile(t, store, blobstore.AreaNamespaces, scratch.Path+"/a.txt", "A")
	// Plain file in the directory of the backend (rsync).
	if data, err := os.ReadFile(scratch.LocalPath + "/a.txt"); err != nil || string(data) != "A" {
		t.Fatalf("file not in %s: %v", scratch.LocalPath, err)
	}
	// The local path is shown only to the administrators.
	if v, _ := m.ShowNamespace(bob, scratch.ID, RefContext{}); v != nil && v.LocalPath != "" {
		t.Fatal("local path visible to a non administrator")
	}

	// Sync between namespaces of different backends.
	rc := RefContext{OrgID: scratch.OrgID, ProjectID: scratch.ProjectID, UserID: u["alice"]}
	r, err := m.SyncNamespace(ctx, alice, "critical", rc, NamespaceSyncSpec{Source: "scratch"}, store)
	if err != nil || len(r.Copied) != 1 || readNs(t, store, critical.Path+"/a.txt") != "A" {
		t.Fatalf("sync local -> default: %+v %v", r, err)
	}
	if b := blobstore.NamedBackend("local"); readNs(t, b, scratch.Path+"/a.txt") != "A" {
		t.Fatal("source changed")
	}

	// Read-only: the files can't be changed nor the namespace removed.
	ro := true
	if _, err := m.UpdateNamespace(alice, "critical", rc, NamespaceUpdate{ReadOnly: &ro}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Namespace(alice, "critical", rc, acl.PermWrite); !errors.Is(err, ErrConflict) {
		t.Fatalf("write on a read-only namespace: %v", err)
	}
	if _, err := m.SyncNamespace(ctx, alice, "critical", rc, NamespaceSyncSpec{Source: "scratch"}, store); !errors.Is(err, ErrConflict) {
		t.Fatalf("sync on a read-only namespace: %v", err)
	}
	if err := m.DeleteNamespace(alice, "critical", rc, store); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete of a read-only namespace: %v", err)
	}
	if _, err := m.ShowNamespace(alice, "critical", rc); err != nil {
		t.Fatalf("read of a read-only namespace: %v", err)
	}
	ro = false
	if _, err := m.UpdateNamespace(alice, "critical", rc, NamespaceUpdate{ReadOnly: &ro}); err != nil {
		t.Fatal(err)
	}

	// Migration local -> default: read-only during the copy.
	var pending func()
	runAsync = func(f func()) { pending = f }
	defer func() { runAsync = func(f func()) { go f() } }()
	if _, err := m.MigrateNamespace(bob, "scratch", rc, NamespaceMigrationSpec{Backend: "default"}); err == nil {
		t.Fatal("a member migrates the namespace")
	}
	v, err := m.MigrateNamespace(alice, "scratch", rc, NamespaceMigrationSpec{Backend: "default", DeleteSource: true})
	if err != nil || v.Migration == nil || v.Migration.Status != namespace.MigrationRunning {
		t.Fatalf("migration: %+v %v", v, err)
	}
	if _, err := m.Namespace(alice, "scratch", rc, acl.PermWrite); !errors.Is(err, ErrConflict) {
		t.Fatalf("write during the migration: %v", err)
	}
	if _, err := m.MigrateNamespace(alice, "scratch", rc, NamespaceMigrationSpec{Backend: "local"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second migration: %v", err)
	}
	if _, err := m.CancelNamespaceMigration(alice, "scratch", rc, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("cancel of a running migration without force: %v", err)
	}
	pending()
	n, _ := m.getNamespace(scratch.ID)
	if n.Backend != "" || n.Migration != nil || !n.IsWritable() {
		t.Fatalf("migrated namespace: %+v", n)
	}
	if readNs(t, store, n.Path+"/a.txt") != "A" || readNs(t, blobstore.NamedBackend(""), n.Path+"/a.txt") != "A" {
		t.Fatal("files not on the default backend")
	}
	if _, err := blobstore.NamedBackend("local").Stat(ctx, blobstore.AreaNamespaces, n.Path+"/a.txt"); !errors.Is(err, blobstore.ErrNotFound) {
		t.Fatalf("source not removed: %v", err)
	}
	if v, _ := m.ShowNamespace(alice, "scratch", rc); v == nil || !strings.HasSuffix(v.LocalPath, n.Path) {
		t.Fatalf("local path of the default dir backend: %+v", v)
	}

	// Failed migration: read-only with the error, cancelled.
	n.Migration = &namespace.Migration{From: "", To: "local", Status: namespace.MigrationFailed, Error: "boom"}
	m.saveNamespace(n)
	if _, err := m.Namespace(alice, "scratch", rc, acl.PermWrite); !errors.Is(err, ErrConflict) {
		t.Fatal("failed migration must keep the namespace read-only")
	}
	if v, err := m.CancelNamespaceMigration(alice, "scratch", rc, false); err != nil || v.Migration != nil || v.Backend != "" {
		t.Fatalf("cancel: %+v %v", v, err)
	}
	if _, err := m.Namespace(alice, "scratch", rc, acl.PermWrite); err != nil {
		t.Fatalf("writable after the cancel: %v", err)
	}
}
