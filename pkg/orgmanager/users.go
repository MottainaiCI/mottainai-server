/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"sort"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

// UsersColl and OrganizationsColl are the collections used by the
// paginated queries.
const (
	UsersColl         = "Users"
	OrganizationsColl = "Organizations"
)

// PageResult is a page of a paginated list.
type PageResult[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

// ListOptions are the options of the paginated lists of users and
// organizations: page (from 1), size, search of a substring of the name
// and the community mode of the platform (setting system.community).
type ListOptions struct {
	Page      int    `query:"page"`
	PageSize  int    `query:"page_size"`
	Search    string `query:"search"`
	Community bool   `query:"-"`
	// Directory lists all the organizations (community mode only).
	Directory bool `query:"all"`
}

func (o ListOptions) query() dbcommon.PageQuery {
	q := dbcommon.NewPageQuery(o.Page, o.PageSize)
	q.Search = o.Search
	q.Sort = "name"
	return q
}

func pageOf[T any](items []T, total int, q dbcommon.PageQuery) *PageResult[T] {
	if items == nil {
		items = []T{}
	}
	return &PageResult[T]{Items: items, Total: total, Page: q.Offset/q.Limit + 1, PageSize: q.Limit}
}

// UserRef is the public identity of an user (directory of the users,
// managers of the organizations).
type UserRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// UserVisibility returns the users that the actor can see:
//   - superadmin: all the users (all is true);
//   - manager of organizations: the members (managers included) of the
//     organizations that he manages (only the organization of the scope
//     with a scoped token);
//   - members of organizations: the managers of their organizations;
//   - every user: himself.
//
// manager is true for the superadmins and the managers.
func (m *Manager) UserVisibility(a Actor) (all, manager bool, ids map[string]bool) {
	ids = map[string]bool{}
	if a.ID != "" {
		ids[a.ID] = true
	}
	if a.SysAdmin {
		return true, true, ids
	}
	if a.ID == "" {
		return false, false, ids
	}
	for _, o := range m.Driver.AllOrganizations() {
		if !a.InOrg(o.ID) || !o.IsMember(a.ID) {
			continue
		}
		// The members see who are the managers of the organization.
		for _, id := range o.Managers {
			ids[id] = true
		}
		if !o.IsManager(a.ID) || !a.CanManageOrgScope(o.ID) {
			continue
		}
		manager = true
		for _, id := range o.Members {
			ids[id] = true
		}
	}
	return false, manager, ids
}

// lookupUser returns the user of a reference: the id or the name (the id
// has the priority).
func (m *Manager) lookupUser(ref string) (*user.User, error) {
	if ref == "" {
		return nil, wrap(ErrInvalid, "missing user")
	}
	if u, err := m.Driver.GetUser(ref); err == nil && u.ID != "" {
		return &u, nil
	}
	if u, err := m.Driver.GetUserByName(ref); err == nil && u.ID != "" {
		return &u, nil
	}
	return nil, wrap(ErrNotFound, "user %s", ref)
}

// CanSeeUser returns true if the actor can see the user.
func (m *Manager) CanSeeUser(a Actor, id string) bool {
	all, _, ids := m.UserVisibility(a)
	return all || ids[id]
}

// pageUsers runs the paginated query on the users: natively on the
// drivers with PageFinder, otherwise on the list of allUsers.
func (m *Manager) pageUsers(q dbcommon.PageQuery, allUsers func() []user.User) ([]user.User, int, error) {
	if pf, ok := m.Driver.(dbcommon.PageFinder); ok {
		page, err := pf.FindDocumentsPage(UsersColl, q)
		if err != nil {
			return nil, 0, err
		}
		ans := make([]user.User, 0, len(page.Items))
		for _, d := range page.Items {
			doc, _ := d.Content.(map[string]interface{})
			u := user.NewUserFromMap(doc)
			u.ID = d.Id
			ans = append(ans, u)
		}
		return ans, page.Total, nil
	}
	docs := []dbcommon.DocItem{}
	byID := map[string]user.User{}
	for _, u := range allUsers() {
		doc, err := dbstore.ToDoc(u)
		if err != nil {
			return nil, 0, err
		}
		docs = append(docs, dbcommon.DocItem{Id: u.ID, Content: doc})
		byID[u.ID] = u
	}
	page := dbcommon.PageOf(docs, q)
	ans := make([]user.User, 0, len(page.Items))
	for _, d := range page.Items {
		ans = append(ans, byID[d.Id])
	}
	return ans, page.Total, nil
}

// ListUsers returns a page of the users visible by the actor without the
// credentials:
//   - superadmin: all the users;
//   - manager: the members of his organizations; in community mode the
//     managers see the directory of all the registered users (only id
//     and name of the users outside their organizations) to add them to
//     their organizations.
//
// The other users can't list the users.
func (m *Manager) ListUsers(a Actor, opts ListOptions, allUsers func() []user.User) (*PageResult[user.User], error) {
	all, manager, ids := m.UserVisibility(a)
	if !manager {
		return nil, ErrForbidden
	}
	q := opts.query()
	directory := opts.Community && !a.IsScoped()
	q.SearchFields = []string{"name"}
	if all {
		q.SearchFields = []string{"name", "email"}
	} else if !directory {
		q.IDs = make([]string, 0, len(ids))
		for id := range ids {
			q.IDs = append(q.IDs, id)
		}
		sort.Strings(q.IDs)
	}
	list, total, err := m.pageUsers(q, allUsers)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Sanitize()
		if !all && !ids[list[i].ID] {
			// Directory entry: only the public identity.
			list[i] = user.User{ID: list[i].ID, Name: list[i].Name}
		}
	}
	return pageOf(list, total, q), nil
}

