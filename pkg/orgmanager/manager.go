/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package orgmanager contains the business logic for organizations and
// their projects. HTTP handlers only translate requests and errors.
package orgmanager

import (
	"errors"
	"fmt"
	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	"sort"
	"time"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	webhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("permission denied")
	ErrConflict  = errors.New("already exists")
	ErrInvalid   = errors.New("invalid request")
)

func wrap(kind error, format string, args ...interface{}) error {
	return fmt.Errorf("%w: %s", kind, fmt.Sprintf(format, args...))
}

// Actor is the user that executes an operation. SysAdmin is true only
// for the superadmins: the manager profile doesn't give global rights,
// a manager administers only the organizations where it's manager.
type Actor struct {
	ID       string
	SysAdmin bool

	// Scope of the API token of the request: with ScopeOrg the actor
	// acts only on the resources of the organization, with ScopeProject
	// only on the resources of the project.
	ScopeOrg     string
	ScopeProject string
}

// WithScope returns the actor bound to an organization (and project).
// A scoped actor never has the superadmin profile.
func (a Actor) WithScope(orgID, projectID string) Actor {
	if orgID == "" {
		return a
	}
	a.ScopeOrg, a.ScopeProject = orgID, projectID
	a.SysAdmin = false
	return a
}

// IsScoped returns true if the actor is bound to an organization.
func (a Actor) IsScoped() bool { return a.ScopeOrg != "" }

// InOrg returns true if the actor could see the organization.
func (a Actor) InOrg(orgID string) bool {
	return a.ScopeOrg == "" || a.ScopeOrg == orgID
}

// InScope returns true if the resource of the organization (and of the
// project, empty for the resources of the organization) is inside the
// scope of the actor.
func (a Actor) InScope(orgID, projectID string) bool {
	if a.ScopeOrg == "" {
		return true
	}
	if a.ScopeOrg != orgID {
		return false
	}
	return a.ScopeProject == "" || a.ScopeProject == projectID
}

// CanManageOrgScope returns true if the scope permits to administer the
// organization (no scope or the scope of the whole organization).
func (a Actor) CanManageOrgScope(orgID string) bool {
	return a.ScopeOrg == "" || (a.ScopeOrg == orgID && a.ScopeProject == "")
}

func NewActor(u *user.User) Actor {
	if u == nil {
		return Actor{}
	}
	return Actor{ID: u.ID, SysAdmin: u.IsAdmin()}
}

// Store is the subset of the database driver used by the Manager.
// Every database.DatabaseDriver implements it.
type Store interface {
	GetUser(docID string) (user.User, error)
	GetUserByName(name string) (user.User, error)
	UpdateUser(docID string, t map[string]interface{}) error
	GetSecret(docID string) (secret.Secret, error)
	GetWebHook(docID string) (webhook.WebHook, error)

	InsertOrganization(o *organization.Organization) (string, error)
	UpdateOrganization(docID string, t map[string]interface{}) error
	DeleteOrganization(docID string) error
	GetOrganizationByName(name string) (organization.Organization, error)
	AllOrganizations() []organization.Organization

	InsertProject(p *project.Project) (string, error)
	UpdateProject(docID string, t map[string]interface{}) error
	DeleteProject(docID string) error
	GetProjectByName(orgID, name string) (project.Project, error)
	GetProjectsByOrg(orgID string) ([]project.Project, error)

	GetOrganization(docID string) (organization.Organization, error)
	GetProject(docID string) (project.Project, error)

	GetResourceACL(kind acl.Kind, resource string) (*acl.ResourceACL, error)
	UpsertResourceACL(a *acl.ResourceACL) error
	DeleteResourceACL(kind acl.Kind, resource string) error
	GetResourceACLsByOrg(orgID string) ([]acl.ResourceACL, error)

	// Agent tokens and nodes
	AgentStore

	// Generic documents: namespaces, aliases, storages, schedulers.
	dbcommon.DocumentStore
}

var _ Store = database.DatabaseDriver(nil)

type Manager struct {
	Driver Store
}

func NewManager(driver Store) *Manager {
	return &Manager{Driver: driver}
}

func now() string { return time.Now().UTC().Format(setting.Timeformat) }

// ---------------------------------------------------------------------
// Organizations
// ---------------------------------------------------------------------

func (m *Manager) GetOrganization(name string) (*organization.Organization, error) {
	org, err := m.Driver.GetOrganizationByName(name)
	if err != nil || org.ID == "" {
		return nil, wrap(ErrNotFound, "organization %s", name)
	}
	return &org, nil
}

