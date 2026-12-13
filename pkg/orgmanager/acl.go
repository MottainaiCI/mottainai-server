/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	storage "github.com/MottainaiCI/mottainai-server/pkg/storage"
)

// ACLSpec is the request to configure the ACL of a resource.
type ACLSpec struct {
	// Name of the organization that administers the resource.
	Org        string      `json:"org"`
	Visibility string      `json:"visibility"`
	Entries    []acl.Entry `json:"entries"`
}

// ACLView is the ACL of a resource with the permission of the actor.
type ACLView struct {
	Kind     acl.Kind         `json:"kind"`
	Resource string           `json:"resource"`
	Org      string           `json:"org,omitempty"`
	ACL      *acl.ResourceACL `json:"acl,omitempty"`
	// Permission of the user that requested the ACL.
	Permission string `json:"permission"`
}

func (m *Manager) evaluator() *acl.Evaluator { return acl.NewEvaluator(m.Driver) }

// IsResourceOwner returns true if the actor is the owner of the resource.
func (m *Manager) IsResourceOwner(a Actor, kind acl.Kind, id string) (bool, error) {
	if a.ID == "" {
		return false, nil
	}
	switch kind {
	case acl.KindNamespace:
		n, err := m.getNamespace(id)
		if err != nil {
			return false, err
		}
		return n.Scope == namespace.ScopeUser && n.Owner == a.ID, nil
	case acl.KindStorage:
		s, err := m.getStorage(id)
		if err != nil {
			return false, err
		}
		return s.Owner == a.ID, nil
	case acl.KindSecret:
		s, err := m.Driver.GetSecret(id)
		if err != nil || s.ID == "" {
			return false, wrap(ErrNotFound, "secret %s", id)
		}
		return s.OwnerId == a.ID, nil
	}
	return false, wrap(ErrInvalid, "invalid resource kind %s", kind)
}

// ResourcePermission returns the permission of the actor on the resource.
func (m *Manager) ResourcePermission(a Actor, kind acl.Kind, id string) (acl.Perm, error) {
	switch kind {
	case acl.KindNamespace:
		n, err := m.getNamespace(id)
		if err != nil {
			return acl.PermNone, err
		}
		return m.NamespacePermission(a, n), nil
	case acl.KindStorage:
		s, err := m.getStorage(id)
		if err != nil {
			return acl.PermNone, err
		}
		return m.StoragePermission(a, s), nil
	}
	owner, err := m.IsResourceOwner(a, kind, id)
	if err != nil {
		return acl.PermNone, err
	}
	if a.IsScoped() {
		// Scoped actors reach only the secrets bound to their
		// organization (and granted to their project).
		cur, err := m.Driver.GetResourceACL(kind, id)
		if err != nil || cur == nil || cur.OrgID != a.ScopeOrg {
			return acl.PermNone, err
		}
		p := m.evaluator().Evaluate(acl.Subject{UserID: a.ID}, cur)
		if a.ScopeProject != "" {
			granted := false
			for _, e := range cur.Entries {
				if e.Subject == acl.SubjectProject && e.ID == a.ScopeProject {
					granted = true
				}
			}
			if !granted {
				return acl.PermNone, nil
			}
		}
		return p, nil
	}
	return m.evaluator().PermissionFor(
		acl.Subject{UserID: a.ID, SysAdmin: a.SysAdmin},
		acl.Resource{Kind: kind, ID: id, IsOwner: owner},
	)
}

// CanAccess returns nil if the actor has at least the permission in input.
func (m *Manager) CanAccess(a Actor, kind acl.Kind, id string, need acl.Perm) error {
	p, err := m.ResourcePermission(a, kind, id)
	if err != nil {
		return err
	}
	if p < need {
		if p == acl.PermNone {
			return wrap(ErrNotFound, "%s %s", kind, id)
		}
		return ErrForbidden
	}
	return nil
}

func (m *Manager) orgName(id string) string {
	if id == "" {
		return ""
	}
	o, err := m.Driver.GetOrganization(id)
	if err != nil {
		return ""
	}
	return o.Name
}

// ShowACL returns the ACL of the resource. The actor must be an
// administrator of the resource.
func (m *Manager) ShowACL(a Actor, kindS, id string) (*ACLView, error) {
	kind, err := acl.NewKind(kindS)
	if err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	p, err := m.ResourcePermission(a, kind, id)
	if err != nil {
		return nil, err
	}
	if p < acl.PermAdmin {
		if p == acl.PermNone {
			return nil, wrap(ErrNotFound, "%s %s", kind, id)
		}
		return nil, ErrForbidden
	}
	current, err := m.resourceACL(kind, id)
	if err != nil {
		return nil, err
	}
	view := &ACLView{Kind: kind, Resource: id, ACL: current, Permission: p.String()}
	if current != nil {
		view.Org = m.orgName(current.OrgID)
	}
	return view, nil
}