// OrganizationView is an organization returned to its members, with
// the identity of its managers.
type OrganizationView struct {
	organization.Organization
	ManagerUsers []UserRef `json:"manager_users"`
}

func (m *Manager) userRefs(ids []string) []UserRef {
	ans := []UserRef{}
	for _, id := range ids {
		if u, err := m.Driver.GetUser(id); err == nil && u.ID != "" {
			ans = append(ans, UserRef{ID: u.ID, Name: u.Name})
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Name < ans[j].Name })
	return ans
}

// OrganizationManagers returns the managers of the organization: every
// member can see them.
func (m *Manager) OrganizationManagers(a Actor, orgName string) ([]UserRef, error) {
	org, err := m.ShowOrganization(a, orgName)
	if err != nil {
		return nil, err
	}
	return m.userRefs(org.Managers), nil
}

// ShowOrganizationView returns the organization with its managers.
func (m *Manager) ShowOrganizationView(a Actor, orgName string) (*OrganizationView, error) {
	org, err := m.ShowOrganization(a, orgName)
	if err != nil {
		return nil, err
	}
	return &OrganizationView{Organization: *org, ManagerUsers: m.userRefs(org.Managers)}, nil
}

// OrganizationItem is an organization of the paginated list: the
// organizations where the actor isn't a member (directory of the
// community mode) have only id, name and description.
type OrganizationItem struct {
	organization.Organization
	// Role of the actor: manager, member or empty.
	Role string `json:"role,omitempty"`
}

// ListOrganizations returns a page of the organizations:
//   - the organizations where the actor is a member (all for the
//     superadmins);
//   - with Directory in community mode, all the organizations of the
//     platform without information (name and description) when the
//     actor isn't a member.
func (m *Manager) ListOrganizations(a Actor, opts ListOptions) (*PageResult[OrganizationItem], error) {
	if a.ID == "" {
		return nil, ErrForbidden
	}
	q := opts.query()
	q.SearchFields = []string{"name", "description"}
	directory := opts.Directory && opts.Community && !a.IsScoped()
	all := m.Driver.AllOrganizations()
	byID := map[string]organization.Organization{}
	for _, o := range all {
		byID[o.ID] = o
	}
	if !a.SysAdmin && !directory {
		q.IDs = []string{}
		for _, o := range all {
			if a.InOrg(o.ID) && m.isOrgUser(&o, a.ID) {
				q.IDs = append(q.IDs, o.ID)
			}
		}
	} else if a.IsScoped() {
		q.IDs = []string{a.ScopeOrg}
	}

	var page dbcommon.Page
	var err error
	if pf, ok := m.Driver.(dbcommon.PageFinder); ok {
		page, err = pf.FindDocumentsPage(OrganizationsColl, q)
	} else {
		docs := []dbcommon.DocItem{}
		for _, o := range all {
			doc, derr := dbstore.ToDoc(o)
			if derr != nil {
				return nil, derr
			}
			docs = append(docs, dbcommon.DocItem{Id: o.ID, Content: doc})
		}
		page = dbcommon.PageOf(docs, q)
	}
	if err != nil {
		return nil, err
	}
	items := make([]OrganizationItem, 0, len(page.Items))
	for _, d := range page.Items {
		o, ok := byID[d.Id]
		if !ok {
			continue
		}
		it := OrganizationItem{Organization: o}
		switch {
		case o.IsManager(a.ID):
			it.Role = organization.RoleManager.String()
		case o.IsMember(a.ID):
			it.Role = organization.RoleMember.String()
		}
		if it.Role == "" && !a.SysAdmin {
			it.Organization = organization.Organization{ID: o.ID, Name: o.Name, Description: o.Description}
			if m.isProjectCollaborator(o.ID, a.ID) {
				it.Role = RoleCollaborator
				it.Organization = *m.collaboratorView(&o, a)
			}
		}
		items = append(items, it)
	}
	return pageOf(items, page.Total, q), nil
}

// RoleCollaborator is the role in the lists of the users associated to
// projects of an organization without being members.
const RoleCollaborator = "collaborator"

// collaboratorView returns the organization seen by a collaborator of
// its projects: name, description, managers and the projects where he's
// associated (not the members).
func (m *Manager) collaboratorView(org *organization.Organization, a Actor) *organization.Organization {
	v := &organization.Organization{ID: org.ID, Name: org.Name, Description: org.Description,
		Managers: org.Managers, Members: []string{}, Projects: []string{}}
	if projects, err := m.Driver.GetProjectsByOrg(org.ID); err == nil {
		for _, p := range projects {
			if a.InScope(org.ID, p.ID) && p.IsAssociated(a.ID) {
				v.Projects = append(v.Projects, p.ID)
			}
		}
	}
	return v
}
