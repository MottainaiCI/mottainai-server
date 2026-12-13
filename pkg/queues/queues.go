/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queues

import (
	"encoding/json"
	"reflect"
)

type Queue struct {
	ID   string `json:"ID"`
	Qid  string `form:"qid" json:"qid"`
	Name string `json:"name" form:"name"`
	// Organization of the queue: the queue name is unique inside an
	// organization.
	OrgID               string   `json:"organization_id" form:"organization_id"`
	Waiting             []string `json:"tasks_waiting" form:"waiting_tasks"`
	InProgress          []string `json:"tasks_inprogress" form:"tasks_inprogress"`
	PipelinesInProgress []string `json:"pipelines_inprogress,omitempty" form:"pipelines_inprogress"`
	PipelinesWaiting    []string `json:"pipelines_waiting,omitempty" form:"pipelines_waiting"`
	CreationDate        string   `json:"creation_date" form:"creation_date"`
	UpdateDate          string   `json:"update_date" form:"update_date"`
}

func NewFromJson(data []byte) Queue {
	var q Queue
	json.Unmarshal(data, &q)
	return q
}

func NewQueueFromMap(q map[string]interface{}) Queue {

	var (
		qid  string
		name string
		org  string
		cd   string
		ud   string
	)

	progress := []string{}
	waiting := []string{}
	pipelineInProgress := []string{}
	pipelineWaiting := []string{}

	if str, ok := q["qid"].(string); ok {
		qid = str
	}

	if str, ok := q["name"].(string); ok {
		name = str
	}

	if str, ok := q["organization_id"].(string); ok {
		org = str
	}

	if str, ok := q["creation_date"].(string); ok {
		cd = str
	}

	if str, ok := q["update_date"].(string); ok {
		ud = str
	}

	if arr, ok := q["tasks_waiting"].([]interface{}); ok {
		if len(arr) > 0 {
			for _, t := range arr {
				waiting = append(waiting, t.(string))
			}
		}
	}

	if arr, ok := q["tasks_inprogress"].([]interface{}); ok {
		if len(arr) > 0 {
			for _, t := range arr {
				progress = append(progress, t.(string))
			}
		}
	}

	if arr, ok := q["pipelines_inprogress"].([]interface{}); ok {
		if len(arr) > 0 {
			for _, t := range arr {
				pipelineInProgress = append(pipelineInProgress, t.(string))
			}
		}
	}

	if arr, ok := q["pipelines_waiting"].([]interface{}); ok {
		if len(arr) > 0 {
			for _, t := range arr {
				pipelineWaiting = append(pipelineWaiting, t.(string))
			}
		}
	}

	queue := Queue{
		Qid:                 qid,
		Name:                name,
		OrgID:               org,
		Waiting:             waiting,
		InProgress:          progress,
		PipelinesWaiting:    pipelineWaiting,
		PipelinesInProgress: pipelineInProgress,
		CreationDate:        cd,
		UpdateDate:          ud,
	}
	return queue
}

func (t *Queue) ToMap() map[string]interface{} {

	ts := make(map[string]interface{})
	val := reflect.ValueOf(t).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)

		tag := typeField.Tag

		ts[tag.Get("form")] = valueField.Interface()
	}

	return ts
}

// IsEmpty returns true if the queue has no tasks and pipelines.
func (q *Queue) IsEmpty() bool {
	return len(q.Waiting) == 0 && len(q.InProgress) == 0 &&
		len(q.PipelinesWaiting) == 0 && len(q.PipelinesInProgress) == 0
}

func (q *Queue) HasPipelineRunning(pid string) bool {
	ans := false
	for _, p := range q.PipelinesInProgress {
		if p == pid {
			ans = true
			break
		}
	}
	return ans
}

func (q *Queue) HasTaskInWaiting(tid string) bool {
	ans := false
	for _, t := range q.Waiting {
		if t == tid {
			ans = true
			break
		}
	}
	return ans
}

func (q *Queue) HasTaskInRunning(tid string) bool {
	ans := false
	for _, t := range q.InProgress {
		if t == tid {
			ans = true
			break
		}
	}
	return ans
}
