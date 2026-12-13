/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"encoding/json"
	"errors"
	"fmt"
	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	"sort"
	"sync"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	webhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"
)

var errMissing = errors.New("document not found")

// memStore is an in-memory Store used by the tests.
type memStore struct {
	mu       sync.Mutex
	seq      int
	users    map[string]user.User
	secrets  map[string]secret.Secret
	docs     map[string]map[string]map[string]interface{}
	webhooks map[string]webhook.WebHook
	orgs     map[string]organization.Organization
	projects map[string]project.Project
	acls     map[string]acl.ResourceACL

	agentTokens map[string]nodes.AgentToken
	nodes       map[string]nodes.Node
	nodeQueues  map[string]queues.NodeQueues
}

var _ Store = &memStore{}

func newMemStore() *memStore {
	return &memStore{
		users:    map[string]user.User{},
		secrets:  map[string]secret.Secret{},
		docs:     map[string]map[string]map[string]interface{}{},
		webhooks: map[string]webhook.WebHook{},
		orgs:     map[string]organization.Organization{},
		projects: map[string]project.Project{},
		acls:     map[string]acl.ResourceACL{},

		agentTokens: map[string]nodes.AgentToken{},
		nodes:       map[string]nodes.Node{},
		nodeQueues:  map[string]queues.NodeQueues{},
	}
}

func (s *memStore) nextID() string {
	s.seq++
	return fmt.Sprintf("%024x", s.seq)
}

// merge applies the fields of the map to the document via JSON.
func merge(doc interface{}, fields map[string]interface{}) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	m := map[string]interface{}{}
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	for k, v := range fields {
		m[k] = v
	}
	if data, err = json.Marshal(m); err != nil {
		return err
	}
	return json.Unmarshal(data, doc)
}

func get[T any](s *memStore, m map[string]T, id string) (T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := m[id]
	if !ok {
		var zero T
		return zero, errMissing
	}
	return v, nil
}

func (s *memStore) addUser(u user.User) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	u.ID = s.nextID()
	s.users[u.ID] = u
	return u.ID
}

func (s *memStore) addSecret(sec secret.Secret) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	sec.ID = s.nextID()
	s.secrets[sec.ID] = sec
	return sec.ID
}

func (s *memStore) GetUser(id string) (user.User, error) { return get(s, s.users, id) }
func (s *memStore) UpdateUser(id string, t map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return errMissing
	}
	if err := merge(&u, t); err != nil {
		return err
	}
	u.ID = id
	s.users[id] = u
	return nil
}

func (s *memStore) GetSecret(id string) (secret.Secret, error) { return get(s, s.secrets, id) }
func (s *memStore) GetUserByName(name string) (user.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if u.Name == name {
			return u, nil
		}
	}
	return user.User{}, errMissing
}
func (s *memStore) GetWebHook(id string) (webhook.WebHook, error) { return get(s, s.webhooks, id) }

func (s *memStore) InsertOrganization(o *organization.Organization) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := *o
	c.ID = s.nextID()
	s.orgs[c.ID] = c
	return c.ID, nil
}

func (s *memStore) UpdateOrganization(id string, t map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orgs[id]
	if !ok {
		return errMissing
	}
	if err := merge(&o, t); err != nil {
		return err
	}
	o.ID = id
	s.orgs[id] = o
	return nil
}

func (s *memStore) DeleteOrganization(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.orgs, id)
	return nil
}

func (s *memStore) GetOrganizationByName(name string) (organization.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.orgs {
		if o.Name == name {
			return o, nil
		}
	}
	return organization.Organization{}, errMissing
}

func (s *memStore) AllOrganizations() []organization.Organization {
	s.mu.Lock()
	defer s.mu.Unlock()
	ans := []organization.Organization{}
	for _, o := range s.orgs {
		ans = append(ans, o)
	}
	return ans
}

func (s *memStore) InsertProject(p *project.Project) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := *p
	c.ID = s.nextID()
	s.projects[c.ID] = c
	return c.ID, nil
}

func (s *memStore) UpdateProject(id string, t map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return errMissing
	}
	if err := merge(&p, t); err != nil {
		return err
	}
	p.ID = id
	s.projects[id] = p
	return nil
}

func (s *memStore) DeleteProject(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.projects, id)
	return nil
}

func (s *memStore) GetProjectByName(orgID, name string) (project.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.projects {
		if p.OrgID == orgID && p.Name == name {
			return p, nil
		}
	}
	return project.Project{}, errMissing
}

func (s *memStore) GetProjectsByOrg(orgID string) ([]project.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ans := []project.Project{}
	for _, p := range s.projects {
		if p.OrgID == orgID {
			ans = append(ans, p)
		}
	}
	return ans, nil
}

// Generic documents (dbcommon.DocumentStore).

func copyDoc(d map[string]interface{}) map[string]interface{} {
	data, _ := json.Marshal(d)
	ans := map[string]interface{}{}
	json.Unmarshal(data, &ans)
	return ans
}

func (s *memStore) GetDocument(coll, id string) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.docs[coll][id]; ok {
		return copyDoc(d), nil
	}
	return nil, nil
}

