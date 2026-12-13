/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"testing"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
)

func TestSecretACL(t *testing.T) {
	m, store, u := newManager(t)
	alice := Actor{ID: u["alice"]} // org manager
	bob := Actor{ID: u["bob"]}     // org member, project member, secret owner
	carol := Actor{ID: u["carol"]} // org member
	dave := Actor{ID: u["dave"]}   // external

	if _, err := m.CreateOrganization(alice, "acme", ""); err != nil {
		t.Fatal(err)
	}
	m.SetOrganizationRole(alice, "acme", u["bob"], "member")
	m.SetOrganizationRole(alice, "acme", u["carol"], "member")
	p, err := m.CreateProject(bob, "acme", ProjectSpec{Name: "ci"})
	if err != nil {
		t.Fatal(err)
	}
	secID := store.addSecret(secret.Secret{Name: "token", OwnerId: u["bob"]})

	perm := func(a Actor, k acl.Kind, id string) acl.Perm {
		t.Helper()
		p, err := m.ResourcePermission(a, k, id)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	if perm(carol, acl.KindSecret, secID) != acl.PermNone || perm(bob, acl.KindSecret, secID) != acl.PermAdmin {
		t.Fatal("unexpected secret permissions without ACL")
	}

	// Namespaces and storages are created inside the projects.
	if _, err := m.LinkResource(bob, "acme", "ci", project.ResourceNamespace, "x", true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}

	// bob links the secret: the ACL is created and bound to acme.
	m.SetProjectRole(alice, "acme", "ci", u["carol"], "member")
	if _, err := m.LinkResource(bob, "acme", "ci", project.ResourceSecret, secID, true); err != nil {
		t.Fatal(err)
	}
	if perm(carol, acl.KindSecret, secID) != acl.PermRead || perm(alice, acl.KindSecret, secID) != acl.PermAdmin ||
		perm(dave, acl.KindSecret, secID) != acl.PermNone {
		t.Fatal("unexpected permissions of the linked secret")
	}

	// Users outside the organization are refused.
	if _, err := m.SetACL(alice, "secret", secID, ACLSpec{
		Entries: []acl.Entry{{Subject: acl.SubjectUser, ID: u["dave"], Perm: "r"}},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	a, err := m.SetACL(alice, "secret", secID, ACLSpec{
		Entries: []acl.Entry{{Subject: acl.SubjectProject, ID: p.ID, Perm: "write"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.Entries[0].Perm != "write" || perm(carol, acl.KindSecret, secID) != acl.PermWrite {
		t.Fatalf("unexpected acl %+v", a)
	}
	if _, err := m.ShowACL(carol, "secret", secID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	list, err := m.OrganizationACLs(alice, "acme")
	if err != nil || len(list) != 1 {
		t.Fatalf("unexpected org acls %v %v", list, err)
	}
	if _, err := m.OrganizationACLs(carol, "acme"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
}
