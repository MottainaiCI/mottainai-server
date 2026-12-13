/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package project

import (
	"testing"

	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
)

func TestPermissions(t *testing.T) {
	org := &organization.Organization{ID: "o1", Name: "acme"}
	org.SetRole("manager", organization.RoleManager)
	org.SetRole("omember", organization.RoleMember)

	p := NewProject("ci", "o1", "creator")
	p.ID = "p1"
	p.SetRole("padmin", "admin")
	p.SetRole("pmember", "member")
	p.SetRole("collaborator", "member")

	cases := []struct {
		uid string
		vis string
		exp Permission
	}{
		{"manager", VisibilityPrivate, PermAdmin},
		{"padmin", VisibilityPrivate, PermAdmin},
		{"pmember", VisibilityPrivate, PermWrite},
		{"creator", VisibilityPrivate, PermWrite},
		// Users of the organization not associated to the project
		{"omember", VisibilityPrivate, PermNone},
		{"stranger", VisibilityPrivate, PermNone},
		// Associated to the project without being a member of the
		// organization.
		{"collaborator", VisibilityPrivate, PermWrite},
		{"omember", VisibilityPublic, PermRead},
		{"stranger", VisibilityPublic, PermRead},
		{"", VisibilityPublic, PermRead},
	}

	for _, c := range cases {
		p.Visibility = c.vis
		if got := p.PermissionFor(c.uid, org, false); got != c.exp {
			t.Errorf("%s/%s: expected %s got %s", c.uid, c.vis, c.exp, got)
		}
	}

	p.Visibility = "internal"
	if err := p.Validate(); err == nil {
		t.Error("internal visibility isn't supported anymore")
	}

	if p.PermissionFor("stranger", org, true) != PermAdmin {
		t.Error("system admin must be project admin")
	}
}

func TestMapRoundTrip(t *testing.T) {
	p := NewProject("ci", "o1", "u1")
	p.LinkResource(ResourceNamespace, "ns1")
	m := p.ToMap()
	if _, ok := m["id"]; ok {
		t.Fatal("id must not be stored")
	}
	m["ID"] = "p1"
	p2 := NewFromMap(m)
	if p2.ID != "p1" || p2.OrgID != "o1" || len(p2.Namespaces) != 1 {
		t.Fatalf("unexpected %+v", p2)
	}
	if err := p2.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := p2.LinkResource("foo", "x"); err == nil {
		t.Fatal("expected error on invalid resource kind")
	}
}
