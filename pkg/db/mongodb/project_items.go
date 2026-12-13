/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (d *Database) IndexProjectItems() {
	d.AddIndex(TaskColl, []string{"project_id"})
	d.AddIndex(PipelinesColl, []string{"project_id"})
}

func newestFirst() *options.FindOptionsBuilder {
	return options.Find().SetSort(bson.D{{Key: "created_time", Value: -1}})
}

// GetTasksByProject returns the tasks of the project (newest first).
func (d *Database) GetTasksByProject(projectID string) ([]agenttasks.Task, error) {
	ans, err := findAs(d, TaskColl, bson.M{"project_id": projectID}, newestFirst(),
		agenttasks.NewTaskFromMap, setTaskID)
	if ans == nil {
		ans = []agenttasks.Task{}
	}
	return ans, err
}

// GetPipelinesByProject returns the pipelines of the project (newest first).
func (d *Database) GetPipelinesByProject(projectID string) ([]agenttasks.Pipeline, error) {
	ans, err := findAs(d, PipelinesColl, bson.M{"project_id": projectID}, newestFirst(),
		agenttasks.NewPipelineFromMap, setPipelineID)
	if ans == nil {
		ans = []agenttasks.Pipeline{}
	}
	return ans, err
}