// resourceACL returns the ACL of a resource: namespaces and storages
// keep the ACL inside their document.
func (m *Manager) resourceACL(kind acl.Kind, id string) (*acl.ResourceACL, error) {
	switch kind {
	case acl.KindNamespace:
		n, err := m.getNamespace(id)
		if err != nil {
			return nil, err
		}
		return &acl.ResourceACL{ID: n.ID, Kind: kind, Resource: n.ID, OrgID: n.OrgID,
			Visibility: n.Visibility, Entries: n.ACL, UpdatedTime: n.UpdatedTime}, nil
	case acl.KindStorage:
		s, err := m.getStorage(id)
		if err != nil {
			return nil, err
		}
		return &acl.ResourceACL{ID: s.ID, Kind: kind, Resource: s.ID, OrgID: s.OrgID,
			Visibility: acl.VisibilityPrivate, Entries: s.ACL, UpdatedTime: s.UpdatedTime}, nil
	}
	return m.Driver.GetResourceACL(kind, id)
}

// validateEntries checks that the subjects exist and belong to the
// organization of the resource: users must be members of the
// organization, projects and agent tokens must belong to it.
func (m *Manager) validateEntries(orgID string, entries []acl.Entry) ([]acl.Entry, error) {
	org := m.loadOrg(orgID)
	ans := make([]acl.Entry, 0, len(entries))
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return nil, wrap(ErrInvalid, "%s", err.Error())
		}
		e.Normalize()
		switch e.Subject {
		case acl.SubjectUser:
			u, err := m.Driver.GetUser(e.ID)
			if err != nil || u.ID == "" {
				// The users could be identified by name too.
				if u, err = m.Driver.GetUserByName(e.ID); err != nil || u.ID == "" {
					return nil, wrap(ErrInvalid, "user %s not found", e.ID)
				}
				e.ID = u.ID
			}
			if org != nil && !m.isOrgUser(org, u.ID) {
				return nil, wrap(ErrInvalid, "the user %s isn't a member of the organization or of its projects", u.Name)
			}
		case acl.SubjectAgent:
			t, err := m.Driver.GetAgentToken(e.ID)
			if err != nil || t == nil || t.ID == "" {
				return nil, wrap(ErrInvalid, "agent token %s not found", e.ID)
			}
			if t.OrgID != orgID {
				return nil, wrap(ErrInvalid, "the agent token %s doesn't belong to the organization of the resource", e.ID)
			}
		case acl.SubjectOrg:
			if o, err := m.Driver.GetOrganization(e.ID); err != nil || o.ID == "" {
				return nil, wrap(ErrInvalid, "organization %s not found", e.ID)
			}
		case acl.SubjectProject:
			p, err := m.Driver.GetProject(e.ID)
			if err != nil || p.ID == "" {
				return nil, wrap(ErrInvalid, "project %s not found", e.ID)
			}
			if p.OrgID != orgID {
				return nil, wrap(ErrInvalid, "project %s doesn't belong to the organization of the resource", e.ID)
			}
		}
		ans = append(ans, e)
	}
	return ans, nil
}

// SetACL configures the ACL of a resource.
//
//   - The actor must be an administrator of the resource: the owner, a
//     system admin or an owner/admin of the organization that administers it.
//   - To bind the resource to an organization (first time or move) the
//     actor must be an admin of the target organization or, if he is the
//     owner of the resource, a member of it.
func (m *Manager) SetACL(a Actor, kindS, id string, spec ACLSpec) (*acl.ResourceACL, error) {
	kind, err := acl.NewKind(kindS)
	if err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	if err := m.CanAccess(a, kind, id, acl.PermAdmin); err != nil {
		return nil, err
	}
	if kind == acl.KindNamespace || kind == acl.KindStorage {
		return m.setEmbeddedACL(a, kind, id, spec)
	}

	current, err := m.Driver.GetResourceACL(kind, id)
	if err != nil {
		return nil, err
	}

	var orgID string
	if spec.Org != "" {
		org, err := m.GetOrganization(spec.Org)
		if err != nil {
			return nil, err
		}
		orgID = org.ID
		if current == nil || current.OrgID != org.ID {
			owner, _ := m.IsResourceOwner(a, kind, id)
			if !a.SysAdmin && !org.IsManager(a.ID) && !(owner && org.IsMember(a.ID)) {
				return nil, ErrForbidden
			}
		}
	} else if current != nil {
		orgID = current.OrgID
	} else {
		return nil, wrap(ErrInvalid, "the organization is mandatory")
	}

	entries, err := m.validateEntries(orgID, spec.Entries)
	if err != nil {
		return nil, err
	}

	ans := acl.New(kind, id, orgID)
	if spec.Visibility != "" {
		ans.Visibility = spec.Visibility
	} else if current != nil {
		ans.Visibility = current.Visibility
	}
	ans.Entries = entries
	ans.UpdatedBy = a.ID
	ans.UpdatedTime = now()
	if err := ans.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	if err := m.Driver.UpsertResourceACL(ans); err != nil {
		return nil, err
	}
	return ans, nil
}

