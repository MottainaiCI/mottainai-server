/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func setPipelineID(p *agenttasks.Pipeline, id string) { p.ID = id }

func (d *Database) IndexPipeline() {
	d.AddIndex(PipelinesColl, []string{"status"})
	d.AddIndex(PipelinesColl, []string{"result"})
	d.AddIndex(PipelinesColl, []string{"result", "status"})
	d.AddIndex(PipelinesColl, []string{"owner_id"})
}

func (d *Database) InsertPipeline(t *agenttasks.Pipeline) (string, error) {
	return d.CreatePipeline(t.ToMap(false))
}

func (d *Database) CreatePipeline(t map[string]interface{}) (string, error) {
	return d.InsertDoc(PipelinesColl, t)
}

func (d *Database) ClonePipeline(config *setting.Config, t string) (string, error) {
	p, err := d.GetPipeline(config, t)
	if err != nil {
		return "", err
	}
	return d.InsertPipeline(&p)
}

func (d *Database) DeletePipeline(docID string) error {
	return d.DeleteDoc(PipelinesColl, docID)
}

func (d *Database) AllUserPipelines(config *setting.Config, id string) ([]agenttasks.Pipeline, error) {
	res, err := findAs(d, PipelinesColl, bson.M{"owner_id": id}, nil,
		agenttasks.NewPipelineFromMap, setPipelineID)
	if err != nil {
		return []agenttasks.Pipeline{}, err
	}
	return res, nil
}

func (d *Database) UpdatePipeline(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(PipelinesColl, docID, t)
}

func (d *Database) GetPipeline(config *setting.Config, docID string) (agenttasks.Pipeline, error) {
	doc, err := d.GetDoc(PipelinesColl, docID)
	if err != nil {
		return agenttasks.Pipeline{}, err
	}
	t := agenttasks.NewPipelineFromMap(doc)
	t.ID = docID
	return t, nil
}

func (d *Database) ListPipelines() []dbcommon.DocItem {
	return d.ListDocs(PipelinesColl)
}

func (d *Database) AllPipelines(config *setting.Config) []agenttasks.Pipeline {
	return allAs(d, PipelinesColl, nil, agenttasks.NewPipelineFromMap, setPipelineID)
}
