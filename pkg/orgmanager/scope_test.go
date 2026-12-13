/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"testing"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
)

func TestActorScope(t *testing.T) {
	m, u, store := setupAcme(t)
	alice := Actor{ID: u["alice"], SysAdmin: true}
	if _, err := m.CreateProject(alice, "acme", ProjectSpec{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	ci, _ := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "ci",
		Scope: namespace.ScopeProject, Name: "repo"}, store)
	web, _ := m.CreateNamespace(alice, NamespaceSpec{Organization: "acme", Project: "web",
		Scope: namespace.ScopeProject, Name: "repo"}, store)
	org, _ := m.GetOrganization("acme")
	ciP, _ := m.Driver.GetProjectByName(org.ID, "ci")

	// A token of the project ci: no superadmin profile, only ci.
	scoped := alice.WithScope(org.ID, ciP.ID)
	if scoped.SysAdmin {
		t.Fatal("a scoped actor isn't a superadmin")
	}
	nci, _ := m.getNamespace(ci.ID)
	nweb, _ := m.getNamespace(web.ID)
	if m.NamespacePermission(scoped, nci) != acl.PermAdmin || m.NamespacePermission(scoped, nweb) != acl.PermNone {
		t.Fatal("unexpected namespace permissions of the scoped actor")
	}
	list, _ := m.VisibleProjects(scoped, "acme")
	if len(list) != 1 || list[0].Name != "ci" {
		t.Fatalf("unexpected projects %+v", list)
	}
	if _, err := m.CreateOrganization(scoped, "other", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a scoped actor can't create organizations: %v", err)
	}
	if _, err := m.CreateProject(scoped, "acme", ProjectSpec{Name: "x"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a project actor can't create projects: %v", err)
	}
	if _, err := m.ListAgentTokens(scoped, "acme"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a project actor can't manage the agents: %v", err)
	}

	// A token of the organization: all its projects.
	orgScoped := Actor{ID: u["alice"]}.WithScope(org.ID, "")
	if m.NamespacePermission(orgScoped, nweb) != acl.PermAdmin {
		t.Fatal("the organization token reaches all the projects")
	}
	if _, err := m.ShowOrganization(orgScoped, "acme"); err != nil {
		t.Fatal(err)
	}
}
