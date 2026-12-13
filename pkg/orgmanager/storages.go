/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"context"
	"errors"
	"strings"
	"time"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	layout "github.com/MottainaiCI/mottainai-server/pkg/layout"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	storage "github.com/MottainaiCI/mottainai-server/pkg/storage"
)

// StoragePermission returns the permission of the actor (user) on the
// storage:
//
//   - superadmins, the owner and the managers of the organization:
//     admin;
//   - project storages: administrators of the project admin, members
//     of the project write;
//   - the ACL entries (users and projects of the organization).
func (m *Manager) StoragePermission(a Actor, s *storage.Storage) acl.Perm {
	if a.IsScoped() {
		// Personal storages are outside of every organization.
		if s.OrgID == "" || !a.InScope(s.OrgID, s.ProjectID) {
			return acl.PermNone
		}
	}
	if a.SysAdmin || (a.ID != "" && s.Owner == a.ID) {
		return acl.PermAdmin
	}
	if a.ID == "" {
		return acl.PermNone
	}
	org := m.loadOrg(s.OrgID)
	if org != nil && org.IsManager(a.ID) {
		return acl.PermAdmin
	}
	ans := acl.PermNone
	if s.Scope == storage.ScopeProject {
		if p := m.loadProject(s.ProjectID); p != nil {
			switch pp := p.PermissionFor(a.ID, org, false); {
			case pp >= project.PermAdmin:
				return acl.PermAdmin
			case pp >= project.PermWrite:
				ans = acl.PermWrite
			}
		}
	}
	if len(s.ACL) > 0 && s.OrgID != "" {
		ans = maxPerm(ans, m.evaluator().Evaluate(acl.Subject{UserID: a.ID}, &acl.ResourceACL{
			Kind:       acl.KindStorage,
			Resource:   s.ID,
			OrgID:      s.OrgID,
			Visibility: acl.VisibilityPrivate,
			Entries:    s.ACL,
		}))
	}
	return ans
}

// TaskStorageAccess checks if a task could use the storage:
//
//   - storages reserved to the tasks of the owner (user and personal
//     scopes with owner_tasks_only): only the tasks of the owner;
//   - the project of the task must be allowed (project of the storage,
//     projects listed in the storage or every project of the
//     organization for the organization storages without restrictions)
//     or the owner of the task must have access with the ACL;
//   - when the ACL contains agent entries only the listed agent tokens
//     could download the storage.
func (m *Manager) TaskStorageAccess(s *storage.Storage, taskOwner, taskProjectID, agentTokenID string) error {
	if s.OwnerTasksOnly && taskOwner != s.Owner {
		return wrap(ErrForbidden, "the storage %s is reserved to the tasks of its owner", s.Path)
	}

	allowed := taskOwner != "" && taskOwner == s.Owner
	if !allowed && s.OrgID != "" {
		if p := m.loadProject(taskProjectID); p != nil && p.OrgID == s.OrgID &&
			s.AllowsProject(taskProjectID) {
			allowed = true
		}
	}
	if !allowed && s.OrgID != "" && taskOwner != "" {
		allowed = m.StoragePermission(Actor{ID: taskOwner}, s) >= acl.PermRead
	}
	if !allowed {
		return wrap(ErrForbidden, "the project of the task can't use the storage %s", s.Path)
	}

	agents := []string{}
	for _, e := range s.ACL {
		if e.Subject == acl.SubjectAgent {
			agents = append(agents, e.ID)
		}
	}
	if len(agents) > 0 && agentTokenID != "" {
		for _, id := range agents {
			if id == agentTokenID {
				return nil
			}
		}
		return wrap(ErrForbidden, "the agent isn't allowed to access the storage %s", s.Path)
	}
	return nil
}

func (m *Manager) getStorage(id string) (*storage.Storage, error) {
	s, err := dbstore.Get[storage.Storage](m.Driver, StoragesColl, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, wrap(ErrNotFound, "storage %s", id)
	}
	s.Normalize()
	return s, nil
}

func (m *Manager) storageByPath(p string) (*storage.Storage, error) {
	list, err := dbstore.Find[storage.Storage](m.Driver, StoragesColl,
		dbcommon.Filter{"path": p}, "")
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, wrap(ErrNotFound, "storage %s", p)
	}
	s := list[0]
	s.Normalize()
	return &s, nil
}

