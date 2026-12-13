/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"errors"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"

	arango "github.com/arangodb/go-driver"
)

var AgentTokenColl = "AgentTokens"

func (d *Database) IndexAgent() {
	d.AddIndex(AgentTokenColl, []string{"organization_id"})
	d.AddIndex(NodeColl, []string{"organization_id"})
	d.AddIndex(NodeColl, []string{"token_id"})
}

func (d *Database) upsertKey(coll, key string, doc map[string]interface{}) error {
	if _, err := d.UseCol(coll); err != nil {
		return err
	}
	doc["_key"] = key
	return d.query(`UPSERT { _key: @key } INSERT @doc REPLACE @doc IN @@coll`,
		map[string]interface{}{"@coll": coll, "key": key, "doc": doc},
		func(string, map[string]interface{}) {})
}

// GetAgentToken returns nil without error if the token doesn't exist.
func (d *Database) GetAgentToken(id string) (*nodes.AgentToken, error) {
	doc, err := d.GetDoc(AgentTokenColl, id)
	if err != nil {
		if arango.IsNotFound(err) {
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
	return d.upsertKey(AgentTokenColl, t.ID, t.ToMap())
}

// TouchAgentToken updates only the last usage of the token, without
// overwriting the changes of the administrators (e.g. revoke).
func (d *Database) TouchAgentToken(id, lastUsed string) error {
	return d.UpdateDoc(AgentTokenColl, id, map[string]interface{}{"last_used": lastUsed})
}

func (d *Database) DeleteAgentToken(id string) error {
	err := d.DeleteDoc(AgentTokenColl, id)
	if err != nil && arango.IsNotFound(err) {
		return nil
	}
	return err
}

func (d *Database) GetAgentTokensByOrg(orgID string) ([]nodes.AgentToken, error) {
	ans := []nodes.AgentToken{}
	err := d.query(`FOR t IN @@coll FILTER t.organization_id == @org SORT t.name RETURN t`,
		map[string]interface{}{"@coll": AgentTokenColl, "org": orgID},
		func(key string, doc map[string]interface{}) {
			t := nodes.NewAgentTokenFromMap(doc)
			t.ID = key
			ans = append(ans, t)
		})
	return ans, err
}

// UpsertNode stores the node with the id nodes.NodeDocID(token, nodeid).
func (d *Database) UpsertNode(n *nodes.Node) error {
	if n == nil || n.TokenID == "" || n.NodeID == "" {
		return errors.New("invalid node")
	}
	n.ID = nodes.NodeDocID(n.TokenID, n.NodeID)
	return d.upsertKey(NodeColl, n.ID, n.ToMap())
}

func (d *Database) nodesBy(field, value string) ([]nodes.Node, error) {
	ans := []nodes.Node{}
	err := d.query(`FOR n IN @@coll FILTER n[@field] == @value SORT n.hostname RETURN n`,
		map[string]interface{}{"@coll": NodeColl, "field": field, "value": value},
		func(key string, doc map[string]interface{}) {
			n := nodes.NewNodeFromMap(doc)
			n.ID = key
			ans = append(ans, n)
		})
	return ans, err
}

func (d *Database) GetNodesByOrg(orgID string) ([]nodes.Node, error) {
	return d.nodesBy("organization_id", orgID)
}

func (d *Database) GetNodesByToken(tokenID string) ([]nodes.Node, error) {
	return d.nodesBy("token_id", tokenID)
}
