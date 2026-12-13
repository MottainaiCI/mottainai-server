/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/MottainaiCI/mottainai-server/pkg/artefact"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

var TaskColl = "Tasks"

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

func (d *Database) DeleteTask(config *setting.Config, docID string) error {

	_, err := d.GetTask(config, docID)
	if err != nil {
		return err
	}
	artefacts, err := d.GetTaskArtefacts(docID)
	if err != nil {
		return err
	}
	for _, artefact := range artefacts {
		d.DeleteArtefact(artefact.ID)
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
	return t, err
}

// todo: deprecate
func (d *Database) GetTaskByStatus(config *setting.Config, status string) ([]agenttasks.Task, error) {
	var res []agenttasks.Task

	var query string
	switch status {
	case "running":
		query = `FOR c IN ` + TaskColl + `
			FILTER c.status == "running"
			RETURN c`
	case "waiting":
		query = `FOR c IN ` + TaskColl + `
			FILTER c.status == "waiting"
			RETURN c`
	case "stop":
		query = `FOR c IN ` + TaskColl + `
			FILTER c.status == "stop"
			RETURN c`
	case "stopped":
		query = `FOR c IN ` + TaskColl + `
			FILTER c.status == "stopped"
			RETURN c`
	case "error":
		query = `FOR c IN ` + TaskColl + `
			FILTER c.result == "error"
			RETURN c`
	case "failed":
		query = `FOR c IN ` + TaskColl + `
			FILTER c.result == "failed"
			RETURN c`
	case "success":
		query = `FOR c IN ` + TaskColl + `
			FILTER c.result == "success"
			RETURN c`
	default:
		return res, errors.New("No valid status supplied")
	}

	queryResult, err := d.FindDoc("", query)
	if err != nil {
		return res, err
	}

	// Query result are document IDs
	for id, v := range queryResult {
		t := agenttasks.NewTaskFromMap(v.(map[string]interface{}))
		t.ID = id
		res = append(res, t)
	}
	return res, nil

}

func (d *Database) GetTaskArtefacts(id string) ([]artefact.Artefact, error) {

	queryResult, err := d.FindDoc("", `FOR c IN `+ArtefactColl+`
		FILTER c.task == "`+id+`"
		RETURN c`)

	var res []artefact.Artefact
	if err != nil {
		return res, err
	}

	// Query result are document IDs
	for id, v := range queryResult {
		t := artefact.NewFromMap(v.(map[string]interface{}))
		t.ID = id
		res = append(res, t)
	}
	return res, nil
}

func (d *Database) ListTasks() []dbcommon.DocItem {
	return d.ListDocs(TaskColl)
}

func (d *Database) AllTasks(config *setting.Config) []agenttasks.Task {
	tasks_id := make([]agenttasks.Task, 0)
	docs, err := d.FindDoc("", "FOR c IN "+TaskColl+" return c")
	if err != nil {
		return tasks_id
	}

	for k, v := range docs {
		t := agenttasks.NewTaskFromMap(v.(map[string]interface{}))
		t.ID = k
		tasks_id = append(tasks_id, t)
	}

	return tasks_id
}

func (d *Database) AllTasksFiltered(config *setting.Config, f dbcommon.TaskFilter) (res dbcommon.TaskResult, err error) {
	sortClause := fmt.Sprintf("SORT c.%s %s", f.Sort, f.SortOrder)

	filters := []string{}
	filtersOpts := ""

	if f.Status != "" {
		filters = append(filters, fmt.Sprintf("c.status == \"%s\"", f.Status))
	}

	if f.Result != "" {
		filters = append(filters, fmt.Sprintf("c.result == \"%s\"", f.Result))
	}

	if f.Image != "" {
		filters = append(filters, "c.image LIKE \"%"+f.Image+"%\"")
	}

	if f.ID != "" {
		filters = append(filters, "c._key LIKE \"%"+f.ID+"%\"")
	}

	if f.Name != "" {
		filters = append(filters, "c.name LIKE \"%"+f.Name+"%\"")
	}

	if len(filters) > 0 {
		filtersOpts = "FILTER " + strings.Join(filters, " && ")
	}

	queryPrefix :=
		fmt.Sprintf(
			"FOR c IN %s %s",
			TaskColl,
			filtersOpts,
		)

	query := fmt.Sprintf("%s %s LIMIT %d, %d RETURN c",
		queryPrefix, sortClause,
		f.PageIndex*f.PageSize, f.PageSize)

	docs, err := d.FindDocSorted(query)
	if err != nil {
		return res, err
	}

	countRes, err := d.FindDocSorted(
		fmt.Sprintf("%s COLLECT WITH COUNT INTO length RETURN length", queryPrefix))

	var tasks []agenttasks.Task
	for _, v := range docs {
		doc := v.(map[string]interface{})
		t := agenttasks.NewTaskFromMap(doc)
		t.ID = doc["_key"].(string)
		tasks = append(tasks, t)
	}

	res.Tasks = tasks
	if i, ok := countRes[0].(float64); ok {
		res.Total = int(i)
	}

	return res, nil
}

func (d *Database) AllNodeTask(config *setting.Config, id string) ([]agenttasks.Task, error) {
	queryResult, err := d.FindDoc("", `FOR c IN `+TaskColl+`
		FILTER c.node_id == "`+id+`"
		RETURN c`)

	var res []agenttasks.Task
	if err != nil {
		return res, err
	}

	// Query result are document IDs
	for k, v := range queryResult {
		t := agenttasks.NewTaskFromMap(v.(map[string]interface{}))
		t.ID = k
		res = append(res, t)
	}
	return res, nil

}

// userTaskFilter is the AQL filter of the tasks visible to the user:
// the tasks owned by the user and the tasks of the projects in input.
const userTaskFilter = `FILTER c.owner_id == @uid OR (LENGTH(@pids) > 0 AND c.project_id IN @pids)`

func (d *Database) AllUserTask(config *setting.Config, id string, projectIDs []string) ([]agenttasks.Task, error) {
	if projectIDs == nil {
		projectIDs = []string{}
	}
	queryResult, err := d.FindDocBind(`FOR c IN `+TaskColl+` `+userTaskFilter+` RETURN c`,
		map[string]interface{}{"uid": id, "pids": projectIDs})

	var res []agenttasks.Task
	if err != nil {
		return res, err
	}

	// Query result are document IDs
	for id, v := range queryResult {
		t := agenttasks.NewTaskFromMap(v.(map[string]interface{}))
		t.ID = id
		res = append(res, t)
	}
	return res, nil
}

// countBind runs a query that returns a single number.
func (d *Database) countBind(query string, bindVars map[string]interface{}) (int, error) {
	ctx := context.Background()
	cursor, err := d.DB().Query(ctx, query, bindVars)
	if err != nil {
		return 0, err
	}
	defer cursor.Close()
	var n int
	if _, err := cursor.ReadDocument(ctx, &n); err != nil {
		return 0, err
	}
	return n, nil
}

var aqlSortField = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (d *Database) AllUserFiltered(config *setting.Config, id string, projectIDs []string, f dbcommon.TaskFilter) (res dbcommon.TaskResult, err error) {
	if projectIDs == nil {
		projectIDs = []string{}
	}
	sortField := f.Sort
	if !aqlSortField.MatchString(sortField) {
		sortField = "_key"
	}
	order := "DESC"
	if strings.ToUpper(f.SortOrder) == "ASC" {
		order = "ASC"
	}
	bind := map[string]interface{}{
		"uid":    id,
		"pids":   projectIDs,
		"offset": f.PageIndex * f.PageSize,
		"count":  f.PageSize,
	}

	queryResult, err := d.FindDocBind(
		fmt.Sprintf("FOR c IN %s %s SORT c.%s %s LIMIT @offset, @count RETURN c",
			TaskColl, userTaskFilter, sortField, order), bind)
	if err != nil {
		return res, err
	}
	total, err := d.countBind(fmt.Sprintf(
		"RETURN LENGTH(FOR c IN %s %s RETURN 1)", TaskColl, userTaskFilter),
		map[string]interface{}{"uid": id, "pids": projectIDs})
	if err != nil {
		return res, err
	}

	// Query result are document IDs
	var tasks []agenttasks.Task
	for id, v := range queryResult {
		t := agenttasks.NewTaskFromMap(v.(map[string]interface{}))
		t.ID = id
		tasks = append(tasks, t)
	}

	res.Tasks = tasks
	res.Total = total
	return res, nil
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
	total, err := d.Count(TaskColl)
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"status": statusRes,
		"result": resultRes,
		"total":  total,
	}, nil
}
