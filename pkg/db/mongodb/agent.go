/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const AgentTokenColl = "AgentTokens"

func setAgentTokenID(t *nodes.AgentToken, id string) { t.ID = id }

func (d *Database) IndexAgent() {
	d.AddIndex(AgentTokenColl, []string{"organization_id"})
	d.AddIndex(NodeColl, []string{"organization_id"})
	d.AddIndex(NodeColl, []string{"token_id"})
}

// GetAgentToken returns nil without error if the token doesn't exist.
func (d *Database) GetAgentToken(id string) (*nodes.AgentToken, error) {
	doc, err := d.GetDoc(AgentTokenColl, id)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	t := nodes.NewAgentTokenFromMap(doc)
	t.ID = id
	return &t, nil
}

func (d *Database) UpsertAgentToken(t *nodes.AgentToken) error {
	if t == nil || t.ID == "" || t.OrgID == "" {
		return errors.New("invalid agent token")
	}
	return d.RestoreDoc(AgentTokenColl, t.ID, t.ToMap())
}

// TouchAgentToken updates only the last usage of the token, without
// overwriting the changes of the administrators (e.g. revoke).
func (d *Database) TouchAgentToken(id, lastUsed string) error {
	return d.UpdateDoc(AgentTokenColl, id, map[string]interface{}{"last_used": lastUsed})
}

func (d *Database) DeleteAgentToken(id string) error {
	return d.DeleteDoc(AgentTokenColl, id)
}

func (d *Database) GetAgentTokensByOrg(orgID string) ([]nodes.AgentToken, error) {
	ans, err := findAs(d, AgentTokenColl, bson.M{"organization_id": orgID}, sortBy("name"),
		nodes.NewAgentTokenFromMap, setAgentTokenID)
	if ans == nil {
		ans = []nodes.AgentToken{}
	}
	return ans, err
}

// UpsertNode stores the node with the id nodes.NodeDocID(token, nodeid).
func (d *Database) UpsertNode(n *nodes.Node) error {
	if n == nil || n.TokenID == "" || n.NodeID == "" {
		return errors.New("invalid node")
	}
	n.ID = nodes.NodeDocID(n.TokenID, n.NodeID)
	return d.RestoreDoc(NodeColl, n.ID, n.ToMap())
}

func (d *Database) GetNodesByOrg(orgID string) ([]nodes.Node, error) {
	ans, err := findAs(d, NodeColl, bson.M{"organization_id": orgID}, sortBy("hostname"),
		nodes.NewNodeFromMap, setNodeID)
	if ans == nil {
		ans = []nodes.Node{}
	}
	return ans, err
}

func (d *Database) GetNodesByToken(tokenID string) ([]nodes.Node, error) {
	ans, err := findAs(d, NodeColl, bson.M{"token_id": tokenID}, sortBy("hostname"),
		nodes.NewNodeFromMap, setNodeID)
	if ans == nil {
		ans = []nodes.Node{}
	}
	return ans, err
}
