/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package archive

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
)

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	ans := []string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case d.Type()&os.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			ans = append(ans, rel+" -> "+target)
		case d.Type().IsRegular():
			data, _ := os.ReadFile(p)
			ans = append(ans, rel+"="+string(data))
		}
		return nil
	})
	sort.Strings(ans)
	return ans
}

func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "sub"), 0755)
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("aaa"), 0644)
	os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("bbb"), 0644)
	os.Symlink("../a.txt", filepath.Join(src, "sub", "link"))
	// Outside of the tree: written as link, never its content.
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("T0P-S3CR3T-CONTENT"), 0600)
	os.Symlink(secret, filepath.Join(src, "evil"))

	store := blobstore.NewDirBackend(map[blobstore.Area]string{blobstore.AreaNamespaces: t.TempDir()})

	for _, mode := range []string{None, Gzip, Zstd, Xz, Bzip2} {
		t.Run(mode, func(t *testing.T) {
			// Agent -> server
			var buf bytes.Buffer
			cw, err := NewWriter(&buf, mode)
			if err != nil {
				t.Fatal(err)
			}
			if err := WriteDir(cw, src, nil); err != nil {
				t.Fatal(err)
			}
			cw.Close()
			if strings.Contains(buf.String(), "T0P-S3CR3T-CONTENT") && mode == None {
				t.Fatal("the content of the symlink target was read")
			}
			cr, err := NewReader(&buf, mode)
			if err != nil {
				t.Fatal(err)
			}
			root := "ns-" + mode
			report, err := ExtractToStore(ctx, cr, store, blobstore.AreaNamespaces, root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if report.Files != 2 || report.Symlinks != 1 || !reflect.DeepEqual(report.Skipped, []string{"evil"}) {
				t.Fatalf("unexpected report %+v", report)
			}
			info, err := store.Stat(ctx, blobstore.AreaNamespaces, root+"/sub/link")
			if err != nil || info.Symlink != "../a.txt" {
				t.Fatalf("symlink not stored: %+v %v", info, err)
			}

			// Server -> agent
			buf.Reset()
			cw, _ = NewWriter(&buf, mode)
			if err := WriteFromStore(ctx, cw, store, blobstore.AreaNamespaces, root, Options{}); err != nil {
				t.Fatal(err)
			}
			cw.Close()
			cr, _ = NewReader(&buf, mode)
			dst := t.TempDir()
			if _, err := ExtractToDir(cr, dst); err != nil {
				t.Fatal(err)
			}
			want := []string{"a.txt=aaa", "sub/b.txt=bbb", "sub/link -> ../a.txt"}
			if got := listDir(t, dst); !reflect.DeepEqual(got, want) {
				t.Fatalf("unexpected files %v", got)
			}
		})
	}

	// Filters of the download.
	var buf bytes.Buffer
	if err := WriteFromStore(ctx, &buf, store, blobstore.AreaNamespaces, "ns-none", Options{Filters: []string{`^/sub/`}}); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	ExtractToDir(&buf, dst)
	if got := listDir(t, dst); !reflect.DeepEqual(got, []string{"sub/b.txt=bbb", "sub/link -> ../a.txt"}) {
		t.Fatalf("unexpected filtered files %v", got)
	}
}

// evilTar returns a stream with entries that try to escape.
func evilTar(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(h *tar.Header, data string) {
		h.Size = int64(len(data))
		if h.Mode == 0 {
			h.Mode = 0644
		}
		tw.WriteHeader(h)
		tw.Write([]byte(data))
	}
	add(&tar.Header{Typeflag: tar.TypeReg, Name: "../escape.txt"}, "x")
	add(&tar.Header{Typeflag: tar.TypeReg, Name: "/abs.txt"}, "abs")
	add(&tar.Header{Typeflag: tar.TypeSymlink, Name: "link", Linkname: "/etc/passwd", Mode: 0777}, "")
	add(&tar.Header{Typeflag: tar.TypeSymlink, Name: "up", Linkname: "../../x", Mode: 0777}, "")
	add(&tar.Header{Typeflag: tar.TypeLink, Name: "hard", Linkname: "../../etc/passwd"}, "")
	add(&tar.Header{Typeflag: tar.TypeChar, Name: "dev", Devmajor: 1, Devminor: 3}, "")
	add(&tar.Header{Typeflag: tar.TypeReg, Name: "ok.txt"}, "ok")
	tw.Close()
	return &buf
}

func TestUnsafeEntries(t *testing.T) {
	parent := t.TempDir()
	dst := filepath.Join(parent, "dst")
	report, err := ExtractToDir(evilTar(t), dst)
	if err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, parent); !reflect.DeepEqual(got, []string{"dst/abs.txt=abs", "dst/ok.txt=ok"}) {
		t.Fatalf("unexpected files %v (%+v)", got, report)
	}
	if len(report.Skipped) != 5 {
		t.Fatalf("unexpected skipped %v", report.Skipped)
	}

	store := blobstore.NewDirBackend(map[blobstore.Area]string{blobstore.AreaArtefacts: t.TempDir()})
	sr, err := ExtractToStore(context.Background(), evilTar(t), store, blobstore.AreaArtefacts, "t1", nil)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := store.List(context.Background(), blobstore.AreaArtefacts, "")
	if !reflect.DeepEqual(files, []string{"/t1/abs.txt", "/t1/ok.txt"}) || len(sr.Skipped) != 5 {
		t.Fatalf("unexpected store files %v %+v", files, sr)
	}
	if _, err := ParseCompression("lz4"); err == nil {
		t.Fatal("expected invalid compression")
	}
}
