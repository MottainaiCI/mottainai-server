/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"sort"
	"strings"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

// Autocomplete: the suggestions are the first entries (by name) whose
// name starts with the text (case insensitive), without the count of
// the matches. The visibility is the same of the lists.
const (
	DefaultSuggestLimit = 10
	MaxSuggestLimit     = 50
)

// SuggestOptions are the options of the autocomplete.
type SuggestOptions struct {
	// Text typed by the user (prefix of the name).
	Query string
	Limit int
	// Community mode of the platform (setting system.community).
	Community bool
	// Directory: all the organizations (community mode only).
	Directory bool
}

func (o SuggestOptions) pageQuery(fields ...string) dbcommon.PageQuery {
	limit := o.Limit
	if limit <= 0 {
		limit = DefaultSuggestLimit
	}
	if limit > MaxSuggestLimit {
		limit = MaxSuggestLimit
	}
	return dbcommon.PageQuery{Search: strings.TrimSpace(o.Query), SearchFields: fields, Prefix: true,
		NoTotal: true, Sort: "name", Limit: limit}
}

// UserSuggestion is an user of the autocomplete: the email only for the
// users whose details are visible to the actor.
type UserSuggestion struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

// SuggestUsers returns the users whose name starts with the text,
// visible to the actor: the managers (users of their organizations or, in
// community mode, the directory of all the users) and the superadmins
// (also the prefix of the email). The other users get the managers of
// their organizations.
func (m *Manager) SuggestUsers(a Actor, o SuggestOptions, allUsers func() []user.User) ([]UserSuggestion, error) {
	if a.ID == "" {
		return nil, ErrForbidden
	}
	all, manager, ids := m.UserVisibility(a)
	q := o.pageQuery("name")
	if all {
		q.SearchFields = []string{"name", "email"}
	} else if !manager || !o.Community || a.IsScoped() {
		q.IDs = make([]string, 0, len(ids))
		for id := range ids {
			q.IDs = append(q.IDs, id)
		}
		sort.Strings(q.IDs)
	}
	list, _, err := m.pageUsers(q, allUsers)
	if err != nil {
		return nil, err
	}
	ans := make([]UserSuggestion, 0, len(list))
	for _, u := range list {
		s := UserSuggestion{ID: u.ID, Name: u.Name}
		if all || ids[u.ID] {
			s.Email = u.Email
		}
		ans = append(ans, s)
	}
	return ans, nil
}

// OrganizationSuggestion is an organization of the autocomplete.
type OrganizationSuggestion struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Role of the actor: manager, member or empty (directory).
	Role string `json:"role,omitempty"`
}

// SuggestOrganizations returns the organizations whose name starts with
// the text: the organizations of the actor (all for the superadmins) or,
// with Directory in community mode, all the organizations.
func (m *Manager) SuggestOrganizations(a Actor, o SuggestOptions) ([]OrganizationSuggestion, error) {
	if a.ID == "" {
		return nil, ErrForbidden
	}
	q := o.pageQuery("name")
	all := m.Driver.AllOrganizations()
	byID := map[string]organization.Organization{}
	for _, org := range all {
		byID[org.ID] = org
	}
	directory := o.Directory && o.Community && !a.IsScoped()
	if a.IsScoped() {
		q.IDs = []string{a.ScopeOrg}
	} else if !a.SysAdmin && !directory {
		q.IDs = []string{}
		for _, org := range all {
			if m.isOrgUser(&org, a.ID) {
				q.IDs = append(q.IDs, org.ID)
			}
		}
	}
	var page dbcommon.Page
	var err error
	if pf, ok := m.Driver.(dbcommon.PageFinder); ok {
		page, err = pf.FindDocumentsPage(OrganizationsColl, q)
	} else {
		docs := []dbcommon.DocItem{}
		for _, org := range all {
			doc, derr := dbstore.ToDoc(org)
			if derr != nil {
				return nil, derr
			}
			docs = append(docs, dbcommon.DocItem{Id: org.ID, Content: doc})
		}
		page = dbcommon.PageOf(docs, q)
	}
	if err != nil {
		return nil, err
	}
	ans := make([]OrganizationSuggestion, 0, len(page.Items))
	for _, d := range page.Items {
		org, ok := byID[d.Id]
		if !ok {
			continue
		}
		s := OrganizationSuggestion{ID: org.ID, Name: org.Name}
		switch {
		case org.IsManager(a.ID):
			s.Role = organization.RoleManager.String()
		case org.IsMember(a.ID):
			s.Role = organization.RoleMember.String()
		case m.isProjectCollaborator(org.ID, a.ID):
			s.Role = RoleCollaborator
		}
		ans = append(ans, s)
	}
	return ans, nil
}
