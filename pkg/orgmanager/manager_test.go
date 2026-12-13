/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"testing"

	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

func newManager(t *testing.T) (*Manager, *memStore, map[string]string) {
	store := newMemStore()
	users := map[string]string{}
	for _, n := range []string{"alice", "bob", "carol", "dave"} {
		users[n] = store.addUser(user.User{Name: n, Email: n + "@example.org"})
	}
	return NewManager(store), store, users
}

func TestOrganizationAndProjects(t *testing.T) {
	m, store, u := newManager(t)
	alice := Actor{ID: u["alice"]}
	bob := Actor{ID: u["bob"]}
	carol := Actor{ID: u["carol"]}
	dave := Actor{ID: u["dave"]}

	org, err := m.CreateOrganization(alice, "acme", "ACME Inc.")
	if err != nil {
		t.Fatal(err)
	}
	// The creator is manager of the organization and gets the manager
	// profile (not the superadmin one); the default project is created.
	if !org.IsManager(u["alice"]) {
		t.Fatal("the creator must be manager of the organization")
	}
	if a, _ := store.GetUser(u["alice"]); !a.IsManager() || a.IsAdmin() {
		t.Fatalf("alice must have the manager profile only: %+v", a)
	}
	def, err := m.ShowProject(alice, "acme", project.DefaultName)
	if err != nil || def.OrgID != org.ID || !org.HasProject(def.ID) {
		t.Fatalf("default project not created: %+v %v", def, err)
	}
	if err := m.DeleteProject(alice, "acme", project.DefaultName); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the default project must not be removed: %v", err)
	}
	if _, err := m.CreateOrganization(bob, "acme", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := m.CreateOrganization(bob, "Bad Name", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}

	// bob is not a member
	if _, err := m.CreateProject(bob, "acme", ProjectSpec{Name: "ci"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := m.SetOrganizationRole(bob, "acme", u["bob"], "manager"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	if _, err := m.SetOrganizationRole(alice, "acme", u["bob"], "member"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetOrganizationRole(alice, "acme", u["carol"], "member"); err != nil {
		t.Fatal(err)
	}
	// owner/admin roles don't exist anymore
	if _, err := m.SetOrganizationRole(alice, "acme", u["bob"], "owner"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	// The last manager can't be removed
	if _, err := m.SetOrganizationRole(alice, "acme", u["alice"], ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}

	p, err := m.CreateProject(bob, "acme", ProjectSpec{Name: "ci", Description: "CI"})
	if err != nil {
		t.Fatal(err)
	}
	if p.OrgID != org.ID || p.Visibility != project.VisibilityPrivate {
		t.Fatalf("unexpected project %+v", p)
	}

	o, _ := m.ShowOrganization(alice, "acme")
	if !o.HasProject(p.ID) {
		t.Fatal("project not linked to the organization")
	}

	// carol is an user of the org but isn't associated to the project
	if _, err := m.ShowProject(carol, "acme", "ci"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	if _, err := m.UpdateProject(alice, "acme", "ci", ProjectSpec{Visibility: "internal"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("internal visibility must be refused: %v", err)
	}
	if _, err := m.UpdateProject(alice, "acme", "ci", ProjectSpec{Visibility: project.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ShowProject(carol, "acme", "ci"); err != nil {
		t.Fatal(err)
	}
	// read only for carol
	if _, err := m.UpdateProject(carol, "acme", "ci", ProjectSpec{Description: "x"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := m.UpdateProject(alice, "acme", "ci", ProjectSpec{Visibility: project.VisibilityPrivate}); err != nil {
		t.Fatal(err)
	}
	list, err := m.VisibleProjects(dave, "acme")
	if err != nil || len(list) != 0 {
		t.Fatalf("dave must not see projects: %v %v", list, err)
	}

	// Resources: only the owner of the secret can link it.
	sid := store.addSecret(secret.Secret{Name: "token", OwnerId: u["bob"]})
	if _, err := m.SetProjectRole(alice, "acme", "ci", u["carol"], "member"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.LinkResource(carol, "acme", "ci", project.ResourceSecret, sid, true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	p, err = m.LinkResource(bob, "acme", "ci", project.ResourceSecret, sid, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Secrets) != 1 {
		t.Fatalf("secret not linked: %+v", p)
	}

	// The organization can't be removed while it has projects
	if err := m.DeleteOrganization(alice, "acme"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	// A member of the project can't remove it (bob, the creator, is
	// admin of the project).
	if err := m.DeleteProject(carol, "acme", "ci"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if err := m.DeleteProject(alice, "acme", "ci"); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteOrganization(alice, "acme"); err != nil {
		t.Fatal(err)
	}
	if got := m.VisibleOrganizations(Actor{ID: "x", SysAdmin: true}); len(got) != 0 {
		t.Fatalf("expected no organizations, got %v", got)
	}
	// alice doesn't manage organizations anymore
	if a, _ := store.GetUser(u["alice"]); a.IsManager() {
		t.Fatal("alice must lose the manager profile")
	}
}

func TestManagerProfile(t *testing.T) {
	m, store, u := newManager(t)
	alice := Actor{ID: u["alice"]}
	bob := Actor{ID: u["bob"]}

	if _, err := m.CreateOrganization(alice, "acme", ""); err != nil {
		t.Fatal(err)
	}
	// A member can't promote users.
	m.SetOrganizationRole(alice, "acme", u["bob"], "member")
	if _, err := m.SetOrganizationRole(bob, "acme", u["carol"], "manager"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if b, _ := store.GetUser(u["bob"]); b.IsManager() {
		t.Fatal("a member must not have the manager profile")
	}

	// The manager promotes bob: bob gets the manager profile and can
	// promote other users.
	if _, err := m.SetOrganizationRole(alice, "acme", u["bob"], "manager"); err != nil {
		t.Fatal(err)
	}
	if b, _ := store.GetUser(u["bob"]); !b.IsManager() || b.IsAdmin() {
		t.Fatalf("bob must be manager only: %+v", b)
	}
	if _, err := m.SetOrganizationRole(bob, "acme", u["carol"], "manager"); err != nil {
		t.Fatal(err)
	}
	// A manager administers all the projects of its organization...
	if _, err := m.ShowProject(Actor{ID: u["carol"]}, "acme", project.DefaultName); err != nil {
		t.Fatal(err)
	}
	// ...but has no rights on the other organizations.
	if _, err := m.CreateOrganization(Actor{ID: u["dave"]}, "other", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ShowOrganization(bob, "other"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := m.SetOrganizationRole(bob, "other", u["bob"], "manager"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	// Demoted to member: bob loses the manager profile.
	if _, err := m.SetOrganizationRole(alice, "acme", u["bob"], "member"); err != nil {
		t.Fatal(err)
	}
	if b, _ := store.GetUser(u["bob"]); b.IsManager() {
		t.Fatal("bob must lose the manager profile")
	}

	// NewActor: only the superadmin has global rights.
	if NewActor(&user.User{ID: "m", Manager: "yes"}).SysAdmin {
		t.Fatal("a manager must not be superadmin")
	}
	if !NewActor(&user.User{ID: "a", Admin: "yes"}).SysAdmin {
		t.Fatal("the superadmin must have global rights")
	}
}
