/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"sort"
	"testing"

	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

func names(p *PageResult[user.User]) []string {
	if p == nil {
		return nil
	}
	l := p.Items
	ans := []string{}
	for _, u := range l {
		ans = append(ans, u.Name)
	}
	sort.Strings(ans)
	return ans
}

func TestUserVisibility(t *testing.T) {
	// alice manager of acme (bob, carol members); dave outside.
	m, u, _ := setupAcme(t)
	store := m.Driver.(*memStore)
	root := store.addUser(user.User{Name: "root", Admin: "yes"})
	eve := store.addUser(user.User{Name: "eve"})
	// dave manages another organization with eve.
	if _, err := m.CreateOrganization(Actor{ID: u["dave"]}, "other", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetOrganizationRole(Actor{ID: u["dave"]}, "other", eve, "member"); err != nil {
		t.Fatal(err)
	}
	all := func() []user.User {
		l := []user.User{}
		for _, id := range []string{u["alice"], u["bob"], u["carol"], u["dave"], root, eve} {
			x, _ := store.GetUser(id)
			l = append(l, x)
		}
		return l
	}

	// Superadmin: all the users.
	if l, err := m.ListUsers(Actor{ID: root, SysAdmin: true}, ListOptions{}, all); err != nil || len(l.Items) != 6 {
		t.Fatalf("superadmin: %v %v", names(l), err)
	}
	// Manager: only the members of acme, never the superadmin.
	l, err := m.ListUsers(Actor{ID: u["alice"]}, ListOptions{}, all)
	if err != nil || len(l.Items) != 3 || names(l)[0] != "alice" || names(l)[1] != "bob" || names(l)[2] != "carol" {
		t.Fatalf("manager of acme: %v %v", names(l), err)
	}
	for _, x := range l.Items {
		if x.Password != "" {
			t.Fatal("password not removed")
		}
	}
	if m.CanSeeUser(Actor{ID: u["alice"]}, root) || m.CanSeeUser(Actor{ID: u["alice"]}, eve) || !m.CanSeeUser(Actor{ID: u["alice"]}, u["bob"]) {
		t.Fatal("unexpected visibility of the manager of acme")
	}
	if l, err := m.ListUsers(Actor{ID: u["dave"]}, ListOptions{}, all); err != nil || len(l.Items) != 2 {
		t.Fatalf("manager of other: %v %v", names(l), err)
	}
	// A scoped token of the manager sees only the organization of the
	// scope.
	acme, _ := m.GetOrganization("acme")
	if m.CanSeeUser(Actor{ID: u["dave"]}.WithScope(acme.ID, ""), eve) {
		t.Fatal("scoped token of another organization")
	}
	// Normal users: no list, only themselves.
	if _, err := m.ListUsers(Actor{ID: u["bob"]}, ListOptions{}, all); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member can list the users: %v", err)
	}
	if !m.CanSeeUser(Actor{ID: u["bob"]}, u["bob"]) || m.CanSeeUser(Actor{ID: u["bob"]}, u["carol"]) {
		t.Fatal("unexpected visibility of a member")
	}
	// The members see the managers of their organizations.
	if !m.CanSeeUser(Actor{ID: u["bob"]}, u["alice"]) || m.CanSeeUser(Actor{ID: u["bob"]}, u["dave"]) {
		t.Fatal("a member must see only the managers of his organizations")
	}
	refs, err := m.OrganizationManagers(Actor{ID: u["bob"]}, "acme")
	if err != nil || len(refs) != 1 || refs[0].ID != u["alice"] {
		t.Fatalf("managers of acme: %v %v", refs, err)
	}
	if _, err := m.OrganizationManagers(Actor{ID: eve}, "acme"); err == nil {
		t.Fatal("a non member can see the managers")
	}

	// Community mode: the managers see the directory of all the users
	// (only id and name outside their organizations), with pagination
	// and search.
	l, err = m.ListUsers(Actor{ID: u["alice"]}, ListOptions{Community: true}, all)
	if err != nil || len(l.Items) != 6 || l.Total != 6 {
		t.Fatalf("community directory: %v %v", names(l), err)
	}
	for _, x := range l.Items {
		if x.ID == root && (x.Email != "" || x.Admin != "") {
			t.Fatal("directory entry with private fields")
		}
	}
	l, err = m.ListUsers(Actor{ID: u["alice"]}, ListOptions{Community: true, Page: 2, PageSize: 4}, all)
	if err != nil || len(l.Items) != 2 || l.Total != 6 || l.Page != 2 {
		t.Fatalf("community directory page 2: %v %v", l, err)
	}
	l, err = m.ListUsers(Actor{ID: u["alice"]}, ListOptions{Community: true, Search: "EV"}, all)
	if err != nil || len(l.Items) != 1 || l.Items[0].ID != eve {
		t.Fatalf("community directory search: %v %v", names(l), err)
	}
	// The directory isn't available to the members and to the scoped
	// tokens.
	if _, err := m.ListUsers(Actor{ID: u["bob"]}, ListOptions{Community: true}, all); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member lists the directory: %v", err)
	}
	if l, err := m.ListUsers(Actor{ID: u["alice"]}.WithScope(acme.ID, ""), ListOptions{Community: true}, all); err != nil || len(l.Items) != 3 {
		t.Fatalf("scoped directory: %v %v", names(l), err)
	}
	// The manager adds an user of the directory to his organization.
	if _, err := m.SetOrganizationRole(Actor{ID: u["alice"]}, "acme", eve, "member"); err != nil {
		t.Fatal(err)
	}
	if m.CanSeeUser(Actor{}, u["bob"]) {
		t.Fatal("anonymous visibility")
	}
}

