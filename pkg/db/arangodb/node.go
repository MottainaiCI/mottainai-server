/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"github.com/MottainaiCI/mottainai-server/pkg/nodes"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
)

var NodeColl = "Nodes"

func (d *Database) IndexNode() {
	d.AddIndex(NodeColl, []string{"nodeid"})
}

func (d *Database) CreateNode(t map[string]interface{}) (string, error) {
	return d.InsertDoc(NodeColl, t)
}
func (d *Database) InsertNode(n *nodes.Node) (string, error) {
	return d.CreateNode(n.ToMap())
}
func (d *Database) DeleteNode(docID string) error {
	return d.DeleteDoc(NodeColl, docID)
}

func (d *Database) UpdateNode(docID string, t map[string]interface{}) error {
	return d.ReplaceDoc(NodeColl, docID, t)
}

func (d *Database) GetNode(docID string) (nodes.Node, error) {
	doc, err := d.GetDoc(NodeColl, docID)
	if err != nil {
		return nodes.Node{}, err
	}
	t := nodes.NewNodeFromMap(doc)
	t.ID = docID
	return t, err
}

func (d *Database) ListNodes() []dbcommon.DocItem {
	return d.ListDocs(NodeColl)
}

func (d *Database) AllNodes() []nodes.Node {
	node_list := make([]nodes.Node, 0)

	docs, err := d.FindDoc("", "FOR c IN "+NodeColl+" return c")
	if err != nil {
		return []nodes.Node{}
	}

	for id, doc := range docs {
		n := nodes.NewNodeFromMap(doc.(map[string]interface{}))
		n.ID = id
		node_list = append(node_list, n)
	}

	return node_list
}
