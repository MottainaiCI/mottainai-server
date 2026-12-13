/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore_test

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
)

func put(t *testing.T, s blobstore.Backend, key, data string) {
	t.Helper()
	if err := s.Put(context.Background(), blobstore.AreaNamespaces, key,
		strings.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, s blobstore.Backend, key string) string {
	t.Helper()
	r, _, err := s.Get(context.Background(), blobstore.AreaNamespaces, key)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	data, _ := io.ReadAll(r)
	return string(data)
}

func TestSync(t *testing.T) {
	ctx := context.Background()
	store := blobstore.NewDirBackend(map[blobstore.Area]string{
		blobstore.AreaNamespaces: t.TempDir(),
	})

	put(t, store, "src/a.txt", "aaa")
	put(t, store, "src/sub/b.txt", "bbb")
	put(t, store, "src/skip.log", "log")
	put(t, store, "dst/old.txt", "old")
	put(t, store, "dst/keep.log", "keep")

	src := blobstore.Location{Area: blobstore.AreaNamespaces, Prefix: "src"}
	dst := blobstore.Location{Area: blobstore.AreaNamespaces, Prefix: "dst"}
	opts := blobstore.SyncOptions{Delete: true, Filters: []string{`\.txt$`}}

	// Dry run: nothing changes.
	dry := opts
	dry.DryRun = true
	r, err := blobstore.Sync(ctx, store, src, dst, dry)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Copied, []string{"/a.txt", "/sub/b.txt"}) ||
		!reflect.DeepEqual(r.Deleted, []string{"/old.txt"}) || r.Skipped != 1 {
		t.Fatalf("unexpected dry run report %+v", r)
	}
	if read(t, store, "dst/old.txt") != "old" {
		t.Fatal("dry run modified the destination")
	}

	r, err = blobstore.Sync(ctx, store, src, dst, opts)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := store.List(ctx, blobstore.AreaNamespaces, "dst")
	if !reflect.DeepEqual(files, []string{"/a.txt", "/keep.log", "/sub/b.txt"}) {
		t.Fatalf("unexpected destination %v (%+v)", files, r)
	}

	// Second run: everything is up to date.
	r, err = blobstore.Sync(ctx, store, src, dst, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Copied) != 0 || len(r.Deleted) != 0 || r.Unchanged != 2 {
		t.Fatalf("unexpected second report %+v", r)
	}

	// Changed file with the same size: detected by the checksum.
	put(t, store, "src/a.txt", "AAA")
	r, err = blobstore.Sync(ctx, store, src, dst, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Copied, []string{"/a.txt"}) || read(t, store, "dst/a.txt") != "AAA" {
		t.Fatalf("unexpected report after change with same size %+v", r)
	}

	// Changed file
	put(t, store, "src/a.txt", "changed")
	r, err = blobstore.Sync(ctx, store, src, dst, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Copied, []string{"/a.txt"}) || read(t, store, "dst/a.txt") != "changed" {
		t.Fatalf("unexpected report after change %+v", r)
	}

	if _, err := blobstore.Sync(ctx, store, dst, dst, opts); err == nil {
		t.Fatal("expected error with the same namespace")
	}
	if _, err := blobstore.Sync(ctx, store, src, dst, blobstore.SyncOptions{Filters: []string{"("}}); err == nil {
		t.Fatal("expected error with invalid filter")
	}
}
