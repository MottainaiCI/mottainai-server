/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"testing"

	project "github.com/MottainaiCI/mottainai-server/pkg/project"
)

func projectNames(l []project.Project) map[string]bool {
	ans := map[string]bool{}
	for _, p := range l {
		ans[p.Name] = true
	}
	return ans
}

// A member of the organization sees and acts only on the projects where
// he's associated (member: write, admin: admin).
func TestOrganizationMemberProjects(t *testing.T) {
	m, u, store := setupAcme(t)
	alice, bob, carol, dave := Actor{ID: u["alice"]}, Actor{ID: u["bob"]}, Actor{ID: u["carol"]}, Actor{ID: u["dave"]}
	if _, err := m.CreateProject(alice, "acme", ProjectSpec{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetProjectRole(alice, "acme", "web", "carol", "admin"); err != nil {
		t.Fatal(err)
	}

	// Visibility: only the associated projects (manager: all).
	if l, err := m.VisibleProjects(bob, "acme"); err != nil || len(l) != 1 || !projectNames(l)["ci"] {
		t.Fatalf("projects of bob: %+v %v", l, err)
	}
	if l, _ := m.VisibleProjects(carol, "acme"); len(l) != 1 || !projectNames(l)["web"] {
		t.Fatalf("projects of carol: %+v", l)
	}
	if l, _ := m.VisibleProjects(alice, "acme"); len(l) != 3 {
		t.Fatalf("projects of the manager: %+v", l)
	}
	if _, err := m.ShowProject(bob, "acme", "web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob sees web: %v", err)
	}
	if _, err := m.ShowProject(bob, "acme", "ci"); err != nil {
		t.Fatalf("bob doesn't see ci: %v", err)
	}
	ids := m.AssociatedProjectIDs(bob)
	if len(ids) != 1 {
		t.Fatalf("associated projects of bob (task lists): %v", ids)
	}

	// Member (write): creates tasks, launchers and runs the repositories,
	// can't administer the project.
	ci, _ := m.ShowProject(alice, "acme", "ci")
	if m.ProjectPermission(bob, ci) != project.PermWrite || m.canCreateTasks(bob, ci) != nil {
		t.Fatal("bob can't create tasks in ci")
	}
	if _, err := m.CreateLauncher(bob, "acme", LauncherSpec{Name: "l", Project: "ci", Type: "task",
		Task: tofuSpec().Workflows["build"].Task}); err != nil {
		t.Fatalf("bob creates a launcher: %v", err)
	}
	if _, err := m.CreateLauncher(bob, "acme", LauncherSpec{Name: "l2", Project: "web", Type: "task",
		Task: tofuSpec().Workflows["build"].Task}); err == nil {
		t.Fatal("bob creates a launcher in web")
	}
	if _, err := m.CreateRepository(alice, "acme", "ci", tofuSpec()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PrepareRepositoryRun(bob, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "network"}); err != nil {
		t.Fatalf("bob runs a workflow: %v", err)
	}
	desc := "x"
	if _, err := m.UpdateProject(bob, "acme", "ci", ProjectSpec{Description: desc}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob administers ci: %v", err)
	}
	if _, err := m.SetProjectRole(bob, "acme", "ci", "carol", "member"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob sets the roles: %v", err)
	}

	// Admin of the project: administers only his project.
	if _, err := m.UpdateProject(carol, "acme", "web", ProjectSpec{Description: desc}); err != nil {
		t.Fatalf("carol administers web: %v", err)
	}
	if _, err := m.SetProjectRole(carol, "acme", "web", "bob", "member"); err != nil {
		t.Fatalf("carol sets the roles of web: %v", err)
	}
	if _, err := m.CreateRepository(carol, "acme", "web", tofuSpec()); err != nil {
		t.Fatalf("carol creates a repository in web: %v", err)
	}
	if _, err := m.UpdateProject(carol, "acme", "ci", ProjectSpec{Description: desc}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("carol administers ci: %v", err)
	}
	if l, _ := m.VisibleProjects(bob, "acme"); len(l) != 2 {
		t.Fatalf("bob added to web: %+v", l)
	}

	// The members create projects and administer them.
	p, err := m.CreateProject(bob, "acme", ProjectSpec{Name: "bob-lab"})
	if err != nil {
		t.Fatal(err)
	}
	if m.ProjectPermission(bob, p) != project.PermAdmin {
		t.Fatalf("the creator of a project must be admin, got %v", m.ProjectPermission(bob, p))
	}
	if _, err := m.SetProjectRole(bob, "acme", "bob-lab", "carol", "member"); err != nil {
		t.Fatalf("the creator sets the roles: %v", err)
	}

	// A user outside the organization associated to a project
	// (collaborator): he sees and acts only on that project.
	if _, err := m.SetProjectRole(alice, "acme", "ci", "dave", "member"); err != nil {
		t.Fatalf("collaborator: %v", err)
	}
	if l, err := m.VisibleProjects(dave, "acme"); err != nil || len(l) != 1 || !projectNames(l)["ci"] {
		t.Fatalf("projects of the collaborator: %+v %v", l, err)
	}
	if _, err := m.ShowProject(dave, "acme", "web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the collaborator sees web: %v", err)
	}
	ci, _ = m.ShowProject(alice, "acme", "ci")
	if m.ProjectPermission(dave, ci) != project.PermWrite || len(m.AssociatedProjectIDs(dave)) != 1 {
		t.Fatal("the collaborator can't act on ci")
	}
	if _, err := m.CreateLauncher(dave, "acme", LauncherSpec{Name: "dave-l", Project: "ci", Type: "task",
		Task: tofuSpec().Workflows["build"].Task}); err != nil {
		t.Fatalf("the collaborator creates a launcher: %v", err)
	}
	if _, err := m.PrepareRepositoryRun(dave, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "network"}); err != nil {
		t.Fatalf("the collaborator runs a workflow: %v", err)
	}
	if _, err := m.CreateProject(dave, "acme", ProjectSpec{Name: "dave"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the collaborator creates projects: %v", err)
	}
	// The organization is visible with only the projects of the
	// collaborator (no members).
	orgs, err := m.ListOrganizations(dave, ListOptions{})
	if err != nil || orgs.Total != 1 || orgs.Items[0].Name != "acme" || orgs.Items[0].Role != RoleCollaborator ||
		len(orgs.Items[0].Members) != 0 || len(orgs.Items[0].Projects) != 1 || orgs.Items[0].Projects[0] != ci.ID {
		t.Fatalf("organizations of the collaborator: %+v %v", orgs, err)
	}
	o, err := m.ShowOrganization(dave, "acme")
	if err != nil || len(o.Members) != 0 || len(o.Projects) != 1 || len(o.Managers) != 1 {
		t.Fatalf("organization seen by the collaborator: %+v %v", o, err)
	}
	if _, err := m.ListUsers(dave, ListOptions{}, nil); !errors.Is(err, ErrForbidden) {
		t.Fatal("the collaborator lists the users")
	}
	// Removed from the project: no access.
	if _, err := m.SetProjectRole(alice, "acme", "ci", "dave", "none"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ShowOrganization(dave, "acme"); err == nil {
		t.Fatal("the former collaborator sees the organization")
	}
	if l, _ := m.VisibleProjects(dave, "acme"); len(l) != 0 {
		t.Fatalf("the former collaborator sees the projects: %+v", l)
	}

	// Removed from the organization: he leaves also its projects.
	if _, err := m.SetOrganizationRole(alice, "acme", "bob", ""); err != nil {
		t.Fatal(err)
	}
	ci, _ = m.ShowProject(alice, "acme", "ci")
	if m.ProjectPermission(bob, ci) != project.PermNone {
		t.Fatalf("removed member keeps %v on ci", m.ProjectPermission(bob, ci))
	}
	if _, err := m.ShowProject(bob, "acme", "ci"); err == nil {
		t.Fatal("removed member sees ci")
	}
	if len(m.AssociatedProjectIDs(bob)) != 0 {
		t.Fatal("removed member keeps the associated projects")
	}
	_ = store
}
