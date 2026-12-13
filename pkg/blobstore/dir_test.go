/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestCleanKey(t *testing.T) {
	if _, err := CleanKey("a/../../etc/passwd"); err == nil {
		t.Fatal("expected error on path traversal")
	}
	k, err := CleanKey("/ns", "sub//dir", "file.txt")
	if err != nil || k != "ns/sub/dir/file.txt" {
		t.Fatalf("unexpected %s %v", k, err)
	}
}

func TestDirBackend(t *testing.T) {
	ctx := context.Background()
	b := NewDirBackend(map[Area]string{
		AreaArtefacts:  t.TempDir(),
		AreaNamespaces: t.TempDir(),
	})

	for _, f := range []string{"t1/a.txt", "t1/sub/b.txt"} {
		if err := b.Put(ctx, AreaArtefacts, f, strings.NewReader(f), -1); err != nil {
			t.Fatal(err)
		}
	}

	files, err := b.List(ctx, AreaArtefacts, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, []string{"/a.txt", "/sub/b.txt"}) {
		t.Fatalf("unexpected list %v", files)
	}

	if err := b.Copy(ctx, AreaArtefacts, "t1", AreaNamespaces, "ns1"); err != nil {
		t.Fatal(err)
	}
	r, info, err := b.Get(ctx, AreaNamespaces, "ns1/sub/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	r.Close()
	if string(data) != "t1/sub/b.txt" || info.Size != int64(len(data)) {
		t.Fatalf("unexpected content %s", data)
	}

	dirs, _ := b.ListDirs(ctx, AreaNamespaces)
	if !reflect.DeepEqual(dirs, []string{"ns1"}) {
		t.Fatalf("unexpected dirs %v", dirs)
	}

	if err := b.Delete(ctx, AreaNamespaces, ""); err == nil {
		t.Fatal("expected error on delete of the area")
	}
	if err := b.Delete(ctx, AreaNamespaces, "ns1/sub"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Stat(ctx, AreaNamespaces, "ns1/sub/b.txt"); err != ErrNotFound {
		t.Fatalf("expected not found: %v", err)
	}

	if _, err := b.Stat(ctx, AreaStorages, "x"); err == nil {
		t.Fatal("expected error for not configured area")
	}
}
