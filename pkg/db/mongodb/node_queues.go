/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"
	"strings"
	"sync"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// NodeQueuesMutex keeps the fallback read-modify-write path consistent.
var NodeQueuesMutex = sync.Mutex{}

func setNodeQueuesID(q *queues.NodeQueues, id string) { q.ID = id }

func (d *Database) IndexNodeQueue() {
	d.AddIndex(NodeQueuesColl, []string{"akey"})
	d.AddIndex(NodeQueuesColl, []string{"nodeid"})
	d.AddIndex(NodeQueuesColl, []string{"akey", "nodeid"})
}

func (d *Database) CreateNodeQueues(t map[string]interface{}) (string, error) {
	return d.InsertDoc(NodeQueuesColl, t)
}

func (d *Database) InsertNodeQueues(q *queues.NodeQueues) (string, error) {
	return d.CreateNodeQueues(q.ToMap())
}

func (d *Database) DeleteNodeQueues(docId string) error {
	return d.DeleteDoc(NodeQueuesColl, docId)
}

func (d *Database) UpdateNodeQueues(docId string, t map[string]interface{}) error {
	return d.UpdateDoc(NodeQueuesColl, docId, t)
}

func (d *Database) GetNodeQueues(docId string) (queues.NodeQueues, error) {
	doc, err := d.GetDoc(NodeQueuesColl, docId)
	if err != nil {
		return queues.NodeQueues{}, err
	}
	t := queues.NewNodeQueuesFromMap(doc)
	t.ID = docId
	return t, nil
}

// nodeQueueField returns the dotted path of the queue array inside the
// queues map, or "" if the queue name can't be used in a field path.
func nodeQueueField(queue string) string {
	if queue == "" || strings.ContainsAny(queue, ".\x00") || strings.HasPrefix(queue, "$") {
		return ""
	}
	return "queues." + queue
}

// setNodeQueuesMap rewrites the whole queues map (fallback path).
func (d *Database) setNodeQueuesMap(nq *queues.NodeQueues) error {
	return d.UpdateNodeQueues(nq.ID, map[string]interface{}{
		"queues": nq.Queues,
	})
}

func (d *Database) AddNodeQueuesTask(agentKey, nodeid, queue, taskid string) error {
	NodeQueuesMutex.Lock()
	defer NodeQueuesMutex.Unlock()

	nq, err := d.GetNodeQueuesByKey(agentKey, nodeid)
	if err != nil {
		return err
	}
	if nq.ID == "" {
		return errors.New("Node queue not found")
	}

	if field := nodeQueueField(queue); field != "" {
		ctx, cancel := d.context()
		defer cancel()
		_, err = d.Coll(NodeQueuesColl).UpdateOne(ctx, bson.M{"_id": nq.ID},
			bson.M{"$addToSet": bson.M{field: taskid}})
		if err == nil {
			return nil
		}
		// Fallback for example when queues is null.
	}

	if nq.Queues == nil {
		nq.Queues = map[string][]string{}
	}
	for _, t := range nq.Queues[queue] {
		if t == taskid {
			return nil
		}
	}
	nq.Queues[queue] = append(nq.Queues[queue], taskid)
	return d.setNodeQueuesMap(&nq)
}

func (d *Database) DelNodeQueuesTask(agentKey, nodeid, queue, taskid string) error {
	NodeQueuesMutex.Lock()
	defer NodeQueuesMutex.Unlock()

	nq, err := d.GetNodeQueuesByKey(agentKey, nodeid)
	if err != nil {
		return err
	}
	if nq.ID == "" {
		return errors.New("Node queue not found")
	}

	tasks, ok := nq.Queues[queue]
	if !ok {
		return nil
	}

	if field := nodeQueueField(queue); field != "" {
		ctx, cancel := d.context()
		defer cancel()
		_, err = d.Coll(NodeQueuesColl).UpdateOne(ctx, bson.M{"_id": nq.ID},
			bson.M{"$pull": bson.M{field: taskid}})
		if err == nil {
			return nil
		}
	}

	ntasks := []string{}
	for _, t := range tasks {
		if t != taskid {
			ntasks = append(ntasks, t)
		}
	}
	nq.Queues[queue] = ntasks
	return d.setNodeQueuesMap(&nq)
}

// GetNodeQueuesByKey returns an empty NodeQueues without error when the
// match is not exactly one document (like the other drivers).
func (d *Database) GetNodeQueuesByKey(agentKey, nodeid string) (queues.NodeQueues, error) {
	res, err := findAs(d, NodeQueuesColl,
		bson.M{"nodeid": nodeid, "akey": agentKey}, nil,
		queues.NewNodeQueuesFromMap, setNodeQueuesID)
	if err != nil || len(res) != 1 {
		return queues.NodeQueues{}, err
	}
	return res[0], nil
}

func (d *Database) ListNodeQueues() []dbcommon.DocItem {
	return d.ListDocs(NodeQueuesColl)
}

func (d *Database) AllNodesQueues() []queues.NodeQueues {
	return allAs(d, NodeQueuesColl, nil, queues.NewNodeQueuesFromMap, setNodeQueuesID)
}
