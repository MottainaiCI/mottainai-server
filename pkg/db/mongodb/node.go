/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	"github.com/MottainaiCI/mottainai-server/pkg/nodes"
)

func setNodeID(n *nodes.Node, id string) { n.ID = id }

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
	return t, nil
}

func (d *Database) ListNodes() []dbcommon.DocItem {
	return d.ListDocs(NodeColl)
}

func (d *Database) AllNodes() []nodes.Node {
	return allAs(d, NodeColl, nil, nodes.NewNodeFromMap, setNodeID)
}