// storagePath translates a reference to the path of a storage.
//
//	<id>                                id of the storage
//	org/<org>/...  users/<u>/<n>        path
//	<n>                                 storage of the project of the context
//	~/<n>                               storage of the user of the context
//	                                    in the project of the context
//	~<u>/<n>                            storage of an user in the project
//	_org/<n>                            storage of the organization of the context
//	~~/<n>                              personal storage of the user
func (m *Manager) storagePath(ref string, rc RefContext) (string, error) {
	ref = strings.Trim(strings.TrimSpace(ref), "/")
	parts := strings.Split(ref, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", wrap(ErrInvalid, "invalid reference %q", ref)
		}
	}
	if parts[0] == layout.StorageOrgRoot || parts[0] == layout.UsersDir {
		return ref, nil
	}
	if len(parts) == 2 && parts[0] == "~~" {
		u := m.userName(rc.UserID)
		if u == "" {
			return "", wrap(ErrInvalid, "the reference %q requires an user", ref)
		}
		return layout.PersonalStorage(u, parts[1]), nil
	}
	org, proj, err := m.contextNames(rc)
	if err != nil {
		return "", err
	}
	switch {
	case len(parts) == 1:
		return layout.ProjectStorage(org, proj, parts[0]), nil
	case len(parts) == 2 && parts[0] == layout.StorageOrgDir:
		return layout.OrgStorage(org, parts[1]), nil
	case len(parts) == 2 && strings.HasPrefix(parts[0], "~"):
		u := strings.TrimPrefix(parts[0], "~")
		if u == "" {
			if u = m.userName(rc.UserID); u == "" {
				return "", wrap(ErrInvalid, "the reference %q requires an user", ref)
			}
		}
		return layout.ProjectUserStorage(org, proj, u, parts[1]), nil
	}
	return "", wrap(ErrInvalid, "invalid reference %q", ref)
}

// LookupStorage returns the storage without permission checks.
func (m *Manager) LookupStorage(ref string, rc RefContext) (*storage.Storage, error) {
	if hexID(ref) {
		if s, err := m.getStorage(ref); err == nil {
			return s, nil
		}
	}
	p, err := m.storagePath(ref, rc)
	if err != nil {
		return nil, err
	}
	return m.storageByPath(p)
}

// Storage returns the storage if the actor has the permission.
func (m *Manager) Storage(a Actor, ref string, rc RefContext, need acl.Perm) (*storage.Storage, error) {
	s, err := m.LookupStorage(ref, rc)
	if err != nil {
		return nil, err
	}
	if err := needPerm(m.StoragePermission(a, s), need, "storage "+ref); err != nil {
		return nil, err
	}
	return s, nil
}

// StorageView is the storage with the permission of the actor.
type StorageView struct {
	storage.Storage
	Permission string `json:"permission"`
}

func (m *Manager) storageView(a Actor, s *storage.Storage) *StorageView {
	return &StorageView{Storage: *s, Permission: m.StoragePermission(a, s).String()}
}

// ShowStorage returns the storage.
func (m *Manager) ShowStorage(a Actor, ref string, rc RefContext) (*StorageView, error) {
	s, err := m.Storage(a, ref, rc, acl.PermRead)
	if err != nil {
		return nil, err
	}
	return m.storageView(a, s), nil
}

// StorageFilter filters the list of the storages.
type StorageFilter struct {
	Org     string `json:"org" form:"org"`
	Project string `json:"project" form:"project"`
	Scope   string `json:"scope" form:"scope"`
}

// ListStorages returns the storages visible to the actor.
func (m *Manager) ListStorages(a Actor, f StorageFilter) ([]StorageView, error) {
	filter := dbcommon.Filter{}
	if f.Org != "" {
		org, err := m.GetOrganization(f.Org)
		if err != nil {
			return nil, err
		}
		filter["organization_id"] = org.ID
		if f.Project != "" {
			p, err := m.getProject(org, f.Project)
			if err != nil {
				return nil, err
			}
			filter["project_id"] = p.ID
		}
	}
	if f.Scope != "" {
		filter["scope"] = f.Scope
	}
	list, err := dbstore.Find[storage.Storage](m.Driver, StoragesColl, filter, "path")
	if err != nil {
		return nil, err
	}
	ans := []StorageView{}
	for i := range list {
		s := &list[i]
		s.Normalize()
		if m.StoragePermission(a, s) >= acl.PermRead {
			ans = append(ans, *m.storageView(a, s))
		}
	}
	return ans, nil
}

// StorageSpec is the request to create (or clone) a storage.
type StorageSpec struct {
	Organization string `json:"organization" form:"organization"`
	Project      string `json:"project" form:"project"`
	// org, project, user (default with project) or personal (default
	// without organization).
	Scope string `json:"scope" form:"scope"`
	// User of the user storage (managers only for other users).
	Owner       string `json:"owner" form:"owner"`
	Name        string `json:"name" form:"name"`
	Description string `json:"description" form:"description"`
	// Names of the projects of the organization allowed to use the
	// storage.
	Projects []string    `json:"projects,omitempty"`
	ACL      []acl.Entry `json:"acl,omitempty"`
	// Reserve the storage to the tasks of the owner (user/personal).
	OwnerTasksOnly *bool `json:"owner_tasks_only,omitempty"`
}

