/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"testing"

	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestProjectAccess checks through the API that the members of an
// organization and the collaborators (associated to a project without
// being members) see and act only on their projects.
func TestProjectAccess(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	aliceID, alice := newUser(t, "alice")
	_, bob := newUser(t, "bob")
	_, dave := newUser(t, "dave")
	m := orgmanager.NewManager(helpers.DB.Driver)
	if _, err := m.CreateOrganization(orgmanager.Actor{ID: aliceID}, "acme", ""); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"ci", "web"} {
		if code := callBody(t, "POST", "/api/v1/orgs/acme/projects", alice, "application/json", `{"name":"`+p+`"}`); code != 200 && code != 201 {
			t.Fatalf("project %s: %d", p, code)
		}
	}
	// bob member of the organization and of ci, dave only of ci.
	callBody(t, "PUT", "/api/v1/orgs/acme/members", alice, "application/json", `{"user":"bob","role":"member"}`)
	for _, u := range []string{"bob", "dave"} {
		if code := callBody(t, "PUT", "/api/v1/orgs/acme/projects/ci/members", alice, "application/json",
			`{"user":"`+u+`","role":"member"}`); code != 200 {
			t.Fatalf("project member %s: %d", u, code)
		}
	}

	for name, tok := range map[string]string{"bob": bob, "dave": dave} {
		var projects []project.Project
		if code := call(t, "GET", "/api/v1/orgs/acme/projects", tok, &projects); code != 200 ||
			len(projects) != 1 || projects[0].Name != "ci" {
			t.Fatalf("%s: projects %d %+v", name, code, projects)
		}
		if code := call(t, "GET", "/api/v1/orgs/acme/projects/web", tok, nil); code != 404 {
			t.Fatalf("%s sees web: %d", name, code)
		}
		if code := call(t, "GET", "/api/v1/orgs/acme/projects/ci", tok, nil); code != 200 {
			t.Fatalf("%s doesn't see ci: %d", name, code)
		}
		if code := call(t, "GET", "/api/v1/orgs/acme/projects/ci/tasks", tok, nil); code != 200 {
			t.Fatalf("%s: tasks of ci %d", name, code)
		}
		if code := callBody(t, "PUT", "/api/v1/orgs/acme/projects/ci", tok, "application/json", `{"description":"x"}`); code != 403 {
			t.Fatalf("%s administers ci: %d", name, code)
		}
		var orgs struct {
			Items []struct {
				Name     string   `json:"name"`
				Role     string   `json:"role"`
				Members  []string `json:"members"`
				Projects []string `json:"projects"`
			} `json:"items"`
		}
		if code := call(t, "GET", "/api/v1/orgs", tok, &orgs); code != 200 || len(orgs.Items) != 1 || orgs.Items[0].Name != "acme" {
			t.Fatalf("%s: organizations %d %+v", name, code, orgs)
		}
		if name == "dave" && (orgs.Items[0].Role != "collaborator" || len(orgs.Items[0].Members) != 0 || len(orgs.Items[0].Projects) != 1) {
			t.Fatalf("collaborator view: %+v", orgs.Items[0])
		}
	}
}
