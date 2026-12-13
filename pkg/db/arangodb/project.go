/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"context"
	"fmt"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"

	arango "github.com/arangodb/go-driver"
)

var ProjectColl = "Projects"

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

// queryProjects executes an AQL query with bind variables.
func (d *Database) queryProjects(query string, vars map[string]interface{}) ([]project.Project, error) {
	ans := []project.Project{}
	ctx := context.Background()
	cursor, err := d.DB().Query(ctx, query, vars)
	if err != nil {
		return ans, err
	}
	defer cursor.Close()
	for {
		doc := map[string]interface{}{}
		meta, err := cursor.ReadDocument(ctx, &doc)
		if arango.IsNoMoreDocuments(err) {
			break
		} else if err != nil {
			return ans, err
		}
		p := project.NewFromMap(doc)
		p.ID = meta.Key
		ans = append(ans, p)
	}
	return ans, nil
}

func (d *Database) GetProjectByName(orgID, name string) (project.Project, error) {
	res, err := d.queryProjects(
		`FOR p IN @@coll FILTER p.organization_id == @org AND p.name == @name RETURN p`,
		map[string]interface{}{"@coll": ProjectColl, "org": orgID, "name": name},
	)
	if err != nil {
		return project.Project{}, err
	}
	if len(res) == 0 {
		return project.Project{}, fmt.Errorf("project %s not found", name)
	}
	return res[0], nil
}

func (d *Database) GetProjectsByOrg(orgID string) ([]project.Project, error) {
	return d.queryProjects(
		`FOR p IN @@coll FILTER p.organization_id == @org SORT p.name RETURN p`,
		map[string]interface{}{"@coll": ProjectColl, "org": orgID},
	)
}

func (d *Database) ListProjects() []dbcommon.DocItem {
	return d.ListDocs(ProjectColl)
}

func (d *Database) AllProjects() []project.Project {
	res, err := d.queryProjects(`FOR p IN @@coll SORT p.name RETURN p`,
		map[string]interface{}{"@coll": ProjectColl})
	if err != nil {
		return []project.Project{}
	}
	return res
}
