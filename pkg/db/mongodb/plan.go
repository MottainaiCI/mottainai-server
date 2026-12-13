/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func setPlanID(p *agenttasks.Plan, id string) { p.ID = id }

func (d *Database) IndexPlan() {
	d.AddIndex(PlansColl, []string{"status"})
	d.AddIndex(PlansColl, []string{"result"})
	d.AddIndex(PlansColl, []string{"result", "status"})
}

func (d *Database) InsertPlan(t *agenttasks.Plan) (string, error) {
	return d.CreatePlan(t.ToMap())
}

func (d *Database) CreatePlan(t map[string]interface{}) (string, error) {
	return d.InsertDoc(PlansColl, t)
}

func (d *Database) ClonePlan(config *setting.Config, t string) (string, error) {
	p, err := d.GetPlan(config, t)
	if err != nil {
		return "", err
	}
	return d.InsertPlan(&p)
}

func (d *Database) DeletePlan(docID string) error {
	return d.DeleteDoc(PlansColl, docID)
}

func (d *Database) UpdatePlan(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(PlansColl, docID, t)
}

func (d *Database) GetPlan(config *setting.Config, docID string) (agenttasks.Plan, error) {
	doc, err := d.GetDoc(PlansColl, docID)
	if err != nil {
		return agenttasks.Plan{}, err
	}
	t := agenttasks.NewPlanFromMap(doc)
	t.ID = docID
	return t, nil
}

func (d *Database) ListPlans() []dbcommon.DocItem {
	return d.ListDocs(PlansColl)
}

func (d *Database) AllPlans(config *setting.Config) []agenttasks.Plan {
	return allAs(d, PlansColl, nil, agenttasks.NewPlanFromMap, setPlanID)
}
