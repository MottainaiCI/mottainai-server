/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package user

import "testing"

func TestNewUserFromMap(t *testing.T) {

	U := NewUserFromMap(map[string]interface{}{"name": "waiting", "password": "none"})

	if U.Name != "waiting" {
		t.Error("Invalid username", U.Name)
	}
	if U.Password != "none" {
		t.Error("Invalid password", U.Password)
	}

}

func TestPasswordSalt(t *testing.T) {
	U2 := NewUserFromMap(map[string]interface{}{"name": "test", "password": "test2"})
	if U2.Password != "test2" {
		t.Error("Password was not read", U2.Password)
	}

	err := U2.SaltPassword()
	if U2.Password == "test2" || err != nil {
		t.Error("Password was not salted", U2.Password, err)
	}

	ok, newHash := U2.VerifyPassword("test2")
	if !ok {
		t.Error("Password Not verified", ok, newHash)
	}
}

func TestIdentities(t *testing.T) {
	u := NewUserFromMap(map[string]interface{}{"name": "test", "password": "test2"})
	u.AddIdentity("github", &Identity{ID: "foo"})
	if u.Identities["github"].ID != "foo" {
		t.Fatal("Identity not added", u.Identities)
	}
	// Round trip with the keys used by the database.
	u.AddIdentity("github", &Identity{ID: "42", Provider: "github", Login: "octo", AvatarURL: "a"})
	m := u.ToMap()
	ids, ok := m["identities"].(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected identities %T", m["identities"])
	}
	gh := ids["github"].(map[string]interface{})
	if gh["identity_id"] != "42" || gh["login"] != "octo" {
		t.Fatalf("unexpected stored identity %v", gh)
	}
	// The database returns generic maps.
	u2 := NewUserFromMap(map[string]interface{}{"name": "test",
		"identities": map[string]interface{}{"github": map[string]interface{}(gh)}})
	if u2.Identities["github"] != (Identity{ID: "42", Provider: "github", Login: "octo", AvatarURL: "a"}) {
		t.Fatalf("identity not restored: %+v", u2.Identities)
	}

	u.RemoveIdentity("github")

	if _, ok := u.Identities["github"]; ok {
		t.Fatal("Identity still present")
	}
	u.RemoveIdentity("github")
}
