/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	"github.com/MottainaiCI/mottainai-server/pkg/artefact"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func setArtefactID(a *artefact.Artefact, id string) { a.ID = id }

func (d *Database) IndexArtefacts() {
	d.AddIndex(ArtefactColl, []string{"task"})
	d.AddIndex(ArtefactColl, []string{"namespace"})
	d.AddIndex(ArtefactColl, []string{"storage"})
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
	return t, nil
}

func (d *Database) SearchArtefact(name string) (artefact.Artefact, error) {
	res, err := d.artefactsBy("name", name)
	if err != nil {
		return artefact.Artefact{}, err
	}
	if len(res) == 0 {
		return artefact.Artefact{}, errors.New("No artefacts found")
	}
	return res[0], nil
}

func (d *Database) artefactsBy(field, value string) ([]artefact.Artefact, error) {
	return findAs(d, ArtefactColl, bson.M{field: value}, nil,
		artefact.NewFromMap, setArtefactID)
}

func (d *Database) ListArtefacts() []dbcommon.DocItem {
	return d.ListDocs(ArtefactColl)
}

func (d *Database) AllArtefacts() []artefact.Artefact {
	return allAs(d, ArtefactColl, nil, artefact.NewFromMap, setArtefactID)
}
