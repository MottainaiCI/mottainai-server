/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package organization

import "testing"

func TestNewOrgFromMap(t *testing.T) {
	U := NewOrganizationFromMap(map[string]interface{}{
		"managers": []interface{}{"mudler", "borg"},
		"projects": []string{"foo", "bar"},
		"members":  []string{"1", "2"},
		"name":     "42",
	})
	if U.Managers[0] != "mudler" || U.Managers[1] != "borg" ||
		U.Name != "42" || U.Projects[1] != "bar" || U.Members[1] != "2" {
		t.Fatal("Invalid org, mismatched data", U)
	}

	uu := NewOrganizationFromMap(U.ToMap())
	if uu.Managers[0] != "mudler" || uu.Name != "42" ||
		uu.Projects[0] != "foo" || uu.Members[0] != "1" {
		t.Fatal("Invalid org, mismatched data", uu)
	}
	if !uu.ContainsManager("mudler") || uu.ContainsManager("invalid") {
		t.Error("Invalid managers", uu)
	}
	if !uu.ContainsMember("2") || uu.ContainsMember("invalid") {
		t.Error("Invalid members", uu)
	}
}

func TestRoles(t *testing.T) {
	org := &Organization{Name: "acme"}
	if err := org.Validate(); err == nil {
		t.Error("an organization without managers must be invalid")
	}

	org.SetRole("m", RoleManager)
	org.SetRole("u", RoleMember)
	if err := org.Validate(); err != nil {
		t.Fatal(err)
	}
	if org.RoleOf("m") != RoleManager || !org.IsManager("m") || !org.IsMember("m") {
		t.Error("invalid manager role")
	}
	if org.RoleOf("u") != RoleMember || org.IsManager("u") || !org.IsMember("u") {
		t.Error("invalid member role")
	}
	if org.RoleOf("x") != RoleNone || org.RoleOf("") != RoleNone {
		t.Error("invalid role of an unknown user")
	}

	// Promotion replaces the previous role.
	org.SetRole("u", RoleManager)
	if org.ContainsMember("u") || !org.ContainsManager("u") {
		t.Error("promotion must replace the member role", org)
	}
	org.SetRole("u", RoleNone)
	if org.RoleOf("u") != RoleNone {
		t.Error("RoleNone must remove the user")
	}

	for in, want := range map[string]Role{"manager": RoleManager, "member": RoleMember, "user": RoleMember} {
		if r, err := NewRole(in); err != nil || r != want {
			t.Errorf("NewRole(%s) = %v, %v", in, r, err)
		}
	}
	for _, in := range []string{"owner", "admin", ""} {
		if _, err := NewRole(in); err == nil {
			t.Errorf("NewRole(%s) must fail", in)
		}
	}
}
