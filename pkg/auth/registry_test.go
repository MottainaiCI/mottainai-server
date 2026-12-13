/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	ldap "github.com/go-ldap/ldap/v3"
)

// memUsers is an in-memory UserStore.
type memUsers struct {
	users map[string]user.User
	seq   int
}

func newMemUsers() *memUsers { return &memUsers{users: map[string]user.User{}} }

func (m *memUsers) add(name, password string) string {
	m.seq++
	id := fmt.Sprintf("u%d", m.seq)
	m.users[id] = user.User{ID: id, Name: name, Email: name + "@example.org", Password: password}
	return id
}

func (m *memUsers) SignIn(name, password string) (user.User, error) {
	for _, u := range m.users {
		if u.Name == name && u.Password != "" && u.Password == password {
			return u, nil
		}
	}
	return user.User{}, errors.New("wrong")
}
func (m *memUsers) GetUser(id string) (user.User, error) {
	if u, ok := m.users[id]; ok {
		return u, nil
	}
	return user.User{}, errors.New("not found")
}
func (m *memUsers) find(f func(user.User) bool) (user.User, error) {
	for _, u := range m.users {
		if f(u) {
			return u, nil
		}
	}
	return user.User{}, errors.New("not found")
}
func (m *memUsers) GetUserByName(n string) (user.User, error) {
	return m.find(func(u user.User) bool { return u.Name == n })
}
func (m *memUsers) GetUserByEmail(e string) (user.User, error) {
	return m.find(func(u user.User) bool { return u.Email == e })
}
func (m *memUsers) GetUserByIdentity(t, id string) (user.User, error) {
	return m.find(func(u user.User) bool { return u.Identities[t].ID == id })
}
func (m *memUsers) InsertUser(u *user.User) (string, error) {
	m.seq++
	u.ID = fmt.Sprintf("u%d", m.seq)
	m.users[u.ID] = *u
	return u.ID, nil
}
func (m *memUsers) UpdateUser(id string, t map[string]interface{}) error {
	u := m.users[id]
	if ids, ok := t["identities"].(map[string]interface{}); ok {
		u.Identities = map[string]user.Identity{}
		for k, v := range ids {
			switch i := v.(type) {
			case user.Identity:
				u.Identities[k] = i
			case map[string]interface{}:
				u.Identities[k] = user.Identity{ID: fmt.Sprint(i["identity_id"]), Provider: fmt.Sprint(i["provider"])}
			}
		}
	}
	m.users[id] = u
	return nil
}

// fakeLDAP is a LDAP server with an user.
type fakeLDAP struct {
	dn, password string
	bound        string
}

func (f *fakeLDAP) Bind(u, p string) error {
	if u == "cn=svc,dc=example" && p == "svcpass" {
		f.bound = u
		return nil
	}
	if u == f.dn && p == f.password {
		f.bound = u
		return nil
	}
	return ldap.NewError(ldap.LDAPResultInvalidCredentials, errors.New("invalid"))
}

func (f *fakeLDAP) Search(r *ldap.SearchRequest) (*ldap.SearchResult, error) {
	if f.bound != "cn=svc,dc=example" {
		return nil, errors.New("not bound")
	}
	if r.Filter != "(uid=jdoe)" {
		return &ldap.SearchResult{}, nil
	}
	e := ldap.NewEntry(f.dn, map[string][]string{"uid": {"jdoe"}, "mail": {"jdoe@corp.example"}, "cn": {"John Doe"}})
	return &ldap.SearchResult{Entries: []*ldap.Entry{e}}, nil
}

func (f *fakeLDAP) Close() error { return nil }

func TestRegistry(t *testing.T) {
	users := newMemUsers()
	aliceID := users.add("alice", "secret")

	r := NewRegistry(users)
	local := setting.AuthProviderConfig{Name: "local", Type: setting.AuthProviderLocal}
	if err := r.Add(local, NewLocalProvider(local, users)); err != nil {
		t.Fatal(err)
	}
	ldapCfg := setting.AuthProviderConfig{Name: "corp", Type: setting.AuthProviderLDAP, AutoCreate: true,
		LDAP: setting.LDAPConfig{URL: "ldap://x", BaseDN: "dc=example",
			BindDN: "cn=svc,dc=example", BindPassword: "svcpass"}}
	lp := NewLDAPProvider(ldapCfg)
	fake := &fakeLDAP{dn: "uid=jdoe,dc=example", password: "ldappass"}
	lp.Dial = func(setting.LDAPConfig) (LDAPConn, error) { return fake, nil }
	if err := r.Add(ldapCfg, lp); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(local, NewLocalProvider(local, users)); err == nil {
		t.Fatal("expected error for a duplicated provider")
	}

	ctx := context.Background()
	u, err := r.PasswordLogin(ctx, "", "alice", "secret")
	if err != nil || u.ID != aliceID {
		t.Fatalf("local login: %+v %v", u, err)
	}
	if _, err := r.PasswordLogin(ctx, "", "alice", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected invalid credentials, got %v", err)
	}
	if _, err := r.PasswordLogin(ctx, "", "jdoe", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("empty passwords are never accepted")
	}

	// LDAP: the user is created at the first login and found after.
	u, err = r.PasswordLogin(ctx, "corp", "jdoe", "ldappass")
	if err != nil || u.Name != "jdoe" || u.Email != "jdoe@corp.example" || u.Password != "" {
		t.Fatalf("ldap login: %+v %v", u, err)
	}
	u2, err := r.PasswordLogin(ctx, "", "jdoe", "ldappass")
	if err != nil || u2.ID != u.ID {
		t.Fatalf("second ldap login: %+v %v", u2, err)
	}
	if _, err := r.PasswordLogin(ctx, "corp", "jdoe", "bad"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected invalid credentials, got %v", err)
	}
	if _, err := r.PasswordLogin(ctx, "unknown", "jdoe", "ldappass"); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("expected unknown provider, got %v", err)
	}

	// Without auto_create the identity must be linked.
	ldapCfg.AutoCreate = false
	r.configs["corp"] = ldapCfg
	fake.dn = "uid=other,dc=example"
	fake.bound = ""
	if _, err := r.ResolveUser(&Identity{Provider: "corp", ID: "uid=other,dc=example", Username: "other"}); !errors.Is(err, ErrNotLinked) {
		t.Fatalf("expected not linked, got %v", err)
	}

	// Link by email.
	ldapCfg.LinkByEmail = true
	r.configs["corp"] = ldapCfg
	u3, err := r.ResolveUser(&Identity{Provider: "corp", ID: "uid=alice,dc=example", Username: "alice2",
		Email: "alice@example.org"})
	if err != nil || u3.ID != aliceID {
		t.Fatalf("link by email: %+v %v", u3, err)
	}
	// An identity is linked to only one user.
	bob := users.users[users.add("bob", "x")]
	if err := r.Link(&bob, &Identity{Provider: "corp", ID: "uid=alice,dc=example"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if len(r.Providers()) != 2 || !r.HasLocalProvider() {
		t.Fatalf("unexpected providers %+v", r.Providers())
	}
}
