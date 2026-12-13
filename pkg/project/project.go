/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package project defines a Project: the unit that groups CI resources
// (namespaces, storages, secrets, webhooks) and that is always owned
// by an Organization.
package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
)

// Default name of the project created with every organization.
const DefaultName = "default"

const (
	// Only the users associated to the project (and the managers of the
	// organization) see the project and its tasks.
	VisibilityPrivate = "private"
	// Every logged user can read the project and its tasks.
	VisibilityPublic = "public"
)

// Permission describes what an user can do over a project.
type Permission int

const (
	PermNone Permission = iota
	PermRead
	PermWrite
	PermAdmin
)

func (p Permission) String() string {
	switch p {
	case PermRead:
		return "read"
	case PermWrite:
		return "write"
	case PermAdmin:
		return "admin"
	}
	return "none"
}

type Project struct {
	ID          string `json:"id" form:"id"`
	Name        string `json:"name" form:"name"`
	Description string `json:"description,omitempty" form:"description"`
	// Organization that owns the project. Mandatory.
	OrgID      string `json:"organization_id" form:"organization_id"`
	Visibility string `json:"visibility" form:"visibility"`

	// User that created the project
	Owner string `json:"owner_id" form:"owner_id"`
	// Users associated to the project. The managers of the organization
	// are always administrators of all the projects of the organization.
	Admins  []string `json:"admins" form:"admins"`
	Members []string `json:"members" form:"members"`

	// Resources linked to the project.
	Namespaces []string `json:"namespaces" form:"namespaces"`
	Storages   []string `json:"storages" form:"storages"`
	Secrets    []string `json:"secrets" form:"secrets"`
	Webhooks   []string `json:"webhooks" form:"webhooks"`

	CreatedTime string `json:"created_time,omitempty" form:"created_time"`
	UpdatedTime string `json:"updated_time,omitempty" form:"updated_time"`
}

var projectNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{1,62}$`)

func NewProject(name, orgID, owner string) *Project {
	return &Project{
		Name:       name,
		OrgID:      orgID,
		Owner:      owner,
		Visibility: VisibilityPrivate,
		Admins:     []string{},
		Members:    []string{},
		Namespaces: []string{},
		Storages:   []string{},
		Secrets:    []string{},
		Webhooks:   []string{},
	}
}

func NewFromMap(m map[string]interface{}) Project {
	p := Project{}
	// The maps returned by the drivers are always JSON compatible.
	data, err := json.Marshal(m)
	if err == nil {
		json.Unmarshal(data, &p)
	}
	if p.ID == "" {
		for _, k := range []string{"ID", "_key", "_id"} {
			if s, ok := m[k].(string); ok && s != "" {
				p.ID = s
				break
			}
		}
	}
	p.normalize()
	return p
}

func NewFromJson(data []byte) (Project, error) {
	p := Project{}
	err := json.Unmarshal(data, &p)
	p.normalize()
	return p, err
}

func (p *Project) normalize() {
	if p.Visibility == "" {
		p.Visibility = VisibilityPrivate
	}
	for _, l := range []*[]string{&p.Admins, &p.Members, &p.Namespaces,
		&p.Storages, &p.Secrets, &p.Webhooks} {
		if *l == nil {
			*l = []string{}
		}
	}
}

// ToMap returns the map used to store the project. The id is excluded
// because it's managed by the driver.
func (p *Project) ToMap() map[string]interface{} {
	ans := map[string]interface{}{}
	data, _ := json.Marshal(p)
	json.Unmarshal(data, &ans)
	delete(ans, "id")
	return ans
}

// FullName returns <org>/<project>
func (p *Project) FullName(org *organization.Organization) string {
	if org == nil {
		return p.Name
	}
	return fmt.Sprintf("%s/%s", org.Name, p.Name)
}

func (p *Project) Validate() error {
	if !projectNameRegex.MatchString(p.Name) {
		return errors.New(
			"invalid project name: only lowercase alphanumeric chars, '-', '_' and '.' are admitted (2-63 chars)")
	}
	if p.OrgID == "" {
		return errors.New("a project must be owned by an organization")
	}
	switch p.Visibility {
	case VisibilityPrivate, VisibilityPublic:
	default:
		return fmt.Errorf("invalid visibility %s", p.Visibility)
	}
	return nil
}

func contains(l []string, s string) bool {
	for _, e := range l {
		if e == s {
			return true
		}
	}
	return false
}

func (p *Project) IsAdmin(uid string) bool  { return contains(p.Admins, uid) }
func (p *Project) IsMember(uid string) bool { return contains(p.Members, uid) }

// SetRole set the project role of an user: "admin", "member" or "" to
// remove the user from the project.
func (p *Project) SetRole(uid, role string) error {
	p.Admins = remove(p.Admins, uid)
	p.Members = remove(p.Members, uid)
	switch role {
	case "admin":
		p.Admins = append(p.Admins, uid)
	case "member", "write":
		p.Members = append(p.Members, uid)
	case "", "none":
	default:
		return fmt.Errorf("invalid project role %s", role)
	}
	return nil
}

// PermissionFor resolves the permission of an user over the project:
//   - superadmins, organization managers and project admins: admin
//   - project members (and the project owner): write
//   - everyone: read if the project is public
//
// The users of the organization that aren't associated to the project
// don't see it.
func (p *Project) PermissionFor(uid string, org *organization.Organization, sysAdmin bool) Permission {
	if sysAdmin {
		return PermAdmin
	}
	if org != nil && org.ID == p.OrgID && org.IsManager(uid) {
		return PermAdmin
	}
	// The roles of the project are valid also for the users that aren't
	// members of the organization (collaborators of the project).
	if uid != "" && p.IsAdmin(uid) {
		return PermAdmin
	}
	if uid != "" && (p.IsMember(uid) || p.Owner == uid) {
		return PermWrite
	}
	if p.Visibility == VisibilityPublic {
		return PermRead
	}
	return PermNone
}

// IsAssociated returns true if the user is associated to the project.
func (p *Project) IsAssociated(uid string) bool {
	return uid != "" && (p.IsAdmin(uid) || p.IsMember(uid) || p.Owner == uid)
}

// Resource kinds that could be linked to a project.
const (
	ResourceNamespace = "namespace"
	ResourceStorage   = "storage"
	ResourceSecret    = "secret"
	ResourceWebhook   = "webhook"
)

func (p *Project) resourceList(kind string) (*[]string, error) {
	switch kind {
	case ResourceNamespace:
		return &p.Namespaces, nil
	case ResourceStorage:
		return &p.Storages, nil
	case ResourceSecret:
		return &p.Secrets, nil
	case ResourceWebhook:
		return &p.Webhooks, nil
	}
	return nil, fmt.Errorf("invalid resource kind %s", kind)
}

func (p *Project) LinkResource(kind, id string) error {
	l, err := p.resourceList(kind)
	if err != nil {
		return err
	}
	if !contains(*l, id) {
		*l = append(*l, id)
	}
	return nil
}

func (p *Project) UnlinkResource(kind, id string) error {
	l, err := p.resourceList(kind)
	if err != nil {
		return err
	}
	*l = remove(*l, id)
	return nil
}

func remove(l []string, s string) []string {
	ans := []string{}
	for _, e := range l {
		if e != s {
			ans = append(ans, e)
		}
	}
	return ans
}
