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
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type symlinkFixture struct {
	backend *DirBackend
	root    string
}

// newSymlinkFixture prepares the namespaces area with:
//
//	b/secret.txt          (namespace B)
//	b/sub/inner.txt
//	a/own.txt             (namespace A)
//	a/link.txt  -> ../b/secret.txt
//	a/linkdir   -> ../b/sub
//	a/abs.txt   -> <root>/b/secret.txt
func newSymlinkFixture(t *testing.T) *symlinkFixture {
	t.Helper()
	root := t.TempDir()
	b := NewDirBackend(map[Area]string{
		AreaNamespaces: root,
		AreaStorages:   t.TempDir(),
	})
	ctx := context.Background()
	for k, v := range map[string]string{
		"b/secret.txt":    "secret",
		"b/sub/inner.txt": "inner",
		"a/own.txt":       "own",
	} {
		if err := b.Put(ctx, AreaNamespaces, k, strings.NewReader(v), int64(len(v))); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"a/link.txt": "../b/secret.txt",
		"a/linkdir":  "../b/sub",
		"a/abs.txt":  filepath.Join(root, "b", "secret.txt"),
	}
	for l, target := range links {
		if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(l))); err != nil {
			t.Fatal(err)
		}
	}
	return &symlinkFixture{backend: b, root: root}
}

func (f *symlinkFixture) read(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDirBackendSymlinkGetStat(t *testing.T) {
	f := newSymlinkFixture(t)
	ctx := context.Background()
	// The links are objects with the target: the content is never read.
	for k, target := range map[string]string{"a/link.txt": "../b/secret.txt", "a/linkdir": "../b/sub"} {
		info, err := f.backend.Stat(ctx, AreaNamespaces, k)
		if err != nil || info.Symlink != target || info.SHA256 != SymlinkChecksum(target) {
			t.Errorf("Stat(%s): %+v %v", k, info, err)
		}
		if r, _, err := f.backend.Get(ctx, AreaNamespaces, k); !errors.Is(err, ErrSymlink) {
			if r != nil {
				r.Close()
			}
			t.Errorf("Get(%s): expected ErrSymlink, got %v", k, err)
		}
		if sum, err := f.backend.Checksum(ctx, AreaNamespaces, k); err != nil || sum != SymlinkChecksum(target) {
			t.Errorf("Checksum(%s): %s %v", k, sum, err)
		}
	}
	// Through a symlinked directory nothing is reachable.
	if _, err := f.backend.Stat(ctx, AreaNamespaces, "a/linkdir/inner.txt"); err == nil {
		t.Error("file reached through a symlinked directory")
	}
	if _, err := f.backend.Stat(ctx, AreaNamespaces, "a/own.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestDirBackendSymlinkList(t *testing.T) {
	f := newSymlinkFixture(t)
	ctx := context.Background()

	files, err := f.backend.List(ctx, AreaNamespaces, "a")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, []string{"/abs.txt", "/link.txt", "/linkdir", "/own.txt"}) {
		t.Fatalf("unexpected list %v", files)
	}
	files, err = f.backend.List(ctx, AreaNamespaces, "a/linkdir")
	if err != nil || len(files) != 0 {
		t.Fatalf("unexpected list of symlinked dir %v %v", files, err)
	}

	if err := os.Symlink("b", filepath.Join(f.root, "c")); err != nil {
		t.Fatal(err)
	}
	dirs, err := f.backend.ListDirs(ctx, AreaNamespaces)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dirs, []string{"a", "b"}) {
		t.Fatalf("unexpected dirs %v", dirs)
	}
}

func TestDirBackendSymlinkCopy(t *testing.T) {
	f := newSymlinkFixture(t)
	ctx := context.Background()

	if err := f.backend.Copy(ctx, AreaNamespaces, "a", AreaNamespaces, "a2"); err != nil {
		t.Fatal(err)
	}
	// The links are copied as links (same target), never their content.
	for k, target := range map[string]string{"a2/link.txt": "../b/secret.txt", "a2/linkdir": "../b/sub"} {
		p := filepath.Join(f.root, filepath.FromSlash(k))
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s isn't a symlink: %v", k, err)
		}
		if got, _ := os.Readlink(p); got != target {
			t.Fatalf("%s: unexpected target %s", k, got)
		}
	}
	// Copy of a single symlink: the link only.
	if err := f.backend.Copy(ctx, AreaNamespaces, "a/link.txt", AreaStorages, "s/x.txt"); err != nil {
		t.Fatal(err)
	}
	info, err := f.backend.Stat(ctx, AreaStorages, "s/x.txt")
	if err != nil || info.Symlink != "../b/secret.txt" {
		t.Fatalf("unexpected copy of the link %+v %v", info, err)
	}
}

func TestValidateSymlink(t *testing.T) {
	ok := map[string]string{
		"ns/a/link":     "../file",
		"ns/link":       "a/file",
		"ns/a/b/link":   "../../c",
		"ns/a/selflink": ".",
	}
	for k, target := range ok {
		if err := ValidateSymlink("ns", k, target); err != nil {
			t.Errorf("%s -> %s: %v", k, target, err)
		}
	}
	bad := map[string]string{
		"ns/link":   "../other/file",
		"ns/a/link": "../../x",
		"ns/abs":    "/etc/passwd",
		"other/x":   "a",
		"ns/empty":  "",
	}
	for k, target := range bad {
		if err := ValidateSymlink("ns", k, target); err == nil {
			t.Errorf("%s -> %s accepted", k, target)
		}
	}
	if k, err := ResolveSymlink("ns", "ns/a/link", "../file"); err != nil || k != "ns/file" {
		t.Errorf("unexpected resolution %s %v", k, err)
	}
}

