/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	minio "github.com/minio/minio-go/v7"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// fakeS3 starts a S3 service (gofakes3 doesn't check the credentials:
// the anonymous reads are always permitted) and returns the backend with
// the configuration changed by cfg.
func fakeS3(t *testing.T, cfg func(c *setting.S3Config)) (*S3Backend, string, map[string]string) {
	t.Helper()
	srv := httptest.NewServer(gofakes3.New(s3mem.New()).Server())
	t.Cleanup(srv.Close)
	c := &setting.S3Config{Endpoint: strings.TrimPrefix(srv.URL, "http://"), Bucket: "mottainai",
		AccessKey: "MAINKEY", SecretKey: "secret", Region: "us-east-1", PathStyle: true, CreateBucket: true}
	if cfg != nil {
		cfg(c)
	}
	b, err := NewS3Backend(c)
	if err != nil {
		t.Fatal(err)
	}
	// gofakes3 doesn't support the bucket policies.
	policies := map[string]string{}
	var mu sync.Mutex
	b.setPolicy = func(_ context.Context, bucket, policy string) error {
		mu.Lock()
		defer mu.Unlock()
		if policy == "" {
			delete(policies, bucket)
		} else {
			policies[bucket] = policy
		}
		return nil
	}
	return b, srv.URL, policies
}

