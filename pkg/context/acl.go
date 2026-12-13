/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"errors"

	project "github.com/MottainaiCI/mottainai-server/pkg/project"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
	storage "github.com/MottainaiCI/mottainai-server/pkg/storage"
)

// Actor returns the user of the request for the permission checks.
func (c *Context) Actor() orgmanager.Actor {
	if !c.IsLogged || c.User == nil {
		return orgmanager.Actor{}
	}
	a := orgmanager.NewActor(c.User)
	if c.Token != nil && c.Token.IsScoped() {
		a = a.WithScope(c.Token.OrgID, c.Token.ProjectID)
	}
	return a
}

// ResourcePermission returns the permission of the user on a namespace,
// storage or secret, evaluating the ACL configured by the organization.
func (c *Context) ResourcePermission(kind acl.Kind, id string) acl.Perm {
	db := database.Instance()
	if db == nil || db.Driver == nil {
		return acl.PermNone
	}
	// Only the superadmins have global access (Actor.SysAdmin).
	p, err := orgmanager.NewManager(db.Driver).ResourcePermission(c.Actor(), kind, id)
	if err != nil {
		return acl.PermNone
	}
	return p
}

// HasProjectAccess returns true if the user has at least the permission
// on the project. An empty id gives no access.
func (c *Context) HasProjectAccess(projectID string, need project.Permission) bool {
	if projectID == "" || !c.IsLogged || c.User == nil {
		return false
	}
	db := database.Instance()
	if db == nil || db.Driver == nil {
		return false
	}
	return orgmanager.NewManager(db.Driver).ProjectPermissionByID(c.Actor(), projectID) >= need
}

// ResolveProject resolves the project reference ("<org>/<project>" or
// id) of a task/pipeline and returns the project id. The user must be
// able to write the project.
func (c *Context) ResolveProject(ref string) (string, error) {
	db := database.Instance()
	if db == nil || db.Driver == nil {
		return "", errors.New("database not available")
	}
	p, err := orgmanager.NewManager(db.Driver).ResolveProject(c.Actor(), ref, project.PermWrite)
	if err != nil {
		return "", err
	}
	return p.ID, nil
}

// HasResourceAccess returns true if the user has at least the permission.
func (c *Context) HasResourceAccess(kind acl.Kind, id string, need acl.Perm) bool {
	if c.IsAgent() {
		// Agents read only namespaces: storages and secrets are delivered
		// through the task handshake.
		return kind == acl.KindNamespace && need == acl.PermRead && c.AgentCanReadNamespace(id)
	}
	return c.ResourcePermission(kind, id) >= need
}

// CheckResourceAccess is like HasResourceAccess but writes the
// "permission denied" response on failure.
func (c *Context) CheckResourceAccess(kind acl.Kind, id string, need acl.Perm) bool {
	if c.HasResourceAccess(kind, id, need) {
		return true
	}
	c.NoPermission()
	return false
}

// HasStorageAccess checks the access to a storage. It doesn't write the
// response.
func (c *Context) HasStorageAccess(st *storage.Storage, need acl.Perm) bool {
	return c.HasResourceAccess(acl.KindStorage, st.ID, need)
}

// HasSecretAccess checks the access to a secret. It doesn't write the
// response.
func (c *Context) HasSecretAccess(s *secret.Secret, need acl.Perm) bool {
	return c.HasResourceAccess(acl.KindSecret, s.ID, need)
}

// CanManageOrg returns true if the caller is a superadmin or a manager
// of the organization (id). The agents never manage organizations.
func (c *Context) CanManageOrg(orgID string) bool {
	if c.IsAgent() || !c.IsLogged || c.User == nil {
		return false
	}
	if !c.Actor().CanManageOrgScope(orgID) {
		return false
	}
	if c.User.IsAdmin() {
		return true
	}
	if orgID == "" {
		return false
	}
	db := database.Instance()
	if db == nil || db.Driver == nil {
		return false
	}
	org, err := db.Driver.GetOrganization(orgID)
	return err == nil && org.ID != "" && org.IsManager(c.User.ID)
}

// ManagedOrgIDs returns the ids of the organizations managed by the
// caller. It's nil (all the organizations) for the superadmins.
func (c *Context) ManagedOrgIDs() map[string]bool {
	if c.IsSuperAdmin() {
		return nil
	}
	ans := map[string]bool{}
	db := database.Instance()
	if c.IsAgent() || c.User == nil || db == nil || db.Driver == nil {
		return ans
	}
	actor := c.Actor()
	for _, o := range db.Driver.AllOrganizations() {
		if o.IsManager(c.User.ID) && actor.CanManageOrgScope(o.ID) {
			ans[o.ID] = true
		}
	}
	return ans
}

// InTokenScope returns true if the project is inside the scope of the
// API token of the request (always true without a scoped token).
func (c *Context) InTokenScope(projectID string) bool {
	if c.Token == nil || !c.Token.IsScoped() {
		return true
	}
	if projectID == "" {
		return false
	}
	db := database.Instance()
	if db == nil || db.Driver == nil {
		return false
	}
	p, err := db.Driver.GetProject(projectID)
	if err != nil || p.ID == "" {
		return false
	}
	return c.Actor().InScope(p.OrgID, p.ID)
}
