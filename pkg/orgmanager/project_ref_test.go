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

func TestResolveProject(t *testing.T) {
	m, _, u := newManager(t)
	alice := Actor{ID: u["alice"]}
	bob := Actor{ID: u["bob"]}
	carol := Actor{ID: u["carol"]}

	m.CreateOrganization(alice, "acme", "")
	m.SetOrganizationRole(alice, "acme", u["bob"], "member")
	m.SetOrganizationRole(alice, "acme", u["carol"], "member")
	p, err := m.CreateProject(bob, "acme", ProjectSpec{Name: "ci"})
	if err != nil {
		t.Fatal(err)
	}
	// carol is a user of the organization but isn't associated to the
	// project: she doesn't see it.
	if _, err := m.ResolveProject(carol, "acme/ci", project.PermRead); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	if _, err := m.SetProjectRole(alice, "acme", "ci", u["carol"], "member"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpdateProject(alice, "acme", "ci", ProjectSpec{Visibility: project.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetProjectRole(alice, "acme", "ci", u["carol"], ""); err != nil {
		t.Fatal(err)
	}

	for _, ref := range []string{"acme/ci", p.ID} {
		got, err := m.ResolveProject(bob, ref, project.PermWrite)
		if err != nil || got.ID != p.ID {
			t.Fatalf("%s: %v %v", ref, got, err)
		}
		// carol can read (public) but not write
		if _, err := m.ResolveProject(carol, ref, project.PermWrite); !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s: expected forbidden, got %v", ref, err)
		}
		if _, err := m.ResolveProject(carol, ref, project.PermRead); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.ResolveProject(Actor{ID: "x"}, "acme/ci", project.PermWrite); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := m.ResolveProject(bob, "acme/none", project.PermRead); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	// Projects listed: the manager sees all the projects of the
	// organization, the users only the associated ones.
	if got := m.AssociatedProjectIDs(alice); len(got) != 2 {
		t.Fatalf("alice (manager) must see default and ci: %v", got)
	}
	if got := m.AssociatedProjectIDs(bob); len(got) != 1 || got[0] != p.ID {
		t.Fatalf("bob must see only ci: %v", got)
	}
	if got := m.AssociatedProjectIDs(carol); len(got) != 0 {
		t.Fatalf("carol must not see projects: %v", got)
	}

	if m.ProjectPermissionByID(alice, p.ID) != project.PermAdmin || m.ProjectPermissionByID(alice, "") != project.PermNone {
		t.Fatal("unexpected permissions")
	}
}
