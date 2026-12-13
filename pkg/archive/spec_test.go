/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package archive

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
)

func tarNames(t *testing.T, data []byte) []string {
	t.Helper()
	ans := []string{}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch h.Typeflag {
		case tar.TypeSymlink:
			ans = append(ans, h.Name+" -> "+h.Linkname)
		case tar.TypeReg:
			body, _ := io.ReadAll(tr)
			ans = append(ans, h.Name+"="+string(body))
		}
	}
	sort.Strings(ans)
	return ans
}

func specStore(t *testing.T) (*blobstore.DirBackend, string) {
	t.Helper()
	root := t.TempDir()
	ns := filepath.Join(root, "ns")
	os.MkdirAll(filepath.Join(ns, "amd64"), 0755)
	os.MkdirAll(filepath.Join(ns, "arm64"), 0755)
	os.WriteFile(filepath.Join(ns, "amd64", "pkg.tar"), []byte("amd"), 0644)
	os.WriteFile(filepath.Join(ns, "amd64", "pkg.log"), []byte("log"), 0644)
	os.WriteFile(filepath.Join(ns, "arm64", "pkg.tar"), []byte("arm"), 0644)
	os.WriteFile(filepath.Join(ns, "README"), []byte("readme"), 0644)
	// A symlink stored as symlink: the target outside is never read.
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("T0P-S3CR3T-CONTENT"), 0600)
	os.Symlink(secret, filepath.Join(ns, "amd64", "evil"))
	os.Symlink("pkg.tar", filepath.Join(ns, "amd64", "latest"))
	return blobstore.NewDirBackend(map[blobstore.Area]string{blobstore.AreaNamespaces: root}), "ns"
}

func TestExportSpec(t *testing.T) {
	store, ns := specStore(t)
	spec, err := ParseSpec([]byte(`
match_prefix: [/amd64/, /README]
ignore_regexes: ['\.log$']
rename: [{source: /README, dest: /docs/README.md}]
rename_paths: [{source: /amd64/, dest: /x86_64/}]
`))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteFromStore(context.Background(), &buf, store, blobstore.AreaNamespaces, ns,
		Options{Spec: spec}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "T0P-S3CR3T-CONTENT") {
		t.Fatal("the content of the target of a symlink has been read")
	}
	got := tarNames(t, buf.Bytes())
	want := []string{
		"docs/README.md=readme",
		"x86_64/evil -> " + mustReadlink(t, store, ns, "amd64/evil"),
		"x86_64/latest -> pkg.tar",
		"x86_64/pkg.tar=amd",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected entries\n got %v\nwant %v", got, want)
	}

	// Writer section: only the subtree arm64 and a file.
	spec, _ = ParseSpec([]byte(`{"writer": {"dirs": ["arm64"], "files": ["/README"]}}`))
	buf.Reset()
	if err := WriteFromStore(context.Background(), &buf, store, blobstore.AreaNamespaces, ns,
		Options{Spec: spec}); err != nil {
		t.Fatal(err)
	}
	if got := tarNames(t, buf.Bytes()); !reflect.DeepEqual(got,
		[]string{"README=readme", "arm64/pkg.tar=arm"}) {
		t.Fatalf("unexpected writer entries %v", got)
	}
}

func mustReadlink(t *testing.T, store *blobstore.DirBackend, ns, f string) string {
	t.Helper()
	l, err := os.Readlink(filepath.Join(store.Roots[blobstore.AreaNamespaces], ns, f))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestImportSpec(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(h *tar.Header, body string) {
		h.Size = int64(len(body))
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		h.Mode = 0644
		tw.WriteHeader(h)
		tw.Write([]byte(body))
	}
	add(&tar.Header{Name: "build/out.bin"}, "out")
	add(&tar.Header{Name: "build/debug.log"}, "log")
	add(&tar.Header{Name: "build/tmp/x"}, "tmp")
	add(&tar.Header{Name: "build/current", Typeflag: tar.TypeSymlink, Linkname: "out.bin"}, "")
	add(&tar.Header{Name: "build/hard", Typeflag: tar.TypeLink, Linkname: "build/out.bin"}, "")
	// A rename that escapes the tree is refused by the spec validation.
	tw.Close()

	if _, err := ParseSpec([]byte(`rename_paths: [{source: /build/, dest: /../../x/}]`)); err == nil {
		t.Fatal("expected an error for a rename outside of the tree")
	}

	spec, err := ParseSpec([]byte(`
ignore_files: [/build/debug.log]
ignore_regexes: ['^/build/tmp/']
rename_paths: [{source: /build/, dest: /dist/}]
`))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := blobstore.NewDirBackend(map[blobstore.Area]string{blobstore.AreaArtefacts: dir})
	report, err := ExtractToStore(context.Background(), &buf, store, blobstore.AreaArtefacts, "t1", spec)
	if err != nil {
		t.Fatal(err)
	}
	if report.Filtered != 2 || report.Files != 2 || report.Symlinks != 1 {
		t.Fatalf("unexpected report %+v", report)
	}
	got := listDir(t, filepath.Join(dir, "t1"))
	want := []string{"dist/current -> out.bin", "dist/hard=out", "dist/out.bin=out"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected tree\n got %v\nwant %v", got, want)
	}
}

func TestSpecText(t *testing.T) {
	s, err := ParseSpec([]byte(`ignore_files: [/a]`))
	if err != nil || len(s.IgnoreFiles) != 1 {
		t.Fatalf("yaml spec %v %+v", err, s)
	}
	s, err = ParseSpec([]byte(`{"match_prefix": ["/b"]}`))
	if err != nil || s.MatchPrefix[0] != "/b" {
		t.Fatalf("json spec %v %+v", err, s)
	}
	if _, err := ParseSpec([]byte(`ignore_regexes: ['(']`)); err == nil {
		t.Fatal("expected an error for an invalid regex")
	}
	if s, err := ParseSpec([]byte("  ")); s != nil || err != nil {
		t.Fatalf("empty spec %+v %v", s, err)
	}
	if SpecString(nil) != "" {
		t.Fatal("nil spec as text")
	}
	p, _ := ParseSpec([]byte(SpecString(s)))
	if p == nil || p.MatchPrefix[0] != "/b" {
		t.Fatalf("round trip %+v", p)
	}
}