// CreateOrganization creates an organization: every signed in user can
// create one. The user becomes manager of the organization (and gets
// the manager profile) and the project "default" is created.
func (m *Manager) CreateOrganization(a Actor, name, description string) (*organization.Organization, error) {
	if a.ID == "" || a.IsScoped() {
		return nil, ErrForbidden
	}
	if err := organization.ValidateName(name); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	if _, err := m.GetOrganization(name); err == nil {
		return nil, wrap(ErrConflict, "organization %s", name)
	}

	org := &organization.Organization{
		Name:        name,
		Description: description,
		Projects:    []string{},
		Members:     []string{},
		Managers:    []string{a.ID},
	}
	id, err := m.Driver.InsertOrganization(org)
	if err != nil {
		return nil, err
	}
	org.ID = id

	p, err := m.CreateProject(a, name, ProjectSpec{
		Name:        project.DefaultName,
		Description: "Default project of the organization " + name,
	})
	if err != nil {
		// Rollback to avoid organizations without the default project
		m.Driver.DeleteOrganization(id)
		return nil, err
	}
	org.AddProject(p.ID)

	if err := m.syncManagerProfile(a.ID); err != nil {
		return nil, err
	}
	return org, nil
}

// syncManagerProfile updates the manager profile of the user: an user is
// a manager while it's manager of at least one organization. The
// superadmin flag isn't touched.
func (m *Manager) syncManagerProfile(uid string) error {
	u, err := m.Driver.GetUser(uid)
	if err != nil {
		return wrap(ErrNotFound, "user %s", uid)
	}
	manager := false
	for _, o := range m.Driver.AllOrganizations() {
		if o.IsManager(uid) {
			manager = true
			break
		}
	}
	if manager == u.IsManager() {
		return nil
	}
	value := "no"
	if manager {
		value = "yes"
	}
	return m.Driver.UpdateUser(uid, map[string]interface{}{"is_manager": value})
}

// VisibleOrganizations returns the organizations where the user is a
// member (all for system admins).
func (m *Manager) VisibleOrganizations(a Actor) []organization.Organization {
	ans := []organization.Organization{}
	for _, o := range m.Driver.AllOrganizations() {
		if a.InOrg(o.ID) && (a.SysAdmin || m.isOrgUser(&o, a.ID)) {
			ans = append(ans, o)
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Name < ans[j].Name })
	return ans
}

func (m *Manager) ShowOrganization(a Actor, name string) (*organization.Organization, error) {
	org, err := m.GetOrganization(name)
	if err != nil {
		return nil, err
	}
	if !a.InOrg(org.ID) || (!a.SysAdmin && !m.isOrgUser(org, a.ID)) {
		return nil, ErrForbidden
	}
	if !a.SysAdmin && !org.IsMember(a.ID) {
		// Collaborator of a project: only the public information and
		// the projects where he's associated.
		return m.collaboratorView(org, a), nil
	}
	return org, nil
}

func (m *Manager) saveOrganization(org *organization.Organization) error {
	return m.Driver.UpdateOrganization(org.ID, map[string]interface{}{
		"name":        org.Name,
		"description": org.Description,
		"projects":    org.Projects,
		"members":     org.Members,
		"managers":    org.Managers,
		// Backends of the namespaces (superadmins).
		"namespace_backends":        org.NamespaceBackends,
		"namespace_backend_default": org.NamespaceBackendDefault,
	})
}

// SetOrganizationRole set the role ("manager", "member" or "" to remove
// the user) of an user (id or name). Only the managers of the organization (and the
// superadmins) can manage the roles; the organization keeps at least one
// manager. The manager profile of the user is updated.
func (m *Manager) SetOrganizationRole(a Actor, orgName, uid, role string) (*organization.Organization, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	if uid == "" {
		return nil, wrap(ErrInvalid, "missing user")
	}
	if !a.CanManageOrgScope(org.ID) || (!a.SysAdmin && !org.IsManager(a.ID)) {
		return nil, ErrForbidden
	}
	// The user is the id or the name.
	u, err := m.lookupUser(uid)
	if err != nil {
		return nil, err
	}
	uid = u.ID

	newRole := organization.RoleNone
	if role != "" && role != "none" {
		if newRole, err = organization.NewRole(role); err != nil {
			return nil, wrap(ErrInvalid, "%s", err.Error())
		}
	}

	org.SetRole(uid, newRole)
	if len(org.Managers) == 0 {
		return nil, wrap(ErrInvalid, "an organization requires at least one manager")
	}

	if err := m.saveOrganization(org); err != nil {
		return nil, err
	}
	if newRole == organization.RoleNone {
		// The user leaves the projects of the organization.
		if err := m.removeProjectRoles(org, uid); err != nil {
			return nil, err
		}
	}
	return org, m.syncManagerProfile(uid)
}

