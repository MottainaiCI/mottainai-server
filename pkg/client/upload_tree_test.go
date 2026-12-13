/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
)

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// newUploadTreeSource creates:
//
//	src/a.txt
//	src/sub/b.txt
//	src/sub/skip.log
//	src/cache/c.txt
//	src/link.txt -> <outside>/secret.txt
//	src/linkdir  -> <outside>
func newUploadTreeSource(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	src := filepath.Join(base, "src")
	outside := filepath.Join(base, "outside")
	writeTestFile(t, filepath.Join(outside, "secret.txt"), "secret")
	writeTestFile(t, filepath.Join(src, "a.txt"), "a")
	writeTestFile(t, filepath.Join(src, "sub", "b.txt"), "b")
	writeTestFile(t, filepath.Join(src, "sub", "skip.log"), "log")
	writeTestFile(t, filepath.Join(src, "cache", "c.txt"), "c")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "linkdir")); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestUploadTreeScan(t *testing.T) {
	src := newUploadTreeSource(t)
	opts := client.NewUploadTreeOptions()
	for _, e := range []string{`\.log$`, `^cache$`} {
		if err := opts.AddExclude(e); err != nil {
			t.Fatal(err)
		}
	}
	tree := client.NewUploadTree(src, "target/", opts)
	if err := tree.Scan(); err != nil {
		t.Fatal(err)
	}
	remotes := []string{}
	for _, f := range tree.Files {
		remotes = append(remotes, f.Remote())
	}
	sort.Strings(remotes)
	if !reflect.DeepEqual(remotes, []string{"/target/a.txt", "/target/sub/b.txt"}) {
		t.Fatalf("unexpected files %v", remotes)
	}
	skipped := map[string]string{}
	for _, s := range tree.Skipped {
		rel, _ := filepath.Rel(src, s.Source)
		skipped[filepath.ToSlash(rel)] = s.Reason
	}
	for _, k := range []string{"link.txt", "linkdir", "sub/skip.log", "cache"} {
		if _, ok := skipped[k]; !ok {
			t.Errorf("%s not skipped: %v", k, skipped)
		}
	}
}

func TestUploadTreeSymlinkSource(t *testing.T) {
	src := newUploadTreeSource(t)
	for _, p := range []string{"link.txt", "linkdir"} {
		tree := client.NewUploadTree(filepath.Join(src, p), "/", nil)
		if err := tree.Scan(); !errors.Is(err, client.ErrUploadSymlink) {
			t.Fatalf("%s: expected ErrUploadSymlink, got %v", p, err)
		}
	}
}

func TestUploadTreeRunReport(t *testing.T) {
	src := newUploadTreeSource(t)
	out := &bytes.Buffer{}
	opts := client.NewUploadTreeOptions()
	opts.Output = out
	tree := client.NewUploadTree(src, "/", opts)
	if err := tree.Scan(); err != nil {
		t.Fatal(err)
	}
	report := tree.Run(func(full, rel string) error {
		if strings.HasSuffix(full, "b.txt") {
			return errors.New("boom")
		}
		return nil
	})
	if !report.HasErrors() || len(report.Failed) != 1 || len(report.Uploaded) != 3 {
		t.Fatalf("unexpected report %+v\n%s", report, out.String())
	}

	opts.DryRun = true
	called := false
	report = tree.Run(func(full, rel string) error { called = true; return nil })
	if called || report.HasErrors() || len(report.Uploaded) != 4 {
		t.Fatalf("unexpected dry-run report %+v", report)
	}
}

// newNamespaceUploadServer emulates the namespace upload API over a
// dir blobstore backend.
func newNamespaceUploadServer(t *testing.T, store blobstore.Backend) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mottainai/api/v1/namespaces/"+testNamespaceID+"/files" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer f.Close()
		// The namespace of the tests is stored under "ns".
		key, err := blobstore.CleanKey("ns", r.FormValue("path"), r.FormValue("name"))
		if err == nil {
			err = store.Put(r.Context(), blobstore.AreaNamespaces, key, f, h.Size)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Write([]byte(`{"processed":"true","status":"ok"}`))
	}))
}

func readBlob(t *testing.T, store blobstore.Backend, key string) string {
	t.Helper()
	r, _, err := store.Get(context.Background(), blobstore.AreaNamespaces, key)
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	defer r.Close()
	data, _ := io.ReadAll(r)
	return string(data)
}

// Regression test: re-uploading a file must replace the existing one and
// the server errors must be reported.
func TestUploadNamespaceTreeReplace(t *testing.T) {
	store := blobstore.NewDirBackend(map[blobstore.Area]string{
		blobstore.AreaNamespaces: t.TempDir(),
	})
	srv := newNamespaceUploadServer(t, store)
	defer srv.Close()
	f := newGuardTestFetcher(t, srv.URL)

	src := newUploadTreeSource(t)
	upload := func(full, rel string) error { return f.UploadNamespaceFile(testNamespaceID, full, rel) }

	for _, content := range []string{"first", "second version"} {
		writeTestFile(t, filepath.Join(src, "sub", "b.txt"), content)
		tree := client.NewUploadTree(src, "/dest", nil)
		if err := tree.Scan(); err != nil {
			t.Fatal(err)
		}
		if report := tree.Run(upload); report.HasErrors() {
			t.Fatalf("unexpected errors %+v", report.Failed)
		}
		if got := readBlob(t, store, "ns/dest/sub/b.txt"); got != content {
			t.Fatalf("file not replaced: %q", got)
		}
	}

	files, err := store.List(context.Background(), blobstore.AreaNamespaces, "ns")
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"/dest/a.txt", "/dest/cache/c.txt", "/dest/sub/b.txt", "/dest/sub/skip.log"}
	if !reflect.DeepEqual(files, expected) {
		t.Fatalf("unexpected files %v", files)
	}

	// A directory with the same name of the file: explicit error.
	other := filepath.Join(t.TempDir(), "sub")
	writeTestFile(t, other, "x")
	err = f.UploadNamespaceFile(testNamespaceID, other, "/dest")
	if err == nil || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("expected directory error, got %v", err)
	}

	// Symlinks are never uploaded.
	err = f.UploadNamespaceFile(testNamespaceID, filepath.Join(src, "link.txt"), "/dest")
	if !errors.Is(err, client.ErrUploadSymlink) {
		t.Fatalf("expected ErrUploadSymlink, got %v", err)
	}
}

// testNamespaceID is the id of the namespace of the upload tests (an id
// doesn't require the resolution of the reference).
const testNamespaceID = "0123456789abcdef0123456789abcdef"

func TestStorageRemovePaths(t *testing.T) {
	var got, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.EscapedPath()
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		w.Write([]byte(`{"processed":"true","status":"ok"}`))
	}))
	defer srv.Close()
	f := newGuardTestFetcher(t, srv.URL)
	if err := client.StorageRemovePaths(f, testNamespaceID, client.RefContext{}, "/a/b c"); err != nil {
		t.Fatal(err)
	}
	if got != "DELETE /mottainai/api/v1/storages/"+testNamespaceID+"/files" || body != `{"paths":["/a/b c"]}` {
		t.Fatalf("unexpected request %s %s", got, body)
	}
}
