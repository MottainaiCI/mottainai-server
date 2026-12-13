/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
)

func auditPage(list []audit.Event, total int, q audit.Query) *PageResult[audit.Event] {
	pq := dbcommon.NewPageQuery(q.Page, q.PageSize)
	return pageOf(list, total, pq)
}

// OrganizationAudit returns the audit trail of the organization: only
// the managers of the organization (and the superadmins) can read it.
func (m *Manager) OrganizationAudit(a Actor, orgName string, q audit.Query) (*PageResult[audit.Event], error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	if !a.CanManageOrgScope(org.ID) || (!a.SysAdmin && !org.IsManager(a.ID)) {
		if !a.SysAdmin && !org.IsMember(a.ID) {
			return nil, wrap(ErrNotFound, "organization %s", orgName)
		}
		return nil, ErrForbidden
	}
	q.OrgID = org.ID
	q.UserID = m.auditUser(q.UserID)
	list, total, err := audit.List(m.Driver, q)
	if err != nil {
		return nil, err
	}
	return auditPage(list, total, q), nil
}

// AuditTrail returns the audit trail of the platform: all the events for
// the superadmins, only the operations of the actor for the other users.
func (m *Manager) AuditTrail(a Actor, q audit.Query) (*PageResult[audit.Event], error) {
	if a.ID == "" {
		return nil, ErrForbidden
	}
	q.UserID = m.auditUser(q.UserID)
	if !a.SysAdmin {
		q.UserID = a.ID
		q.OrgID = a.ScopeOrg
	}
	list, total, err := audit.List(m.Driver, q)
	if err != nil {
		return nil, err
	}
	return auditPage(list, total, q), nil
}

// auditUser resolves the user of the filter (id or name): an unknown
// user keeps the reference (no events).
func (m *Manager) auditUser(ref string) string {
	if ref == "" {
		return ""
	}
	if u, err := m.lookupUser(ref); err == nil {
		return u.ID
	}
	return ref
}