func (s *memStore) PutDocument(coll, id string, doc map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.docs[coll] == nil {
		s.docs[coll] = map[string]map[string]interface{}{}
	}
	s.docs[coll][id] = copyDoc(doc)
	return nil
}

func (s *memStore) InsertDocument(coll, id string, doc map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.docs[coll][id]; ok {
		return dbcommon.ErrDuplicate
	}
	if s.docs[coll] == nil {
		s.docs[coll] = map[string]map[string]interface{}{}
	}
	s.docs[coll][id] = copyDoc(doc)
	return nil
}

func (s *memStore) DeleteDocument(coll, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.docs[coll], id)
	return nil
}

func (s *memStore) FindDocuments(coll string, filter dbcommon.Filter, sortField string) ([]dbcommon.DocItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ans := []dbcommon.DocItem{}
	for id, d := range s.docs[coll] {
		match := true
		for k, v := range filter {
			if l, ok := v.([]string); ok {
				found := false
				for _, e := range l {
					if fmt.Sprint(d[k]) == e {
						found = true
					}
				}
				match = match && found
			} else if fmt.Sprint(d[k]) != fmt.Sprint(v) {
				match = false
			}
		}
		if match {
			ans = append(ans, dbcommon.DocItem{Id: id, Content: copyDoc(d)})
		}
	}
	sort.Slice(ans, func(i, j int) bool {
		if sortField != "" {
			a := fmt.Sprint(ans[i].Content.(map[string]interface{})[sortField])
			b := fmt.Sprint(ans[j].Content.(map[string]interface{})[sortField])
			if a != b {
				return a < b
			}
		}
		return ans[i].Id < ans[j].Id
	})
	return ans, nil
}

func (s *memStore) EnsureCollection(string, [][]string) error { return nil }

func (s *memStore) GetOrganization(id string) (organization.Organization, error) {
	return get(s, s.orgs, id)
}

func (s *memStore) GetProject(id string) (project.Project, error) {
	return get(s, s.projects, id)
}

func (s *memStore) GetResourceACL(kind acl.Kind, resource string) (*acl.ResourceACL, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.acls[acl.DocID(kind, resource)]
	if !ok {
		return nil, nil
	}
	return &a, nil
}

func (s *memStore) UpsertResourceACL(a *acl.ResourceACL) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.ID = acl.DocID(a.Kind, a.Resource)
	s.acls[a.ID] = *a
	return nil
}

func (s *memStore) DeleteResourceACL(kind acl.Kind, resource string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.acls, acl.DocID(kind, resource))
	return nil
}

func (s *memStore) GetResourceACLsByOrg(orgID string) ([]acl.ResourceACL, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ans := []acl.ResourceACL{}
	for _, a := range s.acls {
		if a.OrgID == orgID {
			ans = append(ans, a)
		}
	}
	return ans, nil
}

func (s *memStore) GetAgentToken(id string) (*nodes.AgentToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.agentTokens[id]
	if !ok {
		return nil, nil
	}
	return &t, nil
}

func (s *memStore) UpsertAgentToken(t *nodes.AgentToken) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.ID == "" || t.OrgID == "" {
		return errors.New("invalid agent token")
	}
	s.agentTokens[t.ID] = *t
	return nil
}

func (s *memStore) DeleteAgentToken(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.agentTokens, id)
	return nil
}

func (s *memStore) GetAgentTokensByOrg(orgID string) ([]nodes.AgentToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ans := []nodes.AgentToken{}
	for _, t := range s.agentTokens {
		if t.OrgID == orgID {
			ans = append(ans, t)
		}
	}
	return ans, nil
}

func (s *memStore) GetNode(id string) (nodes.Node, error) { return get(s, s.nodes, id) }

func (s *memStore) UpsertNode(n *nodes.Node) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n.TokenID == "" || n.NodeID == "" {
		return errors.New("invalid node")
	}
	n.ID = nodes.NodeDocID(n.TokenID, n.NodeID)
	s.nodes[n.ID] = *n
	return nil
}

func (s *memStore) DeleteNode(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.nodes, id)
	return nil
}

func (s *memStore) nodesBy(match func(n nodes.Node) bool) []nodes.Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	ans := []nodes.Node{}
	for _, n := range s.nodes {
		if match(n) {
			ans = append(ans, n)
		}
	}
	return ans
}

func (s *memStore) GetNodesByOrg(orgID string) ([]nodes.Node, error) {
	return s.nodesBy(func(n nodes.Node) bool { return n.OrgID == orgID }), nil
}

func (s *memStore) GetNodesByToken(tokenID string) ([]nodes.Node, error) {
	return s.nodesBy(func(n nodes.Node) bool { return n.TokenID == tokenID }), nil
}

func (s *memStore) addNodeQueues(nq queues.NodeQueues) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	nq.ID = s.nextID()
	s.nodeQueues[nq.ID] = nq
	return nq.ID
}

func (s *memStore) GetNodeQueuesByKey(akey, nodeid string) (queues.NodeQueues, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, nq := range s.nodeQueues {
		if nq.AgentKey == akey && nq.NodeId == nodeid {
			return nq, nil
		}
	}
	return queues.NodeQueues{}, nil
}

func (s *memStore) DeleteNodeQueues(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.nodeQueues, id)
	return nil
}
