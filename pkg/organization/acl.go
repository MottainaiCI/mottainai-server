/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package organization

import (
	"errors"
	"fmt"
	"regexp"
)

// Role of an user inside an organization. Roles are ordered: a manager
// has all the rights of a member.
type Role int

const (
	RoleNone Role = iota
	// RoleMember is a simple user of the organization.
	RoleMember
	// RoleManager administers the organization and its projects and can
	// promote other users to manager.
	RoleManager
)

func (r Role) String() string {
	switch r {
	case RoleMember:
		return "member"
	case RoleManager:
		return "manager"
	}
	return "none"
}

// NewRole parses a role: "manager", "member" (or its alias "user").
func NewRole(s string) (Role, error) {
	switch s {
	case "member", "user":
		return RoleMember, nil
	case "manager":
		return RoleManager, nil
	}
	return RoleNone, fmt.Errorf("invalid role %s (manager|member)", s)
}

var orgNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{1,62}$`)

func ValidateName(name string) error {
	if !orgNameRegex.MatchString(name) {
		return errors.New(
			"invalid name: only lowercase alphanumeric chars, '-', '_' and '.' are admitted (2-63 chars)")
	}
	return nil
}

// RoleOf returns the highest role of the user in the organization.
func (org *Organization) RoleOf(uid string) Role {
	switch {
	case uid == "":
		return RoleNone
	case org.ContainsManager(uid):
		return RoleManager
	case org.ContainsMember(uid):
		return RoleMember
	}
	return RoleNone
}

func (org *Organization) IsMember(uid string) bool  { return org.RoleOf(uid) >= RoleMember }
func (org *Organization) IsManager(uid string) bool { return org.RoleOf(uid) >= RoleManager }

// SetRole set the role of the user removing any previous role.
func (org *Organization) SetRole(uid string, r Role) {
	org.RemoveUser(uid)
	switch r {
	case RoleManager:
		org.AddManager(uid)
	case RoleMember:
		org.AddMember(uid)
	}
}

func (org *Organization) RemoveUser(uid string) {
	org.Managers = removeString(org.Managers, uid)
	org.Members = removeString(org.Members, uid)
}

func (org *Organization) HasProject(pid string) bool {
	for _, p := range org.Projects {
		if p == pid {
			return true
		}
	}
	return false
}

func (org *Organization) AddProject(pid string) {
	if !org.HasProject(pid) {
		org.Projects = append(org.Projects, pid)
	}
}

func (org *Organization) RemoveProject(pid string) {
	org.Projects = removeString(org.Projects, pid)
}

// Validate checks that the organization is consistent: a valid name and
// at least one manager.
func (org *Organization) Validate() error {
	if err := ValidateName(org.Name); err != nil {
		return err
	}
	if len(org.Managers) == 0 {
		return errors.New("an organization requires at least one manager")
	}
	return nil
}

func removeString(list []string, s string) []string {
	ans := []string{}
	for _, e := range list {
		if e != s {
			ans = append(ans, e)
		}
	}
	return ans
}