func TestListOrganizationsDirectory(t *testing.T) {
	m, u, _ := setupAcme(t)
	if _, err := m.CreateOrganization(Actor{ID: u["dave"]}, "other", "secret org"); err != nil {
		t.Fatal(err)
	}
	// Without community mode: only the organizations of the user.
	p, err := m.ListOrganizations(Actor{ID: u["bob"]}, ListOptions{Directory: true})
	if err != nil || p.Total != 1 || p.Items[0].Name != "acme" || p.Items[0].Role != "member" {
		t.Fatalf("visible organizations: %+v %v", p, err)
	}
	// Community mode: all the organizations, without the information of
	// the organizations where the user isn't a member.
	p, err = m.ListOrganizations(Actor{ID: u["bob"]}, ListOptions{Directory: true, Community: true})
	if err != nil || p.Total != 2 {
		t.Fatalf("directory: %+v %v", p, err)
	}
	for _, o := range p.Items {
		if o.Name == "other" && (o.Role != "" || len(o.Managers) != 0 || len(o.Projects) != 0 || o.Description != "secret org") {
			t.Fatalf("directory entry with private fields: %+v", o)
		}
	}
	p, err = m.ListOrganizations(Actor{ID: u["bob"]}, ListOptions{Directory: true, Community: true, Search: "oth", PageSize: 1})
	if err != nil || p.Total != 1 || len(p.Items) != 1 || p.Items[0].Name != "other" {
		t.Fatalf("directory search: %+v %v", p, err)
	}
	// The directory doesn't give access to the organization.
	if _, err := m.ShowOrganization(Actor{ID: u["bob"]}, "other"); err == nil {
		t.Fatal("a directory entry gives access to the organization")
	}
	if _, err := m.ListOrganizations(Actor{}, ListOptions{Directory: true, Community: true}); !errors.Is(err, ErrForbidden) {
		t.Fatal("anonymous directory")
	}
}

func TestRolesByName(t *testing.T) {
	m, u, _ := setupAcme(t)
	alice := Actor{ID: u["alice"]}
	if org, err := m.SetOrganizationRole(alice, "acme", "dave", "member"); err != nil || !org.IsMember(u["dave"]) {
		t.Fatalf("organization role by name: %v", err)
	}
	if p, err := m.SetProjectRole(alice, "acme", "ci", "dave", "admin"); err != nil || !p.IsAdmin(u["dave"]) {
		t.Fatalf("project role by name: %v", err)
	}
	if _, err := m.SetOrganizationRole(alice, "acme", "ghost", "member"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	if _, err := m.SetOrganizationRole(alice, "acme", "dave", ""); err != nil {
		t.Fatalf("removal by name: %v", err)
	}
}

func TestSuggest(t *testing.T) {
	m, u, _ := setupAcme(t)
	store := m.Driver.(*memStore)
	store.addUser(user.User{Name: "Barbara", Email: "barbara@example.org"})
	all := func() []user.User {
		l := []user.User{}
		for _, x := range store.users {
			l = append(l, x)
		}
		return l
	}
	alice, bob, dave := Actor{ID: u["alice"]}, Actor{ID: u["bob"]}, Actor{ID: u["dave"]}

	// Manager: prefix (case insensitive) of the users of his
	// organizations; in community mode the directory (no email outside).
	l, err := m.SuggestUsers(alice, SuggestOptions{Query: "B"}, all)
	if err != nil || len(l) != 1 || l[0].Name != "bob" || l[0].Email == "" {
		t.Fatalf("manager suggestions: %+v %v", l, err)
	}
	l, err = m.SuggestUsers(alice, SuggestOptions{Query: "b", Community: true}, all)
	if err != nil || len(l) != 2 || l[0].Name != "Barbara" || l[0].Email != "" || l[1].Name != "bob" {
		t.Fatalf("community suggestions: %+v %v", l, err)
	}
	// Prefix, not substring.
	if l, _ := m.SuggestUsers(alice, SuggestOptions{Query: "ob", Community: true}, all); len(l) != 0 {
		t.Fatalf("substring matched: %+v", l)
	}
	if l, _ := m.SuggestUsers(alice, SuggestOptions{Query: "", Community: true, Limit: 2}, all); len(l) != 2 {
		t.Fatalf("limit: %+v", l)
	}
	// Member: only the managers of his organizations (and himself).
	if l, _ := m.SuggestUsers(bob, SuggestOptions{Query: "", Community: true}, all); len(l) != 2 {
		t.Fatalf("member suggestions: %+v", l)
	}
	if _, err := m.SuggestUsers(Actor{}, SuggestOptions{}, all); !errors.Is(err, ErrForbidden) {
		t.Fatal("anonymous suggestions")
	}

	// Organizations.
	if _, err := m.CreateOrganization(dave, "acme-labs", ""); err != nil {
		t.Fatal(err)
	}
	if l, _ := m.SuggestOrganizations(bob, SuggestOptions{Query: "AC"}); len(l) != 1 || l[0].Name != "acme" || l[0].Role != "member" {
		t.Fatalf("organizations of bob: %+v", l)
	}
	if l, _ := m.SuggestOrganizations(bob, SuggestOptions{Query: "ac", Directory: true}); len(l) != 1 {
		t.Fatalf("directory without community: %+v", l)
	}
	if l, _ := m.SuggestOrganizations(bob, SuggestOptions{Query: "ac", Directory: true, Community: true}); len(l) != 2 || l[1].Role != "" {
		t.Fatalf("directory: %+v", l)
	}
}