func TestDirBackendSymlinkPut(t *testing.T) {
	f := newSymlinkFixture(t)
	ctx := context.Background()

	// Parent is a symlink to B: refuse and leave B unchanged.
	err := f.backend.Put(ctx, AreaNamespaces, "a/linkdir/inner.txt", strings.NewReader("evil"), -1)
	if !errors.Is(err, ErrSymlink) {
		t.Fatalf("expected ErrSymlink, got %v", err)
	}
	err = f.backend.Put(ctx, AreaNamespaces, "a/linkdir/new/file.txt", strings.NewReader("evil"), -1)
	if !errors.Is(err, ErrSymlink) {
		t.Fatalf("expected ErrSymlink, got %v", err)
	}
	if got := f.read(t, "b/sub/inner.txt"); got != "inner" {
		t.Fatalf("B modified: %s", got)
	}
	if _, err := os.Stat(filepath.Join(f.root, "b", "sub", "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory created inside B: %v", err)
	}
	if err := f.backend.EnsureDir(ctx, AreaNamespaces, "a/linkdir/x"); !errors.Is(err, ErrSymlink) {
		t.Fatalf("expected ErrSymlink on EnsureDir, got %v", err)
	}

	// Final component is a symlink: the link is replaced.
	for _, k := range []string{"a/link.txt", "a/abs.txt"} {
		if err := f.backend.Put(ctx, AreaNamespaces, k, strings.NewReader("mine"), 4); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(k)))
		if err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("%s is not a regular file: %v", k, err)
		}
		if got := f.read(t, k); got != "mine" {
			t.Fatalf("unexpected content %s", got)
		}
	}
	if got := f.read(t, "b/secret.txt"); got != "secret" {
		t.Fatalf("B modified: %s", got)
	}
}

func TestDirBackendSymlinkDelete(t *testing.T) {
	f := newSymlinkFixture(t)
	ctx := context.Background()

	if err := f.backend.Delete(ctx, AreaNamespaces, "a/linkdir/inner.txt"); !errors.Is(err, ErrSymlink) {
		t.Fatalf("expected ErrSymlink, got %v", err)
	}
	for _, k := range []string{"a/link.txt", "a/linkdir"} {
		if err := f.backend.Delete(ctx, AreaNamespaces, k); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(k))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("link %s not removed", k)
		}
	}
	// The whole namespace with links inside.
	if err := f.backend.Delete(ctx, AreaNamespaces, "a"); err != nil {
		t.Fatal(err)
	}
	if got := f.read(t, "b/secret.txt"); got != "secret" {
		t.Fatalf("B modified: %s", got)
	}
	if got := f.read(t, "b/sub/inner.txt"); got != "inner" {
		t.Fatalf("B modified: %s", got)
	}
}

// Regression test: uploading a file with the same name must replace it.
func TestDirBackendPutReplace(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	b := NewDirBackend(map[Area]string{AreaNamespaces: root})

	for _, content := range []string{"first version", "second", ""} {
		if err := b.Put(ctx, AreaNamespaces, "ns/dir/file.txt",
			strings.NewReader(content), int64(len(content))); err != nil {
			t.Fatal(err)
		}
		r, info, err := b.Get(ctx, AreaNamespaces, "ns/dir/file.txt")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		r.Close()
		if string(data) != content || info.Size != int64(len(content)) {
			t.Fatalf("file not replaced: got %q expected %q", data, content)
		}
	}

	// No temporary files left.
	files, err := b.List(ctx, AreaNamespaces, "ns")
	if err != nil || !reflect.DeepEqual(files, []string{"/dir/file.txt"}) {
		t.Fatalf("unexpected files %v %v", files, err)
	}

	// A directory with the same name is an explicit error.
	err = b.Put(ctx, AreaNamespaces, "ns/dir", strings.NewReader("x"), 1)
	if !errors.Is(err, ErrIsDir) {
		t.Fatalf("expected ErrIsDir, got %v", err)
	}
	// A file used as directory is an explicit error.
	err = b.Put(ctx, AreaNamespaces, "ns/dir/file.txt/other", strings.NewReader("x"), 1)
	if !errors.Is(err, ErrNotDir) {
		t.Fatalf("expected ErrNotDir, got %v", err)
	}

	// Truncated uploads don't replace the file.
	err = b.Put(ctx, AreaNamespaces, "ns/dir/file.txt", strings.NewReader("abc"), 10)
	if err == nil {
		t.Fatal("expected error on incomplete upload")
	}
	if _, err := b.Stat(ctx, AreaNamespaces, "ns/dir/file.txt"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "ns", "dir"))
	if len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}

// The upload must replace the file (new inode, the old one unlinked) and
// never rewrite it in place: with an in-place write without truncate a
// shorter content left the tail of the old data.
func TestDirBackendPutUnlinks(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	b := NewDirBackend(map[Area]string{AreaStorages: root})

	if err := b.Put(ctx, AreaStorages, "st/conf.yml", strings.NewReader("a very long old content"), -1); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "st", "conf.yml")
	old := filepath.Join(root, "old-link")
	if err := os.Link(p, old); err != nil {
		t.Skip("hard links not supported: " + err.Error())
	}
	before, _ := os.Stat(p)

	if err := b.Put(ctx, AreaStorages, "st/conf.yml", strings.NewReader("new"), 3); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(p)
	if os.SameFile(before, after) {
		t.Fatal("the file was rewritten in place instead of being replaced")
	}
	if data, _ := os.ReadFile(p); string(data) != "new" {
		t.Fatalf("unexpected content %q", data)
	}
	if data, _ := os.ReadFile(old); string(data) != "a very long old content" {
		t.Fatalf("the old inode was modified: %q", data)
	}
}
