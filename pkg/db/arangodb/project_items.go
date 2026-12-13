/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func (d *Database) IndexProjectItems() {
	d.AddIndex(TaskColl, []string{"project_id"})
	d.AddIndex(PipelinesColl, []string{"project_id"})
}

// GetTasksByProject returns the tasks of the project (newest first).
func (d *Database) GetTasksByProject(projectID string) ([]agenttasks.Task, error) {
	ans := []agenttasks.Task{}
	err := d.query(`FOR t IN @@coll FILTER t.project_id == @project SORT t.created_time DESC RETURN t`,
		map[string]interface{}{"@coll": TaskColl, "project": projectID},
		func(key string, doc map[string]interface{}) {
			t := agenttasks.NewTaskFromMap(doc)
			t.ID = key
			ans = append(ans, t)
		})
	return ans, err
}

// GetPipelinesByProject returns the pipelines of the project (newest first).
func (d *Database) GetPipelinesByProject(projectID string) ([]agenttasks.Pipeline, error) {
	ans := []agenttasks.Pipeline{}
	err := d.query(`FOR p IN @@coll FILTER p.project_id == @project SORT p.created_time DESC RETURN p`,
		map[string]interface{}{"@coll": PipelinesColl, "project": projectID},
		func(key string, doc map[string]interface{}) {
			p := agenttasks.NewPipelineFromMap(doc)
			p.ID = key
			ans = append(ans, p)
		})
	return ans, err
}
