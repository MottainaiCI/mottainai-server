/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	"github.com/MottainaiCI/mottainai-server/pkg/artefact"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func setTaskID(t *agenttasks.Task, id string) { t.ID = id }

func (d *Database) IndexTask() {
	d.AddIndex(TaskColl, []string{"status"})
	d.AddIndex(TaskColl, []string{"queue"})
	d.AddIndex(TaskColl, []string{"result"})
	d.AddIndex(TaskColl, []string{"owner_id"})
	d.AddIndex(TaskColl, []string{"node_id"})
	d.AddIndex(TaskColl, []string{"result", "status"})
}

func (d *Database) InsertTask(t *agenttasks.Task) (string, error) {
	return d.CreateTask(t.ToMap())
}

func (d *Database) CreateTask(t map[string]interface{}) (string, error) {
	return d.InsertDoc(TaskColl, t)
}

// DeleteTask removes the task and the related artefact documents.
// NOTE: filesystem cleanup is done by the caller (blobstore backend).
func (d *Database) DeleteTask(config *setting.Config, docID string) error {
	if _, err := d.GetTask(config, docID); err != nil {
		return err
	}
	artefacts, err := d.GetTaskArtefacts(docID)
	if err != nil {
		return err
	}
	for _, a := range artefacts {
		d.DeleteArtefact(a.ID)
	}
	return d.DeleteDoc(TaskColl, docID)
}

func (d *Database) UpdateTask(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(TaskColl, docID, t)
}

func (d *Database) GetTask(config *setting.Config, docID string) (agenttasks.Task, error) {
	doc, err := d.GetDoc(TaskColl, docID)
	if err != nil {
		return agenttasks.Task{}, err
	}
	t := agenttasks.NewTaskFromMap(doc)
	t.ID = docID
	return t, nil
}

// taskStatusFilter maps the GetTaskByStatus status to a filter.
func taskStatusFilter(status string) (bson.M, error) {
	switch status {
	case "running", "waiting", "stop", "stopped":
		return bson.M{"status": status}, nil
	case "error", "failed", "success":
		return bson.M{"result": status}, nil
	}
	return nil, errors.New("No valid status supplied")
}

// todo: deprecate
func (d *Database) GetTaskByStatus(config *setting.Config, status string) ([]agenttasks.Task, error) {
	filter, err := taskStatusFilter(status)
	if err != nil {
		return nil, err
	}
	return findAs(d, TaskColl, filter, nil, agenttasks.NewTaskFromMap, setTaskID)
}

func (d *Database) GetTaskArtefacts(id string) ([]artefact.Artefact, error) {
	return d.artefactsBy("task", id)
}

func (d *Database) ListTasks() []dbcommon.DocItem {
	return d.ListDocs(TaskColl)
}

func (d *Database) AllTasks(config *setting.Config) []agenttasks.Task {
	return allAs(d, TaskColl, nil, agenttasks.NewTaskFromMap, setTaskID)
}

func (d *Database) filteredTasks(filter bson.M, f dbcommon.TaskFilter) (res dbcommon.TaskResult, err error) {
	tasks, err := findAs(d, TaskColl, filter, taskFilterOptions(f),
		agenttasks.NewTaskFromMap, setTaskID)
	if err != nil {
		return res, err
	}
	total, err := d.Count(TaskColl, filter)
	if err != nil {
		return res, err
	}
	res.Tasks = tasks
	res.Total = total
	return res, nil
}

func (d *Database) AllTasksFiltered(config *setting.Config, f dbcommon.TaskFilter) (dbcommon.TaskResult, error) {
	return d.filteredTasks(taskFilterQuery(f), f)
}

func (d *Database) AllNodeTask(config *setting.Config, id string) ([]agenttasks.Task, error) {
	return findAs(d, TaskColl, bson.M{"node_id": id}, nil,
		agenttasks.NewTaskFromMap, setTaskID)
}

// AllUserTask returns the tasks owned by the user id and the tasks of
// the projects in input.
func (d *Database) AllUserTask(config *setting.Config, id string, projectIDs []string) ([]agenttasks.Task, error) {
	return findAs(d, TaskColl, userTaskQuery(bson.M{}, id, projectIDs), nil,
		agenttasks.NewTaskFromMap, setTaskID)
}

// AllUserFiltered is AllUserTask applying the filters, sorting and
// pagination of the TaskFilter.
func (d *Database) AllUserFiltered(config *setting.Config, id string, projectIDs []string, f dbcommon.TaskFilter) (dbcommon.TaskResult, error) {
	return d.filteredTasks(userTaskQuery(taskFilterQuery(f), id, projectIDs), f)
}

func (d *Database) GetTaskMetrics() (map[string]interface{}, error) {
	statusRes, err := d.CollectCount(TaskColl, "status")
	if err != nil {
		return nil, err
	}
	resultRes, err := d.CollectCount(TaskColl, "result")
	if err != nil {
		return nil, err
	}
	total, err := d.Count(TaskColl, nil)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"status": statusRes,
		"result": resultRes,
		"total":  total,
	}, nil
}
