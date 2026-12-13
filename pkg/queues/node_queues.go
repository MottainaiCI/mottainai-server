/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queues

import (
	"encoding/json"
	"reflect"
)

type NodeQueues struct {
	ID           string              `json:"ID"`
	AgentKey     string              `json:"akey" form:"akey"`
	NodeId       string              `json:"nodeid" form:"nodeid"`
	Queues       map[string][]string `json:"queues" form:"queues"`
	CreationDate string              `json:"creation_date"`
}

func NewNodeQueueFromJson(data []byte) NodeQueues {
	var q NodeQueues
	json.Unmarshal(data, &q)
	return q
}

func NewNodeQueuesFromMap(q map[string]interface{}) NodeQueues {
	var (
		nid  string
		akey string
		cd   string
	)

	queues := make(map[string][]string, 0)

	if str, ok := q["creation_date"].(string); ok {
		cd = str
	}

	if str, ok := q["nodeid"].(string); ok {
		nid = str
	}

	if str, ok := q["akey"].(string); ok {
		akey = str
	}

	if m, ok := q["queues"].(map[string]interface{}); ok {
		for k, v := range m {
			qt := []string{}
			tasks := v.([]interface{})

			if len(tasks) > 0 {
				for _, t := range tasks {
					qt = append(qt, t.(string))
				}
			}

			queues[k] = qt
		}
	}

	ans := NodeQueues{
		AgentKey:     akey,
		NodeId:       nid,
		Queues:       queues,
		CreationDate: cd,
	}

	return ans
}

func (t *NodeQueues) ToMap() map[string]interface{} {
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

// SyncNodeQueueKeys aligns the queues of a node queue document with the
// effective queues of the node: the missing queues are added and the
// queues no more assigned to the node are removed only when they are
// without tasks (the tasks already assigned to the node must be
// completed). It returns the new map and true if it's changed.
func SyncNodeQueueKeys(current map[string][]string, effective map[string]int) (map[string][]string, bool) {
	ans := make(map[string][]string, len(effective))
	changed := false
	for k, tasks := range current {
		if _, ok := effective[k]; ok || len(tasks) > 0 {
			if tasks == nil {
				tasks = []string{}
			}
			ans[k] = tasks
		} else {
			changed = true
		}
	}
	for k := range effective {
		if _, ok := ans[k]; !ok {
			ans[k] = []string{}
			changed = true
		}
	}
	return ans, changed
}

// HasTasks returns true if there are tasks in a queue of the node.
func (t *NodeQueues) HasTasks() bool {
	for _, tasks := range t.Queues {
		if len(tasks) > 0 {
			return true
		}
	}
	return false
}
