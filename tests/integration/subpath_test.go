/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/http"
	"os"
	"path"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestSubPath checks the server under a sub path (web.url), e.g. behind a
// reverse proxy that doesn't remove the prefix: API, static files, client
// and agent.
func TestSubPath(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	helpers.BeforeStart = func(c *setting.Config) {
		c.GetWeb().AppSubURL = "/mottainai"
	}
	dir := t.TempDir()
	// The fixtures (task creation) use the client with the sub path.
	if err := helpers.StartServer(dir); err != nil {
		t.Fatal(err)
	}
	base := helpers.Config.GetWeb().AppURL

	get := func(p string) int {
		req, _ := http.NewRequest(http.MethodGet, base+p, nil)
		req.Header.Set("Authorization", "token "+helpers.Tokens[0].Key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := get("/mottainai/api/v1/stats"); code != 200 {
		t.Fatalf("API under the sub path: %d", code)
	}
	if code := get("/api/v1/stats"); code != 404 {
		t.Fatalf("API without the sub path must be 404, got %d", code)
	}

	// Client (user token) and agent use web.url as prefix.
	tid := helpers.Tasks[0]
	c, _ := helpers.NewClient()
	if _, err := c.GetTask(tid); err != nil {
		t.Fatalf("client under the sub path: %v", err)
	}
	agent, err := helpers.NewAgentClient()
	if err != nil {
		t.Fatal(err)
	}
	agent.Doc(tid)
	file := path.Join(dir, "artefact.txt")
	if err := os.WriteFile(file, []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := agent.UploadArtefactRetry(file, "/", 3); err != nil {
		t.Fatalf("agent upload under the sub path: %v", err)
	}

	// Static files of the artefacts under the sub path.
	key := helpers.TaskArtefactsDir(tid)
	if code := get("/mottainai/artefact/" + key + "/artefact.txt"); code != 200 {
		t.Fatalf("artefact under the sub path: %d", code)
	}
	if code := get("/artefact/" + key + "/artefact.txt"); code != 404 {
		t.Fatalf("artefact without the sub path must be 404, got %d", code)
	}
}
