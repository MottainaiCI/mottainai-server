/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"strings"

	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
)

// ResolveProject returns the project referenced as "<org>/<project>" or
// by id, checking that the actor has at least the permission in input.
func (m *Manager) ResolveProject(a Actor, ref string, need project.Permission) (*project.Project, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, wrap(ErrInvalid, "empty project reference")
	}
	if i := strings.Index(ref, "/"); i > 0 {
		_, p, err := m.resolve(a, ref[:i], ref[i+1:], need)
		return p, err
	}

	p, err := m.Driver.GetProject(ref)
	if err != nil || p.ID == "" {
		return nil, wrap(ErrNotFound, "project %s", ref)
	}
	if got := m.ProjectPermission(a, &p); got < need {
		if got == project.PermNone {
			return nil, wrap(ErrNotFound, "project %s", ref)
		}
		return nil, ErrForbidden
	}
	return &p, nil
}

// ProjectPermission returns the permission of the actor on the project.
func (m *Manager) ProjectPermission(a Actor, p *project.Project) project.Permission {
	if !a.InScope(p.OrgID, p.ID) {
		return project.PermNone
	}
	var org *organization.Organization
	if o, err := m.Driver.GetOrganization(p.OrgID); err == nil && o.ID != "" {
		org = &o
	}
	return p.PermissionFor(a.ID, org, a.SysAdmin)
}

// ProjectPermissionByID is like ProjectPermission with the project id.
// A missing project gives no permission.
func (m *Manager) ProjectPermissionByID(a Actor, id string) project.Permission {
	if id == "" {
		return project.PermNone
	}
	p, err := m.Driver.GetProject(id)
	if err != nil || p.ID == "" {
		return project.PermNone
	}
	return m.ProjectPermission(a, &p)
}

// AssociatedProjectIDs returns the ids of the projects whose tasks the
// user sees in the lists: all the projects of the organizations where
// the user is manager and the projects where the user is associated.
// The public projects of other organizations are readable but aren't
// listed.
func (m *Manager) AssociatedProjectIDs(a Actor) []string {
	ans := []string{}
	if a.ID == "" {
		return ans
	}
	for _, org := range m.Driver.AllOrganizations() {
		// Also the projects of the organizations where the user isn't
		// a member (collaborator of the project).
		if !a.InOrg(org.ID) {
			continue
		}
		projects, err := m.Driver.GetProjectsByOrg(org.ID)
		if err != nil {
			continue
		}
		for _, p := range projects {
			if a.InScope(org.ID, p.ID) && (org.IsManager(a.ID) || p.IsAssociated(a.ID)) {
				ans = append(ans, p.ID)
			}
		}
	}
	return ans
}

// isProjectCollaborator returns true if the user is associated to a
// project of the organization (also without being a member of the
// organization).
func (m *Manager) isProjectCollaborator(orgID, uid string) bool {
	if uid == "" {
		return false
	}
	projects, err := m.Driver.GetProjectsByOrg(orgID)
	if err != nil {
		return false
	}
	for i := range projects {
		if projects[i].IsAssociated(uid) {
			return true
		}
	}
	return false
}

// isOrgUser returns true if the user is a member of the organization or
// a collaborator of one of its projects.
func (m *Manager) isOrgUser(org *organization.Organization, uid string) bool {
	return org.IsMember(uid) || m.isProjectCollaborator(org.ID, uid)
}
