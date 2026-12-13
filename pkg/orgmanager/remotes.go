/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"sort"

	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
)

// EnsureRemoteCollections creates the collection of the remotes of the
// agents.
func (m *Manager) EnsureRemoteCollections() error {
	return m.Driver.EnsureCollection(nodes.RemotesColl,
		[][]string{{"node_doc_id"}, {"organization_id"}, {"name"}})
}

// SyncNodeRemotes replaces the remotes of a node with the remotes sent
// by the agent at the registration (internal: agents).
func (m *Manager) SyncNodeRemotes(n *nodes.Node, remotes []nodes.Remote) error {
	old, err := dbstore.Find[nodes.Remote](m.Driver, nodes.RemotesColl,
		dbcommon.Filter{"node_doc_id": n.ID}, "")
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	names := []string{}
	for _, r := range remotes {
		if r.Name == "" {
			continue
		}
		r.ID = nodes.RemoteDocID(n.ID, r.Name)
		r.NodeDocID, r.NodeID, r.OrgID, r.TokenID, r.Hostname = n.ID, n.NodeID, n.OrgID, n.TokenID, n.Hostname
		r.UpdatedTime = now()
		if err := dbstore.Put(m.Driver, nodes.RemotesColl, r.ID, r); err != nil {
			return err
		}
		keep[r.ID] = true
		names = append(names, r.Name)
	}
	for _, r := range old {
		if !keep[r.ID] {
			if err := m.Driver.DeleteDocument(nodes.RemotesColl, r.ID); err != nil {
				return err
			}
		}
	}
	sort.Strings(names)
	details := map[string]string{"node": n.NodeID, "hostname": n.Hostname}
	for i, name := range names {
		if i > 20 {
			break
		}
		details["remote."+name] = "1"
	}
	m.audit(&audit.Event{Source: audit.SourceAgent, Action: audit.ActionAgentRemotes, AgentNode: n.NodeID,
		OrgID: n.OrgID, Resource: "agents", ResourceID: n.ID, Details: details})
	return nil
}

// DeleteNodeRemotes removes the remotes of a node.
func (m *Manager) DeleteNodeRemotes(nodeDocID string) error {
	old, err := m.Driver.FindDocuments(nodes.RemotesColl, dbcommon.Filter{"node_doc_id": nodeDocID}, "")
	if err != nil {
		return err
	}
	for _, r := range old {
		if err := m.Driver.DeleteDocument(nodes.RemotesColl, r.Id); err != nil {
			return err
		}
	}
	return nil
}

// ListRemotes returns the remotes of the agents of the organization
// (members), optionally of a node (document id) or with a name.
func (m *Manager) ListRemotes(a Actor, orgName, nodeID, name string) ([]nodes.Remote, error) {
	org, s, err := m.orgForAgents(a, orgName, false)
	if err != nil {
		return nil, err
	}
	f := dbcommon.Filter{"organization_id": org.ID}
	if nodeID != "" {
		if _, err := m.getOrgNode(s, org, nodeID); err != nil {
			return nil, err
		}
		f["node_doc_id"] = nodeID
	}
	if name != "" {
		f["name"] = name
	}
	list, err := dbstore.Find[nodes.Remote](m.Driver, nodes.RemotesColl, f, "name")
	if err != nil {
		return nil, err
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Name != list[j].Name {
			return list[i].Name < list[j].Name
		}
		return list[i].Hostname < list[j].Hostname
	})
	return list, nil
}
