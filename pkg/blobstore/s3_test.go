/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"io"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/minio/minio-go/v7"
)

func TestOrgBucket(t *testing.T) {
	cases := map[string]string{
		"acme":      "mottainai-acme",
		"acme.corp": "mottainai-acme.corp",
		"my_org":    "", // changed: hash suffix
		"a-b":       "mottainai-a-b",
	}
	for org, want := range cases {
		got := OrgBucket("mottainai-", org)
		if want != "" && got != want {
			t.Errorf("%s: %s", org, got)
		}
		if len(got) > 63 || strings.ContainsAny(got, "_ABC") {
			t.Errorf("%s: invalid bucket %s", org, got)
		}
	}
	if OrgBucket("mottainai-", "my_org") == OrgBucket("mottainai-", "my-org") {
		t.Error("two organizations share a bucket")
	}
	long := strings.Repeat("a", 63)
	if b := OrgBucket("mottainai-", long); len(b) > 63 {
		t.Errorf("bucket too long %s", b)
	}
	for k, want := range map[string]string{
		"acme/ci/ns/repo":    "acme",
		"org/acme/ci/cache":  "acme",
		"users/bob/personal": "",
		"":                   "",
	} {
		area := AreaNamespaces
		if strings.HasPrefix(k, "org/") || strings.HasPrefix(k, "users/") {
			area = AreaStorages
		}
		if got := KeyOrganization(area, k); got != want {
			t.Errorf("%s: %q", k, got)
		}
	}
}

func newFakeS3(t *testing.T, perOrg bool) *S3Backend {
	t.Helper()
	srv := httptest.NewServer(gofakes3.New(s3mem.New()).Server())
	t.Cleanup(srv.Close)
	b, err := NewS3Backend(&setting.S3Config{
		Endpoint:     strings.TrimPrefix(srv.URL, "http://"),
		Bucket:       "mottainai",
		AccessKey:    "key",
		SecretKey:    "secret",
		Region:       "us-east-1",
		PathStyle:    true,
		CreateBucket: true,
		BucketPerOrg: perOrg,
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestS3BucketPerOrg(t *testing.T) {
	ctx := context.Background()
	s := newFakeS3(t, true)

	put := func(area Area, key, data string) {
		t.Helper()
		if err := s.Put(ctx, area, key, strings.NewReader(data), int64(len(data))); err != nil {
			t.Fatal(err)
		}
	}
	put(AreaNamespaces, "acme/ci/ns/repo/a.txt", "aaa")
	put(AreaNamespaces, "other/x/ns/repo/b.txt", "bbb")
	put(AreaStorages, "users/bob/cache/c.txt", "ccc")
	if err := s.PutSymlink(ctx, AreaNamespaces, "acme/ci/ns/repo/latest", "a.txt"); err != nil {
		t.Fatal(err)
	}

	buckets, err := s.Client.ListBuckets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, b := range buckets {
		names = append(names, b.Name)
	}
	if !reflect.DeepEqual(names, []string{"mottainai", "mottainai-acme", "mottainai-other"}) {
		t.Fatalf("unexpected buckets %v", names)
	}
	// The object of acme is only in its bucket.
	if _, err := s.Client.StatObject(ctx, "mottainai-acme", "namespaces/acme/ci/ns/repo/a.txt", minio.StatObjectOptions{}); err != nil {
		t.Fatalf("object not in the bucket of the organization: %v", err)
	}

	files, err := s.List(ctx, AreaNamespaces, "acme/ci/ns/repo")
	if err != nil || !reflect.DeepEqual(files, []string{"/a.txt", "/latest"}) {
		t.Fatalf("unexpected list %v %v", files, err)
	}
	info, err := s.Stat(ctx, AreaNamespaces, "acme/ci/ns/repo/latest")
	if err != nil || info.Symlink != "a.txt" {
		t.Fatalf("unexpected symlink %+v %v", info, err)
	}
	if _, _, err := s.Get(ctx, AreaNamespaces, "acme/ci/ns/repo/latest"); err != ErrSymlink {
		t.Fatalf("expected ErrSymlink, got %v", err)
	}
	// Missing organization: empty tree.
	if files, err := s.List(ctx, AreaNamespaces, "missing/x/ns/y"); err != nil || len(files) != 0 {
		t.Fatalf("unexpected list of a missing bucket %v %v", files, err)
	}
	if _, err := s.Stat(ctx, AreaNamespaces, "missing/x/ns/y/f"); err != ErrNotFound {
		t.Fatalf("expected not found, got %v", err)
	}

	// Server side copy between the buckets (e.g. tag of the artefacts).
	put(AreaArtefacts, "acme/ci/users/bob/t1/out.bin", "outout")
	if _, err := Sync(ctx, s, Location{AreaArtefacts, "acme/ci/users/bob/t1"},
		Location{AreaNamespaces, "other/x/ns/repo"}, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	r, _, err := s.Get(ctx, AreaNamespaces, "other/x/ns/repo/out.bin")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	r.Close()
	if string(data) != "outout" {
		t.Fatalf("unexpected copy %q", data)
	}
	// The sha256 metadata is kept by the copy.
	src, _ := s.Stat(ctx, AreaArtefacts, "acme/ci/users/bob/t1/out.bin")
	dst, _ := s.Stat(ctx, AreaNamespaces, "other/x/ns/repo/out.bin")
	if src.SHA256 == "" || src.SHA256 != dst.SHA256 {
		t.Fatalf("checksum not kept %q %q", src.SHA256, dst.SHA256)
	}

	if err := s.Delete(ctx, AreaNamespaces, "acme/ci/ns/repo"); err != nil {
		t.Fatal(err)
	}
	if files, _ := s.List(ctx, AreaNamespaces, "acme/ci/ns/repo"); len(files) != 0 {
		t.Fatalf("tree not removed %v", files)
	}
}
