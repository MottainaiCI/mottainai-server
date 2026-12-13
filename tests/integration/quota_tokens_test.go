/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/http"
	"os"
	"path"
	"strings"
	"testing"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

func TestQuotasAndScopedTokens(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	helpers.BeforeStart = func(c *setting.Config) {
		c.GetStorage().Quota = setting.QuotaConfig{Enable: true, Provider: "app", DefaultNamespace: "1K"}
	}
	dir := t.TempDir()
	if err := helpers.StartServer(dir); err != nil {
		t.Fatal(err)
	}
	c, _ := helpers.NewClient()
	rc := client.RefContext{Org: "org-test", Project: "project-test"}
	base := helpers.Config.GetWeb().AppURL
	admin := helpers.Tokens[0].Key

	// Default quota of the namespaces: 1K.
	n, err := client.NamespaceCreate(c, client.NamespaceSpec{Organization: rc.Org, Project: rc.Project, Name: "small"})
	if err != nil {
		t.Fatal(err)
	}
	small := path.Join(dir, "small.bin")
	big := path.Join(dir, "big.bin")
	os.WriteFile(small, []byte(strings.Repeat("x", 600)), 0644)
	os.WriteFile(big, []byte(strings.Repeat("x", 600)), 0644)
	if err := c.UploadNamespaceFile(n.ID, small, "/"); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadNamespaceFile(n.ID, big, "/"); err == nil || !strings.Contains(err.Error(), "507") {
		t.Fatalf("expected quota exceeded, got %v", err)
	}
	var usage map[string]interface{}
	if code := call(t, "GET", "/api/v1/namespaces/"+n.ID+"/quota", admin, &usage); code != 200 ||
		usage["used_bytes"].(float64) != 600 || usage["limit_bytes"].(float64) != 1024 {
		t.Fatalf("unexpected usage %d %v", code, usage)
	}

	// Tokens bound to the project, read only.
	res, err := client.TokenCreateWithOptions(c, client.TokenOptions{Name: "ro",
		Organization: rc.Org, Project: rc.Project, Access: "read"})
	if err != nil {
		t.Fatal(err)
	}
	ro := res.Data
	if code := call(t, "GET", "/api/v1/namespaces/"+n.ID, ro, nil); code != 200 {
		t.Fatalf("read with the read-only token: %d", code)
	}
	if code := call(t, "DELETE", "/api/v1/namespaces/"+n.ID, ro, nil); code != 403 {
		t.Fatalf("write with the read-only token: %d", code)
	}
	// A scoped token has no superadmin profile.
	if code := call(t, "GET", "/api/v1/settings", ro, nil); code != 403 {
		t.Fatalf("superadmin API with a scoped token: %d", code)
	}

	// Scheduler: only with a token of the organization.
	hb := `{"hostname":"h1","config":{"queues":["q1"]}}`
	put := func(tok string) int {
		req, _ := http.NewRequest(http.MethodPut, base+"/api/v1/schedulers/s1", strings.NewReader(hb))
		req.Header.Set("Authorization", "token "+tok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := put(admin); code != 403 {
		t.Fatalf("heartbeat with an user token: %d", code)
	}
	res, err = client.TokenCreateWithOptions(c, client.TokenOptions{Name: "sched", Organization: rc.Org})
	if err != nil {
		t.Fatal(err)
	}
	if code := put(res.Data); code != 200 {
		t.Fatalf("heartbeat with the organization token: %d", code)
	}
	var list []queues.SchedulerView
	if code := call(t, "GET", "/api/v1/orgs/org-test/schedulers", admin, &list); code != 200 || len(list) != 1 {
		t.Fatalf("unexpected schedulers %d %+v", code, list)
	}
}
