/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package teststore is an in memory integration.Store for the tests of
// the providers.
package teststore

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

// Store is the in memory store.
type Store struct {
	mu       sync.Mutex
	Docs     map[string]map[string]map[string]interface{}
	Orgs     map[string]organization.Organization
	Projects map[string]project.Project
	Users    map[string]user.User
}

func cp(d map[string]interface{}) map[string]interface{} {
	b, _ := json.Marshal(d)
	ans := map[string]interface{}{}
	json.Unmarshal(b, &ans)
	return ans
}

func (m *Store) GetDocument(c, id string) (map[string]interface{}, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.Docs[c][id]; ok {
		return cp(d), nil
	}
	return nil, nil
}

func (m *Store) PutDocument(c, id string, d map[string]interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Docs[c] == nil {
		m.Docs[c] = map[string]map[string]interface{}{}
	}
	m.Docs[c][id] = cp(d)
	return nil
}

func (m *Store) InsertDocument(c, id string, d map[string]interface{}) error {
	m.mu.Lock()
	_, ok := m.Docs[c][id]
	m.mu.Unlock()
	if ok {
		return dbcommon.ErrDuplicate
	}
	return m.PutDocument(c, id, d)
}

func (m *Store) DeleteDocument(c, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.Docs[c], id)
	return nil
}

func (m *Store) FindDocuments(c string, f dbcommon.Filter, _ string) ([]dbcommon.DocItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ans := []dbcommon.DocItem{}
	for id, d := range m.Docs[c] {
		ok := true
		for k, v := range f {
			if fmt.Sprint(d[k]) != fmt.Sprint(v) {
				ok = false
			}
		}
		if ok {
			ans = append(ans, dbcommon.DocItem{Id: id, Content: cp(d)})
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Id < ans[j].Id })
	return ans, nil
}

func (m *Store) EnsureCollection(string, [][]string) error { return nil }

func (m *Store) GetOrganizationByName(name string) (organization.Organization, error) {
	for _, o := range m.Orgs {
		if o.Name == name {
			return o, nil
		}
	}
	return organization.Organization{}, errors.New("not found")
}

func (m *Store) GetOrganization(id string) (organization.Organization, error) {
	return m.Orgs[id], nil
}

func (m *Store) GetProjectByName(orgID, name string) (project.Project, error) {
	for _, p := range m.Projects {
		if p.OrgID == orgID && p.Name == name {
			return p, nil
		}
	}
	return project.Project{}, errors.New("not found")
}

func (m *Store) GetProject(id string) (project.Project, error) { return m.Projects[id], nil }
func (m *Store) GetUser(id string) (user.User, error)          { return m.Users[id], nil }

func (m *Store) GetUserByIdentity(provider, id string) (user.User, error) {
	for _, u := range m.Users {
		if i, ok := u.Identities[provider]; ok && i.ID == id {
			return u, nil
		}
	}
	return user.User{}, errors.New("not found")
}

// New returns a store with the organization acme (manager mgr, members
// dev and out) and its projects web (member dev) and api.
func New() *Store {
	s := &Store{Docs: map[string]map[string]map[string]interface{}{},
		Orgs:     map[string]organization.Organization{},
		Projects: map[string]project.Project{},
		Users:    map[string]user.User{}}
	s.Orgs["o1"] = organization.Organization{ID: "o1", Name: "acme", Managers: []string{"mgr"}, Members: []string{"mgr", "dev", "out"}}
	s.Projects["p1"] = project.Project{ID: "p1", OrgID: "o1", Name: "web", Members: []string{"dev"}}
	s.Projects["p2"] = project.Project{ID: "p2", OrgID: "o1", Name: "api"}
	s.Users["mgr"] = user.User{ID: "mgr", Name: "mgr"}
	s.Users["dev"] = user.User{ID: "dev", Name: "dev"}
	s.Users["out"] = user.User{ID: "out", Name: "out"}
	return s
}