func TestS3NamespaceBuckets(t *testing.T) {
	ctx := context.Background()
	b, base, policies := fakeS3(t, func(c *setting.S3Config) {
		c.NamespaceBuckets = setting.S3NamespaceBucketsConfig{Managed: true, PublicDirect: true,
			External: map[string]setting.S3ExternalBucket{
				"site": {Bucket: "shared", Prefix: "web/site", Public: true},
			}}
	})
	b.cfg.PublicURL = base

	// Managed: the files of the namespace at the root of the bucket.
	if err := b.CreateBucket(ctx, "mtn-acme-ci-site"); err != nil {
		t.Fatal(err)
	}
	if err := b.CreateBucket(ctx, "mtn-acme-ci-site"); err == nil {
		t.Fatal("existing bucket created again")
	}
	if err := b.SetPublicRead(ctx, "mtn-acme-ci-site", true); err != nil || !strings.Contains(policies["mtn-acme-ci-site"], `"s3:GetObject"`) {
		t.Fatalf("public policy: %v %v", policies, err)
	}
	root := "acme/ci/ns/site"
	v, err := b.NamespaceView(root, BucketManaged, "mtn-acme-ci-site", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.EnsureDir(ctx, AreaNamespaces, root); err != nil {
		t.Fatal(err)
	}
	if err := v.Put(ctx, AreaNamespaces, root+"/img/logo.png", strings.NewReader("png"), 3); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Client.StatObject(ctx, "mtn-acme-ci-site", "img/logo.png", minioStat()); err != nil {
		t.Fatalf("object not at the root of the bucket: %v", err)
	}
	if l, err := v.List(ctx, AreaNamespaces, root); err != nil || len(l) != 1 || l[0] != "/img/logo.png" {
		t.Fatalf("list: %v %v", l, err)
	}
	u := v.PublicURL(AreaNamespaces, root+"/img/logo.png")
	if u != base+"/mtn-acme-ci-site/img/logo.png" {
		t.Fatalf("public url %s", u)
	}
	if resp, err := http.Get(u); err != nil || resp.StatusCode != 200 {
		t.Fatalf("anonymous get: %v %v", resp, err)
	}
	if err := v.VerifyPublic(ctx); err != nil {
		t.Fatal(err)
	}
	if err := v.Put(ctx, AreaNamespaces, "acme/ci/ns/other/x", strings.NewReader("x"), 1); err == nil {
		t.Fatal("key outside the namespace accepted")
	}
	// Removal of the namespace and of the managed bucket.
	if err := v.Delete(ctx, AreaNamespaces, root); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveBucket(ctx, "mtn-acme-ci-site"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.Client.BucketExists(ctx, "mtn-acme-ci-site"); ok {
		t.Fatal("bucket not removed")
	}

	// External: existing bucket with a prefix, never administered.
	if err := b.Client.MakeBucket(ctx, "shared", minioMake()); err != nil {
		t.Fatal(err)
	}
	b.Client.PutObject(ctx, "shared", "other/keep.txt", strings.NewReader("k"), 1, minioPut())
	ext, err := b.NamespaceView("acme/ci/ns/www", BucketExternal, "site", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := ext.Put(ctx, AreaNamespaces, "acme/ci/ns/www/index.html", strings.NewReader("hi"), 2); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Client.StatObject(ctx, "shared", "web/site/index.html", minioStat()); err != nil {
		t.Fatalf("object not under the prefix: %v", err)
	}
	if u := ext.PublicURL(AreaNamespaces, "acme/ci/ns/www/index.html"); u != base+"/shared/web/site/index.html" {
		t.Fatalf("external public url %s", u)
	}
	if err := ext.Delete(ctx, AreaNamespaces, "acme/ci/ns/www"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Client.StatObject(ctx, "shared", "other/keep.txt", minioStat()); err != nil {
		t.Fatal("the objects outside the prefix were removed")
	}
	if _, err := b.NamespaceView("x/y/ns/z", BucketExternal, "missing", false); err == nil {
		t.Fatal("unknown external bucket")
	}
}

func TestS3ExternalOverlap(t *testing.T) {
	_, err := NewS3Backend(&setting.S3Config{Endpoint: "127.0.0.1:1", Bucket: "mottainai",
		NamespaceBuckets: setting.S3NamespaceBucketsConfig{External: map[string]setting.S3ExternalBucket{
			"a": {Bucket: "shared", Prefix: "web"}, "b": {Bucket: "shared", Prefix: "web/site"}}}})
	if err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("overlapping external buckets: %v", err)
	}
	_, err = NewS3Backend(&setting.S3Config{Endpoint: "127.0.0.1:1", Bucket: "mottainai",
		NamespaceBuckets: setting.S3NamespaceBucketsConfig{External: map[string]setting.S3ExternalBucket{
			"a": {Bucket: "mottainai"}}}})
	if err == nil {
		t.Fatal("external bucket over the objects of the backend")
	}
	if BucketFromTemplate("", "ACME", "C_I", "site", "") != "mtn-acme-c-i-site" {
		t.Fatal(BucketFromTemplate("", "ACME", "C_I", "site", ""))
	}
}

// fakeSTS answers to AssumeRole with temporary credentials.
func fakeSTS(t *testing.T, fail bool) (string, *int) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		r.ParseForm()
		if fail || r.Form.Get("Action") != "AssumeRole" || r.Form.Get("RoleArn") != "arn:role" {
			w.WriteHeader(403)
			io.WriteString(w, `<ErrorResponse><Error><Code>AccessDenied</Code><Message>no</Message></Error></ErrorResponse>`)
			return
		}
		exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		io.WriteString(w, `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult>`+
			`<Credentials><AccessKeyId>TEMPKEY</AccessKeyId><SecretAccessKey>tempsecret</SecretAccessKey>`+
			`<SessionToken>TOKEN123</SessionToken><Expiration>`+exp+`</Expiration></Credentials>`+
			`</AssumeRoleResult></AssumeRoleResponse>`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &calls
}

func TestS3PresignSTS(t *testing.T) {
	ctx := context.Background()
	// Without presign: no URL (the server proxies).
	b, _, _ := fakeS3(t, nil)
	if u, _ := b.PresignGet(ctx, AreaNamespaces, "a/b/ns/c/f", 0); u != "" {
		t.Fatalf("presign without presigned_ttl_sec: %s", u)
	}

	// Presign for a public endpoint of another domain.
	b, _, _ = fakeS3(t, func(c *setting.S3Config) {
		c.PresignedTTLSec = 300
		c.PresignEndpoint = "s3.downloads.example.org"
		yes := true
		c.PresignUseSSL = &yes
	})
	u, err := b.PresignGet(ctx, AreaNamespaces, "a/b/ns/c/f", 0)
	if err != nil || !strings.HasPrefix(u, "https://s3.downloads.example.org/mottainai/namespaces/a/b/ns/c/f?") ||
		!strings.Contains(u, "MAINKEY") {
		t.Fatalf("presigned url %s %v", u, err)
	}

	// STS: temporary credentials, never the key of the backend.
	stsURL, calls := fakeSTS(t, false)
	b, _, _ = fakeS3(t, func(c *setting.S3Config) {
		c.PresignedTTLSec = 300
		c.STS = setting.S3STSConfig{Enable: true, Endpoint: stsURL, RoleARN: "arn:role", Duration: "1h"}
	})
	u, err = b.PresignGet(ctx, AreaNamespaces, "a/b/ns/c/f", 0)
	q, _ := url.Parse(u)
	if err != nil || !strings.HasPrefix(q.Query().Get("X-Amz-Credential"), "TEMPKEY/") ||
		q.Query().Get("X-Amz-Security-Token") != "TOKEN123" || strings.Contains(u, "MAINKEY") {
		t.Fatalf("sts presigned url %s %v", u, err)
	}
	b.PresignGet(ctx, AreaNamespaces, "a/b/ns/c/g", 0)
	if *calls != 1 {
		t.Fatalf("temporary credentials not cached: %d calls", *calls)
	}
	if ttl, sts := b.Presign(); ttl != 300*time.Second || !sts {
		t.Fatal("presign info")
	}

	// STS failure: no URL (the download is proxied), never the main key.
	stsURL, _ = fakeSTS(t, true)
	b, _, _ = fakeS3(t, func(c *setting.S3Config) {
		c.PresignedTTLSec = 300
		c.STS = setting.S3STSConfig{Enable: true, Endpoint: stsURL, RoleARN: "arn:role"}
	})
	if u, err := b.PresignGet(ctx, AreaNamespaces, "a/b/ns/c/f", 0); err != nil || u != "" {
		t.Fatalf("presign with STS failure: %s %v", u, err)
	}
	// The duration must cover the TTL.
	if _, err := NewS3Backend(&setting.S3Config{Endpoint: "127.0.0.1:1", Bucket: "m", PresignedTTLSec: 7200,
		STS: setting.S3STSConfig{Enable: true, RoleARN: "arn:role", Duration: "1h"}}); err == nil {
		t.Fatal("sts duration shorter than the presign ttl")
	}
}

func minioStat() minio.StatObjectOptions { return minio.StatObjectOptions{} }
func minioMake() minio.MakeBucketOptions { return minio.MakeBucketOptions{} }
func minioPut() minio.PutObjectOptions   { return minio.PutObjectOptions{} }
