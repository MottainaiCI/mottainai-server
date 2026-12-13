/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestS3PublicDirect checks through the API a namespace with a managed
// public bucket on a S3 backend: the downloads are redirected to the
// bucket readable without token, the other operations pass from the
// server.
func TestS3PublicDirect(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	s3 := httptest.NewServer(gofakes3.New(s3mem.New()).Server())
	defer s3.Close()
	helpers.BeforeStart = func(c *setting.Config) {
		c.GetStorage().NamespaceBackends = map[string]setting.NamespaceBackendConfig{
			"pub": {Type: "s3", S3: setting.S3Config{Endpoint: strings.TrimPrefix(s3.URL, "http://"),
				Bucket: "mottainai", AccessKey: "k", SecretKey: "s", Region: "us-east-1", PathStyle: true,
				CreateBucket: true, PublicURL: s3.URL,
				NamespaceBuckets: setting.S3NamespaceBucketsConfig{Managed: true, PublicDirect: true}}},
		}
	}
	dir := t.TempDir()
	if err := helpers.StartServer(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := setting.NewConfig(nil)
		c.GetStorage().Type = blobstore.BackendDir
		blobstore.Setup(c)
	})
	policies := map[string]string{}
	blobstore.Router().S3("pub").SetPolicyFunc(func(_ context.Context, bucket, policy string) error {
		policies[bucket] = policy
		return nil
	})
	c, err := helpers.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	tok := helpers.Tokens[0].Key
	rc := client.RefContext{Org: "org-test", Project: "project-test"}

	// The superadmin enables the backend for the organization.
	if code := callBody(t, "PUT", "/api/v1/orgs/org-test/namespace-backends", tok, "application/json",
		`{"backends":["default","pub"]}`); code != 200 {
		t.Fatalf("org backends: %d", code)
	}
	var backends []map[string]interface{}
	if code := call(t, "GET", "/api/v1/orgs/org-test/namespace-backends", tok, &backends); code != 200 ||
		len(backends) != 2 || backends[1]["name"] != "pub" || backends[1]["s3_public_direct"] != true {
		t.Fatalf("backends of the form: %d %v", code, backends)
	}

	// Only public namespaces.
	if _, err := client.NamespaceCreate(c, client.NamespaceSpec{Organization: rc.Org, Project: rc.Project,
		Scope: "project", Name: "site", Backend: "pub", S3BucketMode: "managed", S3PublicDirect: true}); err == nil {
		t.Fatal("private namespace with s3_public_direct")
	}
	n, err := client.NamespaceCreate(c, client.NamespaceSpec{Organization: rc.Org, Project: rc.Project,
		Scope: "project", Name: "site", Backend: "pub", Visibility: "public",
		S3BucketMode: "managed", S3PublicDirect: true})
	if err != nil || n.S3Bucket == "" || !n.S3PublicDirect {
		t.Fatalf("public namespace: %+v %v", n, err)
	}
	if !strings.Contains(policies[n.S3Bucket], "s3:GetObject") {
		t.Fatalf("policy not applied: %v", policies)
	}
	f := path.Join(dir, "logo.png")
	os.WriteFile(f, []byte("png"), 0644)
	if err := c.UploadNamespaceFile(n.ID, f, "/img"); err != nil {
		t.Fatal(err)
	}

	// Download: redirect to the public bucket (no token in the URL).
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.Get(helpers.Config.GetWeb().AppURL + "/namespace/" + n.Path + "/img/logo.png")
	if err != nil {
		t.Fatal(err)
	}
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusTemporaryRedirect || loc != s3.URL+"/"+n.S3Bucket+"/img/logo.png" {
		t.Fatalf("redirect: %d %s", resp.StatusCode, loc)
	}
	if r, err := http.Get(loc); err != nil || r.StatusCode != 200 {
		t.Fatalf("public download: %v %v", r, err)
	}
	// The listing passes from the server.
	files, err := client.NamespaceFiles(c, n.ID, rc)
	if err != nil || len(files) != 1 {
		t.Fatalf("files: %v %v", files, err)
	}

	// Private only after the disable of s3_public_direct.
	if code := callBody(t, "PUT", "/api/v1/namespaces/"+n.ID, tok, "application/json", `{"visibility":"private"}`); code != 409 {
		t.Fatalf("private with public direct: %d", code)
	}
	if code := callBody(t, "PUT", "/api/v1/namespaces/"+n.ID, tok, "application/json",
		`{"visibility":"private","s3_public_direct":false}`); code != 200 {
		t.Fatalf("disable public direct: %d", code)
	}
	if policies[n.S3Bucket] != "" {
		t.Fatal("policy not removed")
	}
	resp, _ = noRedirect.Get(helpers.Config.GetWeb().AppURL + "/namespace/" + n.Path + "/img/logo.png")
	if resp.StatusCode == http.StatusTemporaryRedirect {
		t.Fatal("redirect after the disable")
	}

	// The bucket is removed with the namespace.
	if err := client.NamespaceDelete(c, n.ID, rc); err != nil {
		t.Fatal(err)
	}
	if ok, _ := blobstore.Router().S3("pub").Client.BucketExists(context.Background(), n.S3Bucket); ok {
		t.Fatal("managed bucket not removed")
	}
}
