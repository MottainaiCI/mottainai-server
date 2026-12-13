/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package static

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	context "github.com/MottainaiCI/mottainai-server/pkg/context"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestStaticFileSystemNoSymlinks(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "b", "secret.txt"), "secret")
	writeFile(t, filepath.Join(root, "b", "sub", "inner.txt"), "inner")
	writeFile(t, filepath.Join(root, "a", "own.txt"), "own")
	for l, target := range map[string]string{
		"a/link.txt": "../b/secret.txt",
		"a/linkdir":  "../b/sub",
		"a/abs.txt":  filepath.Join(root, "b", "secret.txt"),
	} {
		if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(l))); err != nil {
			t.Fatal(err)
		}
	}

	safe := newStaticFileSystem(root, true)
	for _, name := range []string{
		"/a/link.txt", "/a/abs.txt", "/a/linkdir", "/a/linkdir/inner.txt",
		"/a/own.txt/x", "/a/../../etc/passwd", "/a/missing",
	} {
		f, err := safe.Open(name)
		if err == nil {
			f.Close()
			t.Errorf("%s: expected error", name)
		}
	}
	// The symlink errors are served as 404 by staticHandler.
	if _, err := safe.Open("/a/link.txt"); !isSymlinkError(err) {
		t.Errorf("expected symlink error, got %v", err)
	}
	if _, err := safe.Open("/a/linkdir/inner.txt"); !isSymlinkError(err) {
		t.Errorf("expected symlink error, got %v", err)
	}

	for name, content := range map[string]string{"/a/own.txt": "own", "/b/secret.txt": "secret"} {
		f, err := safe.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(f)
		f.Close()
		if string(data) != content {
			t.Fatalf("unexpected content %s", data)
		}
	}
	d, err := safe.Open("/a/")
	if err != nil {
		t.Fatal(err)
	}
	d.Close()

	// The public static files follow symlinks as before.
	unsafe := newStaticFileSystem(root, false)
	f, err := unsafe.Open("/a/link.txt")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func newStaticServer(t *testing.T, h echo.HandlerFunc, prefix string) *echo.Echo {
	t.Helper()
	cfg := setting.NewConfig(nil)
	s := &context.Services{Config: cfg, Logger: logging.New()}
	e := echo.New()
	e.HTTPErrorHandler = context.ErrorHandler(s)
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ec *echo.Context) error {
			c := context.FromEcho(ec)
			c.Services = s
			ec.Set("mottainai.context", c)
			return next(ec)
		}
	})
	e.GET(prefix+"/*", h)
	return e
}

func TestAuthStaticHandler(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "ns1", "file.txt"), "content")
	writeFile(t, filepath.Join(root, "ns2", "secret.txt"), "secret")
	if err := os.Symlink("../ns2/secret.txt", filepath.Join(root, "ns1", "link.txt")); err != nil {
		t.Fatal(err)
	}

	allowed := true
	h := AuthStatic(func(*context.Context) bool { return allowed }, root,
		Options{Prefix: "namespace", ETag: true})
	e := newStaticServer(t, h, "/namespace")

	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		return rec
	}

	rec := get("/namespace/ns1/file.txt")
	if rec.Code != 200 || rec.Body.String() != "content" || rec.Header().Get("ETag") == "" {
		t.Fatalf("unexpected response %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if rec := get("/namespace/ns1/link.txt"); rec.Code != 404 {
		t.Fatalf("symlink served: %d", rec.Code)
	}
	if rec := get("/namespace/ns1/missing"); rec.Code != 404 {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	if rec := get("/namespace/ns1"); rec.Code != http.StatusFound {
		t.Fatalf("expected redirect for the directory, got %d", rec.Code)
	}
	allowed = false
	if rec := get("/namespace/ns1/file.txt"); rec.Code != 404 {
		t.Fatalf("unauthorized request served: %d", rec.Code)
	}
}