// removeProjectRoles removes the user from the projects of the
// organization (roles and ownership): an user removed from the
// organization loses the access to all its projects.
func (m *Manager) removeProjectRoles(org *organization.Organization, uid string) error {
	projects, err := m.Driver.GetProjectsByOrg(org.ID)
	if err != nil {
		return err
	}
	for i := range projects {
		p := &projects[i]
		if !p.IsAssociated(uid) {
			continue
		}
		if err := p.SetRole(uid, ""); err != nil {
			return err
		}
		// The creator gets write access as owner: removed too.
		if p.Owner == uid {
			p.Owner = ""
		}
		if err := m.saveProject(p); err != nil {
			return err
		}
	}
	return nil
}

// DeleteOrganization removes an organization. Only the default project
// could be present: it's removed with the organization.
func (m *Manager) DeleteOrganization(a Actor, name string) error {
	org, err := m.GetOrganization(name)
	if err != nil {
		return err
	}
	if !a.CanManageOrgScope(org.ID) || (!a.SysAdmin && !org.IsManager(a.ID)) {
		return ErrForbidden
	}
	projects, err := m.Driver.GetProjectsByOrg(org.ID)
	if err != nil {
		return err
	}
	var defaultProject *project.Project
	others := 0
	for i := range projects {
		if projects[i].Name == project.DefaultName {
			defaultProject = &projects[i]
		} else {
			others++
		}
	}
	if others > 0 {
		return wrap(ErrConflict, "organization %s has %d projects", name, others)
	}
	if defaultProject != nil {
		if err := m.Driver.DeleteProject(defaultProject.ID); err != nil {
			return err
		}
	}
	if err := m.Driver.DeleteOrganization(org.ID); err != nil {
		return err
	}
	for _, uid := range org.Managers {
		if err := m.syncManagerProfile(uid); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Projects
// ---------------------------------------------------------------------

func (m *Manager) getProject(org *organization.Organization, name string) (*project.Project, error) {
	p, err := m.Driver.GetProjectByName(org.ID, name)
	if err != nil || p.ID == "" {
		return nil, wrap(ErrNotFound, "project %s/%s", org.Name, name)
	}
	return &p, nil
}

func (m *Manager) resolve(a Actor, orgName, name string, need project.Permission) (*organization.Organization, *project.Project, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, nil, err
	}
	p, err := m.getProject(org, name)
	if err != nil {
		return nil, nil, err
	}
	if !a.InScope(org.ID, p.ID) {
		return nil, nil, wrap(ErrNotFound, "project %s/%s", orgName, name)
	}
	if p.PermissionFor(a.ID, org, a.SysAdmin) < need {
		// Hide private projects to who can't read them
		if p.PermissionFor(a.ID, org, a.SysAdmin) == project.PermNone {
			return nil, nil, wrap(ErrNotFound, "project %s/%s", orgName, name)
		}
		return nil, nil, ErrForbidden
	}
	return org, p, nil
}

type ProjectSpec struct {
	Name        string `json:"name" form:"name"`
	Description string `json:"description" form:"description"`
	Visibility  string `json:"visibility" form:"visibility"`
}

// CreateProject creates a project inside the organization. Every member
// of the organization can create projects and becomes admin of them.
func (m *Manager) CreateProject(a Actor, orgName string, spec ProjectSpec) (*project.Project, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	if !a.CanManageOrgScope(org.ID) || (!a.SysAdmin && !org.IsMember(a.ID)) {
		return nil, ErrForbidden
	}
	if _, err := m.getProject(org, spec.Name); err == nil {
		return nil, wrap(ErrConflict, "project %s/%s", orgName, spec.Name)
	}

	p := project.NewProject(spec.Name, org.ID, a.ID)
	// The creator administers the project (role removable like the
	// other admins).
	if !a.SysAdmin {
		p.Admins = append(p.Admins, a.ID)
	}
	p.Description = spec.Description
	if spec.Visibility != "" {
		p.Visibility = spec.Visibility
	}
	p.CreatedTime = now()
	p.UpdatedTime = p.CreatedTime
	if err := p.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}

	id, err := m.Driver.InsertProject(p)
	if err != nil {
		return nil, err
	}
	p.ID = id

	org.AddProject(id)
	if err := m.saveOrganization(org); err != nil {
		// Rollback to avoid orphan projects
		m.Driver.DeleteProject(id)
		return nil, err
	}
	return p, nil
}

