/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

func callBody(t *testing.T, method, path, tok, contentType, body string) int {
	t.Helper()
	req, err := http.NewRequest(method, helpers.Config.GetWeb().AppURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "token "+tok)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// TestUserNames checks that the names of the users are unique in the
// platform and that the users are associated to the resources by name.
func TestUserNames(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	db := helpers.DB
	admin := helpers.Tokens[0].Key
	aliceID, alice := newUser(t, "alice")
	bobID, _ := newUser(t, "bob")

	// Duplicated names: refused by the check and by the unique index.
	if _, err := db.Driver.InsertAndSaltUser(&user.User{Name: "bob", Email: "x@example.org", Password: "p"}); err == nil {
		t.Fatal("duplicated name accepted")
	}
	if _, err := db.Driver.CreateUser((&user.User{Name: "bob", Email: "y@example.org", Password: "p"}).ToMap()); err == nil {
		t.Fatal("the unique index accepted a duplicated name")
	}
	// Rename to a used name: conflict.
	form := url.Values{"name": {"bob"}}.Encode()
	if code := callBody(t, "PUT", "/api/v1/users/"+aliceID, admin, "application/x-www-form-urlencoded", form); code != 409 {
		t.Fatalf("rename to a used name: %d", code)
	}
	if u, _ := db.Driver.GetUser(aliceID); u.Name != "alice" {
		t.Fatalf("alice renamed: %+v", u)
	}

	// Association by name.
	m := orgmanager.NewManager(db.Driver)
	if _, err := m.CreateOrganization(orgmanager.Actor{ID: aliceID}, "names", ""); err != nil {
		t.Fatal(err)
	}
	if code := callBody(t, "PUT", "/api/v1/orgs/names/members", alice, "application/json", `{"user":"bob","role":"member"}`); code != 200 {
		t.Fatalf("member by name: %d", code)
	}
	if code := callBody(t, "PUT", "/api/v1/orgs/names/projects/default/members", alice, "application/json", `{"user_id":"bob","role":"admin"}`); code != 200 {
		t.Fatalf("project member by name: %d", code)
	}
	if code := callBody(t, "PUT", "/api/v1/orgs/names/members", alice, "application/json", `{"user":"ghost","role":"member"}`); code != 404 {
		t.Fatalf("unknown user: %d", code)
	}
	org, _ := m.GetOrganization("names")
	p, _ := m.ShowProject(orgmanager.Actor{ID: aliceID}, "names", "default")
	if !org.IsMember(bobID) || !p.IsAdmin(bobID) {
		t.Fatalf("bob not associated by name: %+v %+v", org, p)
	}
	// Autocomplete: case insensitive prefix on the database.
	var users []map[string]string
	if code := call(t, "GET", "/api/v1/suggest/users?q=AL&limit=5", admin, &users); code != 200 ||
		len(users) != 1 || users[0]["name"] != "alice" {
		t.Fatalf("suggest users: %d %v", code, users)
	}
	if code := call(t, "GET", "/api/v1/suggest/users?q=lice", admin, &users); code != 200 || len(users) != 0 {
		t.Fatalf("suggest users (not a prefix): %d %v", code, users)
	}
	if code := call(t, "GET", "/api/v1/suggest/users?q=.*", admin, &users); code != 200 || len(users) != 0 {
		t.Fatalf("suggest users (regex): %d %v", code, users)
	}
	var orgs []map[string]string
	if code := call(t, "GET", "/api/v1/suggest/orgs?q=Nam", alice, &orgs); code != 200 ||
		len(orgs) != 1 || orgs[0]["name"] != "names" || orgs[0]["role"] != "manager" {
		t.Fatalf("suggest orgs: %d %v", code, orgs)
	}

	// Injection attempt in the name: just an unknown user.
	if code := callBody(t, "PUT", "/api/v1/orgs/names/members", alice, "application/json", `{"user":"x\" || true || \"","role":"member"}`); code != 404 {
		t.Fatalf("crafted name: %d", code)
	}
}