// storageTarget checks the permission of the actor to create a storage
// with the spec and returns the target.
func (m *Manager) storageTarget(a Actor, spec StorageSpec) (storage.Target, *organization.Organization, error) {
	t := storage.Target{Scope: spec.Scope}
	if a.ID == "" {
		return t, nil, ErrForbidden
	}
	if t.Scope == "" {
		if spec.Organization == "" {
			t.Scope = storage.ScopePersonal
		} else {
			t.Scope = storage.ScopeUser
		}
	}
	t.OwnerID, t.OwnerName = a.ID, m.userName(a.ID)

	if t.Scope == storage.ScopePersonal {
		if spec.Owner != "" && spec.Owner != t.OwnerName && !a.SysAdmin {
			return t, nil, wrap(ErrForbidden, "personal storages are created only by their owner")
		}
		return t, nil, nil
	}

	if spec.Organization == "" {
		return t, nil, wrap(ErrInvalid, "the organization is mandatory for the scope %s", t.Scope)
	}
	org, err := m.GetOrganization(spec.Organization)
	if err != nil {
		return t, nil, err
	}
	if !a.SysAdmin && !m.isOrgUser(org, a.ID) {
		return t, nil, wrap(ErrNotFound, "organization %s", spec.Organization)
	}
	isManager := a.SysAdmin || org.IsManager(a.ID)
	t.OrgID, t.OrgName = org.ID, org.Name

	if t.Scope == storage.ScopeOrg {
		if !isManager {
			return t, nil, wrap(ErrForbidden, "only the managers create the storages of the organization")
		}
		return t, org, nil
	}

	if spec.Project == "" {
		return t, nil, wrap(ErrInvalid, "the project is mandatory for the scope %s", t.Scope)
	}
	_, p, err := m.resolve(a, spec.Organization, spec.Project, project.PermRead)
	if err != nil {
		return t, nil, err
	}
	t.ProjectID, t.ProjectName = p.ID, p.Name
	pp := p.PermissionFor(a.ID, org, a.SysAdmin)

	switch t.Scope {
	case storage.ScopeProject:
		if pp < project.PermAdmin {
			return t, nil, wrap(ErrForbidden, "only the managers and the administrators of the project create project storages")
		}
	case storage.ScopeUser:
		if spec.Owner != "" && spec.Owner != t.OwnerName {
			if !isManager {
				return t, nil, wrap(ErrForbidden, "only the managers create storages for other users")
			}
			u, err := m.Driver.GetUserByName(spec.Owner)
			if err != nil || u.ID == "" {
				return t, nil, wrap(ErrNotFound, "user %s", spec.Owner)
			}
			t.OwnerID, t.OwnerName = u.ID, u.Name
		} else if pp < project.PermWrite {
			return t, nil, wrap(ErrForbidden, "the user isn't associated to the project %s/%s", org.Name, p.Name)
		}
	default:
		return t, nil, wrap(ErrInvalid, "invalid scope %q (org, project, user, personal)", t.Scope)
	}
	return t, org, nil
}

// projectIDs converts the names of the projects of the organization to
// their ids.
func (m *Manager) projectIDs(org *organization.Organization, names []string) ([]string, error) {
	ans := []string{}
	for _, name := range names {
		if org == nil {
			return nil, wrap(ErrInvalid, "the personal storages can't be shared with projects")
		}
		// The project could be identified by id or by name.
		if p, err := m.Driver.GetProject(name); err == nil && p.ID != "" && p.OrgID == org.ID {
			ans = append(ans, p.ID)
			continue
		}
		p, err := m.getProject(org, name)
		if err != nil {
			return nil, err
		}
		ans = append(ans, p.ID)
	}
	return ans, nil
}

// CreateStorage creates a storage.
func (m *Manager) CreateStorage(a Actor, spec StorageSpec, store blobstore.Backend) (*StorageView, error) {
	t, org, err := m.storageTarget(a, spec)
	if err != nil {
		return nil, err
	}
	s, err := storage.New(spec.Name, t)
	if err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	s.Description = spec.Description
	if spec.OwnerTasksOnly != nil && (s.Scope == storage.ScopeUser || s.Scope == storage.ScopePersonal) {
		s.OwnerTasksOnly = *spec.OwnerTasksOnly
	}
	if s.Projects, err = m.projectIDs(org, spec.Projects); err != nil {
		return nil, err
	}
	if len(spec.ACL) > 0 {
		if s.OrgID == "" {
			return nil, wrap(ErrInvalid, "the personal storages don't support ACL")
		}
		if s.ACL, err = m.validateEntries(s.OrgID, spec.ACL); err != nil {
			return nil, err
		}
	}
	if err := s.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	if err := dbstore.Insert(m.Driver, StoragesColl, s.ID, s); err != nil {
		if errors.Is(err, dbcommon.ErrDuplicate) {
			return nil, wrap(ErrConflict, "storage %s", s.Path)
		}
		return nil, err
	}
	if store != nil {
		if err := store.EnsureDir(context.Background(), blobstore.AreaStorages, s.Path); err != nil {
			return nil, err
		}
	}
	return m.storageView(a, s), nil
}

