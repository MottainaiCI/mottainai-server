/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"github.com/MottainaiCI/mottainai-server/pkg/artefact"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
)

var ArtefactColl = "Artefacts"

func (d *Database) IndexArtefacts() {
	d.AddIndex(ArtefactColl, []string{"task"})
	d.AddIndex(ArtefactColl, []string{"namespace"})
}

func (d *Database) CreateArtefact(t map[string]interface{}) (string, error) {
	return d.InsertDoc(ArtefactColl, t)
}

func (d *Database) DeleteArtefact(docID string) error {
	return d.DeleteDoc(ArtefactColl, docID)
}

func (d *Database) UpdateArtefact(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(ArtefactColl, docID, t)
}

func (d *Database) GetArtefact(docID string) (artefact.Artefact, error) {
	doc, err := d.GetDoc(ArtefactColl, docID)
	if err != nil {
		return artefact.Artefact{}, err
	}
	t := artefact.NewFromMap(doc)
	t.ID = docID
	return t, err
}

func (d *Database) SearchArtefact(name string) (artefact.Artefact, error) {
	queryResult, err := d.FindDoc("", `FOR c IN `+ArtefactColl+`
    FILTER c.name == "`+name+`"
    RETURN c`)
	if err != nil {
		return artefact.Artefact{}, err
	}
	var res []artefact.Artefact

	// Query result are document IDs
	for id, doc := range queryResult {
		t := artefact.NewFromMap(doc.(map[string]interface{}))
		t.ID = id
		res = append(res, t)
	}
	return res[0], nil
}

func (d *Database) ListArtefacts() []dbcommon.DocItem {
	return d.ListDocs(ArtefactColl)
}

func (d *Database) AllArtefacts() []artefact.Artefact {
	Artefacts_id := make([]artefact.Artefact, 0)

	docs, err := d.FindDoc("", "FOR c IN "+ArtefactColl+" return c")
	if err != nil {
		return []artefact.Artefact{}
	}

	for k, doc := range docs {
		t := artefact.NewFromMap(doc.(map[string]interface{}))
		t.ID = k
		Artefacts_id = append(Artefacts_id, t)
	}

	return Artefacts_id
}