// VisibleProjects returns the projects of the organization readable by
// the user.
func (m *Manager) VisibleProjects(a Actor, orgName string) ([]project.Project, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	projects, err := m.Driver.GetProjectsByOrg(org.ID)
	if err != nil {
		return nil, err
	}
	ans := []project.Project{}
	for _, p := range projects {
		if a.InScope(org.ID, p.ID) && p.PermissionFor(a.ID, org, a.SysAdmin) >= project.PermRead {
			ans = append(ans, p)
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Name < ans[j].Name })
	return ans, nil
}

func (m *Manager) ShowProject(a Actor, orgName, name string) (*project.Project, error) {
	_, p, err := m.resolve(a, orgName, name, project.PermRead)
	return p, err
}

func (m *Manager) saveProject(p *project.Project) error {
	p.UpdatedTime = now()
	return m.Driver.UpdateProject(p.ID, p.ToMap())
}

func (m *Manager) UpdateProject(a Actor, orgName, name string, spec ProjectSpec) (*project.Project, error) {
	_, p, err := m.resolve(a, orgName, name, project.PermAdmin)
	if err != nil {
		return nil, err
	}
	if spec.Description != "" {
		p.Description = spec.Description
	}
	if spec.Visibility != "" {
		p.Visibility = spec.Visibility
	}
	if err := p.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	return p, m.saveProject(p)
}

// SetProjectRole sets the role of an user (id or name) in the project
// (admins of the project). The user could be outside the organization:
// he sees and acts only on the projects where he's associated.
func (m *Manager) SetProjectRole(a Actor, orgName, name, uid, role string) (*project.Project, error) {
	_, p, err := m.resolve(a, orgName, name, project.PermAdmin)
	if err != nil {
		return nil, err
	}
	// The user is the id or the name.
	u, err := m.lookupUser(uid)
	if err != nil {
		return nil, err
	}
	if err := p.SetRole(u.ID, role); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	return p, m.saveProject(p)
}

// LinkResource links/unlinks a resource (namespace, storage, secret,
// webhook) to the project. The resource must exist.
func (m *Manager) LinkResource(a Actor, orgName, name, kind, id string, link bool) (*project.Project, error) {
	_, p, err := m.resolve(a, orgName, name, project.PermWrite)
	if err != nil {
		return nil, err
	}

	if link {
		if err := m.checkResource(a, kind, id); err != nil {
			return nil, err
		}
		err = p.LinkResource(kind, id)
		if err == nil {
			// The resource becomes administered by the organization.
			if berr := m.bindToProject(a, p, kind, id); berr != nil {
				return nil, berr
			}
		}
	} else {
		err = p.UnlinkResource(kind, id)
	}
	if err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	return p, m.saveProject(p)
}

func (m *Manager) checkResource(a Actor, kind, id string) error {
	var owner string
	switch kind {
	case project.ResourceNamespace, project.ResourceStorage:
		// Namespaces and storages always belong to a project: they
		// are created inside it.
		return wrap(ErrInvalid, "the %ss are created inside the project", kind)
	case project.ResourceSecret:
		s, err := m.Driver.GetSecret(id)
		if err != nil {
			return wrap(ErrNotFound, "secret %s", id)
		}
		owner = s.OwnerId
	case project.ResourceWebhook:
		w, err := m.Driver.GetWebHook(id)
		if err != nil {
			return wrap(ErrNotFound, "webhook %s", id)
		}
		owner = w.OwnerId
	default:
		return wrap(ErrInvalid, "invalid resource kind %s", kind)
	}
	// Only the owner of the resource can share it with a project.
	if !a.SysAdmin && owner != a.ID {
		return ErrForbidden
	}
	return nil
}

// DeleteProject removes a project. The default project is removed only
// with its organization.
func (m *Manager) DeleteProject(a Actor, orgName, name string) error {
	org, p, err := m.resolve(a, orgName, name, project.PermAdmin)
	if err != nil {
		return err
	}
	if p.Name == project.DefaultName {
		return wrap(ErrInvalid, "the project %s is removed only with the organization", project.DefaultName)
	}
	if err := m.Driver.DeleteProject(p.ID); err != nil {
		return err
	}
	org.RemoveProject(p.ID)
	return m.saveOrganization(org)
}

// audit records an event of the trail (errors ignored: the trail never
// blocks the operations).
func (m *Manager) audit(e *audit.Event) {
	if e.UserID != "" && e.UserName == "" {
		if u, err := m.Driver.GetUser(e.UserID); err == nil {
			e.UserName = u.Name
		}
	}
	_ = audit.Record(m.Driver, e)
}

// Audit records an event of the trail (used by the API modules).
func (m *Manager) Audit(e *audit.Event) { m.audit(e) }
