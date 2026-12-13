/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package acl

import (
	"errors"
	"testing"

	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
)

type fakeStore struct {
	acls     map[string]*ResourceACL
	orgs     map[string]organization.Organization
	projects map[string]project.Project
}

func (f *fakeStore) GetResourceACL(kind Kind, resource string) (*ResourceACL, error) {
	return f.acls[DocID(kind, resource)], nil
}
func (f *fakeStore) GetOrganization(id string) (organization.Organization, error) {
	o, ok := f.orgs[id]
	if !ok {
		return o, errors.New("not found")
	}
	return o, nil
}
func (f *fakeStore) GetProject(id string) (project.Project, error) {
	p, ok := f.projects[id]
	if !ok {
		return p, errors.New("not found")
	}
	return p, nil
}

func TestEvaluator(t *testing.T) {
	org := organization.Organization{ID: "o1", Name: "acme"}
	org.SetRole("orgadmin", organization.RoleManager)
	org.SetRole("member", organization.RoleMember)
	org.SetRole("dev", organization.RoleMember)
	other := organization.Organization{ID: "o2", Name: "other"}
	other.SetRole("partner", organization.RoleMember)

	p := project.Project{ID: "p1", OrgID: "o1", Members: []string{"dev"}, Visibility: project.VisibilityPublic}

	store := &fakeStore{
		acls:     map[string]*ResourceACL{},
		orgs:     map[string]organization.Organization{"o1": org, "o2": other},
		projects: map[string]project.Project{"p1": p},
	}
	e := NewEvaluator(store)
	ns := Resource{Kind: KindNamespace, ID: "repo"}
	st := Resource{Kind: KindStorage, ID: "s1"}

	check := func(uid string, res Resource, want Perm) {
		t.Helper()
		got, err := e.PermissionFor(Subject{UserID: uid}, res)
		if err != nil || got != want {
			t.Fatalf("%s on %s/%s: got %s want %s (%v)", uid, res.Kind, res.ID, got, want, err)
		}
	}

	// Legacy behaviour
	check("anyone", ns, PermRead)
	check("", ns, PermNone)
	check("anyone", st, PermNone)
	check("owner", Resource{Kind: KindStorage, ID: "s1", IsOwner: true}, PermAdmin)
	if p, _ := e.PermissionFor(Subject{SysAdmin: true}, st); p != PermAdmin {
		t.Fatal("sysadmin must be admin")
	}

	// Private namespace with entries
	a := New(KindNamespace, "repo", "o1")
	a.Entries = []Entry{
		{Subject: SubjectProject, ID: "p1", Perm: "write"},
		{Subject: SubjectOrg, ID: "o2", Perm: "read"},
		{Subject: SubjectUser, ID: "bob", Perm: "admin"},
	}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	store.acls[a.ID] = a

	check("anyone", ns, PermNone)
	check("member", ns, PermNone)
	check("orgadmin", ns, PermAdmin)
	check("dev", ns, PermWrite)
	check("partner", ns, PermRead)
	check("bob", ns, PermAdmin)

	a.Visibility = VisibilityInternal
	check("member", ns, PermRead)
	check("anyone", ns, PermNone)
	a.Visibility = VisibilityPublic
	check("anyone", ns, PermRead)
	check("", ns, PermNone)

	// Validation
	a.Entries = append(a.Entries, Entry{Subject: SubjectUser, ID: "bob", Perm: "read"})
	if a.Validate() == nil {
		t.Fatal("expected duplicated entry error")
	}
	if _, err := ParseEntry("user:bob"); err == nil {
		t.Fatal("expected parse error")
	}
	if en, err := ParseEntry("project:p1:rw"); err != nil || en.ID != "p1" {
		t.Fatalf("unexpected %v %v", en, err)
	}
	m := a.ToMap()
	back := NewFromMap(m)
	if back.Resource != "repo" || len(back.Entries) != 4 {
		t.Fatalf("round trip %+v", back)
	}
}