// DeleteACL removes the ACL restoring the default behaviour.
func (m *Manager) DeleteACL(a Actor, kindS, id string) error {
	kind, err := acl.NewKind(kindS)
	if err != nil {
		return wrap(ErrInvalid, "%s", err.Error())
	}
	if err := m.CanAccess(a, kind, id, acl.PermAdmin); err != nil {
		return err
	}
	if kind == acl.KindNamespace || kind == acl.KindStorage {
		_, err := m.setEmbeddedACL(a, kind, id, ACLSpec{Entries: []acl.Entry{}, Visibility: acl.VisibilityPrivate})
		return err
	}
	return m.Driver.DeleteResourceACL(kind, id)
}

// setEmbeddedACL updates the ACL of namespaces and storages: they are
// always bound to the organization where they were created.
func (m *Manager) setEmbeddedACL(a Actor, kind acl.Kind, id string, spec ACLSpec) (*acl.ResourceACL, error) {
	switch kind {
	case acl.KindNamespace:
		n, err := m.getNamespace(id)
		if err != nil {
			return nil, err
		}
		if spec.Org != "" && spec.Org != n.OrgName {
			return nil, wrap(ErrInvalid, "the namespace belongs to the organization %s", n.OrgName)
		}
		if n.ACL, err = m.validateEntries(n.OrgID, spec.Entries); err != nil {
			return nil, err
		}
		switch spec.Visibility {
		case "":
		case acl.VisibilityPublic, acl.VisibilityPrivate:
			n.Visibility = spec.Visibility
		default:
			return nil, wrap(ErrInvalid, "invalid visibility %q (private, public)", spec.Visibility)
		}
		if err := m.saveNamespace(n); err != nil {
			return nil, err
		}
	case acl.KindStorage:
		s, err := m.getStorage(id)
		if err != nil {
			return nil, err
		}
		if s.OrgID == "" {
			return nil, wrap(ErrInvalid, "the personal storages don't support ACL")
		}
		if spec.Org != "" && spec.Org != s.OrgName {
			return nil, wrap(ErrInvalid, "the storage belongs to the organization %s", s.OrgName)
		}
		if s.ACL, err = m.validateEntries(s.OrgID, spec.Entries); err != nil {
			return nil, err
		}
		if err := m.saveStorage(s); err != nil {
			return nil, err
		}
	}
	return m.resourceACL(kind, id)
}

// OrganizationACLs returns the ACLs of the resources administered by
// the organization (organization admins only).
func (m *Manager) OrganizationACLs(a Actor, orgName string) ([]acl.ResourceACL, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	if !a.SysAdmin && !org.IsManager(a.ID) {
		if org.IsMember(a.ID) {
			return nil, ErrForbidden
		}
		return nil, wrap(ErrNotFound, "organization %s", orgName)
	}
	ans, err := m.Driver.GetResourceACLsByOrg(org.ID)
	if err != nil {
		return nil, err
	}
	nss, err := dbstore.Find[namespace.Namespace](m.Driver, NamespacesColl,
		dbcommon.Filter{"organization_id": org.ID}, "path")
	if err != nil {
		return nil, err
	}
	for _, n := range nss {
		if len(n.ACL) > 0 || n.IsPublic() {
			a, _ := m.resourceACL(acl.KindNamespace, n.ID)
			ans = append(ans, *a)
		}
	}
	sts, err := dbstore.Find[storage.Storage](m.Driver, StoragesColl,
		dbcommon.Filter{"organization_id": org.ID}, "path")
	if err != nil {
		return nil, err
	}
	for _, s := range sts {
		if len(s.ACL) > 0 {
			a, _ := m.resourceACL(acl.KindStorage, s.ID)
			ans = append(ans, *a)
		}
	}
	return ans, nil
}

// aclKind maps the project resource kinds to the ACL kinds.
func aclKind(kind string) (acl.Kind, bool) {
	switch kind {
	case project.ResourceSecret:
		return acl.KindSecret, true
	}
	return "", false
}

// bindToProject creates the ACL of a resource linked to a project if it
// doesn't exist: the resource is administered by the organization of the
// project and the project gets read access (write for namespaces, where
// the tasks publish the artefacts).
func (m *Manager) bindToProject(a Actor, p *project.Project, kind string, id string) error {
	k, ok := aclKind(kind)
	if !ok {
		return nil
	}
	current, err := m.Driver.GetResourceACL(k, id)
	if err != nil || current != nil {
		return err
	}
	perm := acl.PermRead
	ans := acl.New(k, id, p.OrgID)
	ans.Entries = []acl.Entry{{Subject: acl.SubjectProject, ID: p.ID, Perm: perm.String()}}
	ans.UpdatedBy = a.ID
	ans.UpdatedTime = now()
	return m.Driver.UpsertResourceACL(ans)
}
