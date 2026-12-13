/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, b Backend, key, data string) {
	t.Helper()
	if err := b.Put(context.Background(), AreaNamespaces, key, strings.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, b Backend, key string) string {
	t.Helper()
	r, _, err := b.Get(context.Background(), AreaNamespaces, key)
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	defer r.Close()
	data, _ := io.ReadAll(r)
	return string(data)
}

func newRouterTest(t *testing.T) (*RouterBackend, *DirBackend, *DirBackend, map[string]string, *int) {
	def := NewDirBackend(map[Area]string{AreaNamespaces: t.TempDir(), AreaArtefacts: t.TempDir()})
	local := NewDirBackend(map[Area]string{AreaNamespaces: t.TempDir()})
	routes := map[string]string{"acme/ci/ns/local": "local", "acme/ci/users/bob/scratch": "local"}
	calls := 0
	r := NewRouterBackend(def, map[string]Backend{"local": local}, func(p string) (Route, error) {
		calls++
		return Route{Backend: routes[p]}, nil
	})
	return r, def, local, routes, &calls
}

func TestNamespaceKeyRoot(t *testing.T) {
	for k, want := range map[string]string{
		"acme/ci/ns/repo/a/b.txt":       "acme/ci/ns/repo",
		"/acme/ci/ns/repo":              "acme/ci/ns/repo",
		"acme/ci/users/bob/scratch/x":   "acme/ci/users/bob/scratch",
		"acme/ci/users/bob":             "",
		"acme/ci":                       "",
		"acme/ci/something/else/x/y/z/": "",
	} {
		if got := NamespaceKeyRoot(k); got != want {
			t.Errorf("%s: got %q, want %q", k, got, want)
		}
	}
}

func TestRouterBackend(t *testing.T) {
	ctx := context.Background()
	r, def, local, routes, calls := newRouterTest(t)

	put(t, r, "acme/ci/ns/local/a.txt", "local")
	put(t, r, "acme/ci/ns/critical/a.txt", "critical")
	put(t, r, "acme/ci/users/bob/scratch/s.txt", "scratch")
	if _, err := local.Stat(ctx, AreaNamespaces, "acme/ci/ns/local/a.txt"); err != nil {
		t.Fatal("not routed to the local backend")
	}
	if _, err := def.Stat(ctx, AreaNamespaces, "acme/ci/ns/critical/a.txt"); err != nil {
		t.Fatal("not routed to the default backend")
	}
	if _, err := local.Stat(ctx, AreaNamespaces, "acme/ci/users/bob/scratch/s.txt"); err != nil {
		t.Fatal("user namespace not routed")
	}
	// The files of a dir backend are plain files (e.g. exposed with
	// rsync) at the path of the namespace.
	p := LocalPath(local, AreaNamespaces, "acme/ci/ns/local/a.txt")
	if data, err := os.ReadFile(p); err != nil || string(data) != "local" {
		t.Fatalf("local file %s: %v", p, err)
	}
	// The other areas use always the default backend.
	if err := r.Put(ctx, AreaArtefacts, "acme/ci/ns/local/x", strings.NewReader("x"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := def.Stat(ctx, AreaArtefacts, "acme/ci/ns/local/x"); err != nil {
		t.Fatal("artefacts not on the default backend")
	}
	// Cache of the routes.
	n := *calls
	read(t, r, "acme/ci/ns/local/a.txt")
	if *calls != n {
		t.Fatal("route not cached")
	}
	routes["acme/ci/ns/local"] = ""
	r.TTL = time.Millisecond
	r.Invalidate("acme/ci/ns/local")
	if _, _, err := r.Get(ctx, AreaNamespaces, "acme/ci/ns/local/a.txt"); err == nil {
		t.Fatal("invalidated route still on the local backend")
	}
	routes["acme/ci/ns/local"] = "local"
	time.Sleep(2 * time.Millisecond)
	if read(t, r, "acme/ci/ns/local/a.txt") != "local" {
		t.Fatal("route not refreshed after the TTL")
	}
	// Unknown backend of a namespace.
	routes["acme/ci/ns/broken"] = "missing"
	if err := r.Put(ctx, AreaNamespaces, "acme/ci/ns/broken/x", strings.NewReader("x"), 1); err == nil {
		t.Fatal("unknown backend accepted")
	}
	// ListDirs merges the backends.
	dirs, err := r.ListDirs(ctx, AreaNamespaces)
	if err != nil || len(dirs) != 1 || dirs[0] != "acme" {
		t.Fatalf("list dirs: %v %v", dirs, err)
	}
	if !r.Has("local") || !r.Has("default") || r.Has("x") || r.Names()[0] != DefaultBackendName {
		t.Fatal("names")
	}
}

func TestRouterCopyBetweenBackends(t *testing.T) {
	ctx := context.Background()
	r, _, local, _, _ := newRouterTest(t)
	put(t, r, "acme/ci/ns/critical/dir/a.txt", "A")
	put(t, r, "acme/ci/ns/critical/b.txt", "B")
	if err := r.PutSymlink(ctx, AreaNamespaces, "acme/ci/ns/critical/link", "b.txt"); err != nil {
		t.Fatal(err)
	}
	// Tree: default -> local.
	if err := r.Copy(ctx, AreaNamespaces, "acme/ci/ns/critical", AreaNamespaces, "acme/ci/ns/local"); err != nil {
		t.Fatal(err)
	}
	if read(t, local, "acme/ci/ns/local/dir/a.txt") != "A" || read(t, local, "acme/ci/ns/local/b.txt") != "B" {
		t.Fatal("tree not copied")
	}
	if info, err := local.Stat(ctx, AreaNamespaces, "acme/ci/ns/local/link"); err != nil || info.Symlink != "b.txt" {
		t.Fatalf("symlink not copied: %+v %v", info, err)
	}
	// Sync local -> default (the source changes, delete of the extra
	// files on the destination).
	put(t, r, "acme/ci/ns/local/new.txt", "N")
	put(t, r, "acme/ci/ns/critical/old.txt", "O")
	rep, err := Sync(ctx, r, Location{Area: AreaNamespaces, Prefix: "acme/ci/ns/local"},
		Location{Area: AreaNamespaces, Prefix: "acme/ci/ns/critical"}, SyncOptions{Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	if read(t, r, "acme/ci/ns/critical/new.txt") != "N" {
		t.Fatalf("sync between backends: %+v", rep)
	}
	if _, err := r.Stat(ctx, AreaNamespaces, "acme/ci/ns/critical/old.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("extra file not removed: %v", err)
	}
	// Single object.
	if err := r.Copy(ctx, AreaNamespaces, "acme/ci/ns/critical/b.txt", AreaNamespaces, "acme/ci/ns/local/c.txt"); err != nil ||
		read(t, local, "acme/ci/ns/local/c.txt") != "B" {
		t.Fatalf("single object: %v", err)
	}
}
