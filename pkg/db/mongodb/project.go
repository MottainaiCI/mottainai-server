/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"fmt"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func setProjectID(p *project.Project, id string) { p.ID = id }

func (d *Database) IndexProject() {
	d.AddIndex(ProjectColl, []string{"organization_id", "name"})
}

func (d *Database) InsertProject(p *project.Project) (string, error) {
	return d.CreateProject(p.ToMap())
}

func (d *Database) CreateProject(t map[string]interface{}) (string, error) {
	return d.InsertDoc(ProjectColl, t)
}

func (d *Database) DeleteProject(docID string) error {
	return d.DeleteDoc(ProjectColl, docID)
}

func (d *Database) UpdateProject(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(ProjectColl, docID, t)
}

func (d *Database) GetProject(docID string) (project.Project, error) {
	doc, err := d.GetDoc(ProjectColl, docID)
	if err != nil {
		return project.Project{}, err
	}
	p := project.NewFromMap(doc)
	p.ID = docID
	return p, nil
}

func (d *Database) GetProjectByName(orgID, name string) (project.Project, error) {
	res, err := findAs(d, ProjectColl,
		bson.M{"organization_id": orgID, "name": name}, nil,
		project.NewFromMap, setProjectID)
	if err != nil {
		return project.Project{}, err
	}
	if len(res) == 0 {
		return project.Project{}, fmt.Errorf("project %s not found", name)
	}
	return res[0], nil
}

func (d *Database) GetProjectsByOrg(orgID string) ([]project.Project, error) {
	res, err := findAs(d, ProjectColl, bson.M{"organization_id": orgID},
		sortBy("name"), project.NewFromMap, setProjectID)
	if res == nil {
		res = []project.Project{}
	}
	return res, err
}

func (d *Database) ListProjects() []dbcommon.DocItem {
	return d.ListDocs(ProjectColl)
}

func (d *Database) AllProjects() []project.Project {
	return allAs(d, ProjectColl, sortBy("name"), project.NewFromMap, setProjectID)
}