func (m *Manager) saveStorage(s *storage.Storage) error {
	s.UpdatedTime = time.Now().UTC().Format(time.RFC3339)
	return dbstore.Put(m.Driver, StoragesColl, s.ID, s)
}

// StorageUpdate is the request to update a storage. The nil fields
// aren't modified.
type StorageUpdate struct {
	Description    *string      `json:"description,omitempty"`
	Projects       *[]string    `json:"projects,omitempty"`
	ACL            *[]acl.Entry `json:"acl,omitempty"`
	OwnerTasksOnly *bool        `json:"owner_tasks_only,omitempty"`
}

// UpdateStorage updates a storage (administrators of the storage).
func (m *Manager) UpdateStorage(a Actor, ref string, rc RefContext, u StorageUpdate) (*StorageView, error) {
	s, err := m.Storage(a, ref, rc, acl.PermAdmin)
	if err != nil {
		return nil, err
	}
	org := m.loadOrg(s.OrgID)
	if u.Description != nil {
		s.Description = *u.Description
	}
	if u.Projects != nil {
		if s.Projects, err = m.projectIDs(org, *u.Projects); err != nil {
			return nil, err
		}
	}
	if u.ACL != nil {
		if s.OrgID == "" && len(*u.ACL) > 0 {
			return nil, wrap(ErrInvalid, "the personal storages don't support ACL")
		}
		if s.ACL, err = m.validateEntries(s.OrgID, *u.ACL); err != nil {
			return nil, err
		}
	}
	if u.OwnerTasksOnly != nil {
		if s.Scope != storage.ScopeUser && s.Scope != storage.ScopePersonal && *u.OwnerTasksOnly {
			return nil, wrap(ErrInvalid, "only the user and personal storages could be reserved to the owner")
		}
		s.OwnerTasksOnly = *u.OwnerTasksOnly
	}
	if err := s.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	if err := m.saveStorage(s); err != nil {
		return nil, err
	}
	return m.storageView(a, s), nil
}

// SetStorageProjects replaces the projects allowed to use the storage.
func (m *Manager) SetStorageProjects(a Actor, ref string, rc RefContext, projects []string) (*StorageView, error) {
	return m.UpdateStorage(a, ref, rc, StorageUpdate{Projects: &projects})
}

// DeleteStorage removes the storage and its files.
func (m *Manager) DeleteStorage(a Actor, ref string, rc RefContext, store blobstore.Backend) error {
	s, err := m.Storage(a, ref, rc, acl.PermAdmin)
	if err != nil {
		return err
	}
	if store != nil {
		if err := store.Delete(context.Background(), blobstore.AreaStorages, s.Path); err != nil {
			return err
		}
	}
	return m.Driver.DeleteDocument(StoragesColl, s.ID)
}

// CloneStorage copies a storage (read permission) into a new storage
// (for example in another project of the organization). Only the files
// are copied: projects and ACL are defined by the spec.
func (m *Manager) CloneStorage(ctx context.Context, a Actor, ref string, rc RefContext,
	spec StorageSpec, store blobstore.Backend) (*StorageView, *blobstore.SyncReport, error) {
	src, err := m.Storage(a, ref, rc, acl.PermRead)
	if err != nil {
		return nil, nil, err
	}
	if spec.Name == "" {
		spec.Name = src.Name
	}
	if spec.Organization == "" && src.OrgName != "" {
		spec.Organization = src.OrgName
	}
	if spec.Organization != "" && src.OrgName != "" && spec.Organization != src.OrgName && !a.SysAdmin {
		return nil, nil, wrap(ErrForbidden, "the storages are cloned only inside the same organization")
	}
	dst, err := m.CreateStorage(a, spec, store)
	if err != nil {
		return nil, nil, err
	}
	report, err := blobstore.Sync(ctx, store,
		blobstore.Location{Area: blobstore.AreaStorages, Prefix: src.Path},
		blobstore.Location{Area: blobstore.AreaStorages, Prefix: dst.Path},
		blobstore.SyncOptions{Delete: true})
	if err != nil {
		return dst, report, err
	}
	dst.ClonedFrom = src.ID
	if err := m.saveStorage(&dst.Storage); err != nil {
		return dst, report, err
	}
	return dst, report, nil
}
