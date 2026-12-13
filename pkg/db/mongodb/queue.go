/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"
	"sync"
	"time"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
	utils "github.com/MottainaiCI/mottainai-server/pkg/utils"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// QueueMutex serializes the queue operations of this process. The
// array updates are atomic anyway, the mutex only keeps the
// read-check-update sequence consistent with the other drivers.
var QueueMutex sync.Mutex = sync.Mutex{}

const (
	fieldTasksInProgress     = "tasks_inprogress"
	fieldTasksWaiting        = "tasks_waiting"
	fieldPipelinesInProgress = "pipelines_inprogress"
	fieldPipelinesWaiting    = "pipelines_waiting"
)

func setQueueID(q *queues.Queue, id string) { q.ID = id }

func queueUpdateDate() string {
	return time.Now().UTC().Format("20060102150405")
}

// arrayOrEmpty returns an expression of the array field or an empty
// array when the field is null or missing.
func arrayOrEmpty(field string) bson.M {
	return bson.M{"$ifNull": bson.A{"$" + field, bson.A{}}}
}

// arrayAppendExpr returns an aggregation expression that appends value
// to the array field (handling null/missing arrays).
func arrayAppendExpr(field string, value interface{}) bson.M {
	return bson.M{"$concatArrays": bson.A{
		arrayOrEmpty(field),
		bson.A{bson.M{"$literal": value}},
	}}
}

// arrayRemoveExpr returns an aggregation expression that removes all
// the occurrences of value from the array field.
func arrayRemoveExpr(field string, value interface{}) bson.M {
	return bson.M{"$filter": bson.M{
		"input": arrayOrEmpty(field),
		"cond":  bson.M{"$ne": bson.A{"$$this", bson.M{"$literal": value}}},
	}}
}

// pipelineUpdate executes an atomic update with an aggregation pipeline
// $set stage and returns the number of matched documents.
func (d *Database) pipelineUpdate(coll string, filter, set bson.M) (int64, error) {
	ctx, cancel := d.context()
	defer cancel()
	res, err := d.Coll(coll).UpdateOne(ctx, filter,
		mongo.Pipeline{{{Key: "$set", Value: set}}})
	if err != nil {
		return 0, err
	}
	return res.MatchedCount, nil
}

func (d *Database) IndexQueue() {
	d.AddIndex(QueueColl, []string{"qid"})
	d.AddIndex(QueueColl, []string{"name"})
	d.AddIndex(QueueColl, []string{"organization_id", "name"})
}

func (d *Database) CreateQueue(t map[string]interface{}) (string, error) {
	QueueMutex.Lock()
	defer QueueMutex.Unlock()
	return d.InsertDoc(QueueColl, t)
}

func (d *Database) InsertQueue(q *queues.Queue) (string, error) {
	return d.CreateQueue(q.ToMap())
}

func (d *Database) DeleteQueue(docId string) error {
	return d.DeleteDoc(QueueColl, docId)
}

func (d *Database) UpdateQueue(docId string, t map[string]interface{}) error {
	return d.UpdateDoc(QueueColl, docId, t)
}

func (d *Database) GetQueue(docId string) (queues.Queue, error) {
	doc, err := d.GetDoc(QueueColl, docId)
	if err != nil {
		return queues.Queue{}, err
	}
	t := queues.NewQueueFromMap(doc)
	t.ID = docId
	return t, nil
}

// getQueueBy returns the queue matching the filter. Like the other
// drivers it returns an empty queue without error when the match is not
// exactly one document.
func (d *Database) getQueueBy(filter bson.M) (queues.Queue, error) {
	res, err := findAs(d, QueueColl, filter, nil, queues.NewQueueFromMap, setQueueID)
	if err != nil || len(res) != 1 {
		return queues.Queue{}, err
	}
	return res[0], nil
}

func (d *Database) GetQueueByQid(qid string) (queues.Queue, error) {
	return d.getQueueBy(bson.M{"qid": qid})
}

func (d *Database) GetQueueByKey(name string) (queues.Queue, error) {
	QueueMutex.Lock()
	defer QueueMutex.Unlock()
	return d.getQueueBy(bson.M{"name": name})
}

func (d *Database) GetQueueByOrgName(orgID, name string) (queues.Queue, error) {
	QueueMutex.Lock()
	defer QueueMutex.Unlock()
	return d.getQueueBy(bson.M{"organization_id": orgID, "name": name})
}

func (d *Database) ListQueues() []dbcommon.DocItem {
	return d.ListDocs(QueueColl)
}

func (d *Database) AllQueues(filter []string) []queues.Queue {
	all := allAs(d, QueueColl, nil, queues.NewQueueFromMap, setQueueID)
	if len(filter) == 0 {
		return all
	}
	ans := make([]queues.Queue, 0)
	for _, q := range all {
		if utils.ArrayContainsString(filter, q.Name) {
			ans = append(ans, q)
		}
	}
	return ans
}

func (d *Database) queueByQidLocked(qid string) (queues.Queue, error) {
	q, err := d.GetQueueByQid(qid)
	if err != nil {
		return q, err
	}
	if q.ID == "" {
		return q, errors.New("queue " + qid + " not found")
	}
	return q, nil
}

// addToQueue appends id to the array field of the queue qid. It returns
// errPresent if the id is already present. removeFrom fields have the
// id removed in the same atomic update.
func (d *Database) addToQueue(qid, field, id string, errPresent error, removeFrom ...string) error {
	QueueMutex.Lock()
	defer QueueMutex.Unlock()

	q, err := d.queueByQidLocked(qid)
	if err != nil {
		return err
	}

	set := bson.M{
		field:         arrayAppendExpr(field, id),
		"update_date": queueUpdateDate(),
	}
	for _, f := range removeFrom {
		set[f] = arrayRemoveExpr(f, id)
	}
	matched, err := d.pipelineUpdate(QueueColl,
		bson.M{"_id": q.ID, field: bson.M{"$ne": id}}, set)
	if err != nil {
		return err
	}
	if matched == 0 {
		return errPresent
	}
	return nil
}

// delFromQueue removes id from the array field of the queue qid.
func (d *Database) delFromQueue(qid, field, id string) error {
	QueueMutex.Lock()
	defer QueueMutex.Unlock()

	q, err := d.queueByQidLocked(qid)
	if err != nil {
		return err
	}
	matched, err := d.pipelineUpdate(QueueColl, bson.M{"_id": q.ID}, bson.M{
		field:         arrayRemoveExpr(field, id),
		"update_date": queueUpdateDate(),
	})
	if err != nil {
		return err
	}
	if matched == 0 {
		return errors.New("queue " + qid + " not found")
	}
	return nil
}

var (
	errTaskPresent     = errors.New("task already present in queue")
	errPipelinePresent = errors.New("pipeline already present in queue")
)

func (d *Database) AddTaskInProgress2Queue(qid, taskid string) error {
	return d.addToQueue(qid, fieldTasksInProgress, taskid, errTaskPresent)
}

func (d *Database) DelTaskInProgress2Queue(qid, taskid string) error {
	return d.delFromQueue(qid, fieldTasksInProgress, taskid)
}

func (d *Database) AddTaskInWaiting2Queue(qid, taskid string) error {
	return d.addToQueue(qid, fieldTasksWaiting, taskid, errTaskPresent)
}

func (d *Database) DelTaskInWaiting2Queue(qid, taskid string) error {
	return d.delFromQueue(qid, fieldTasksWaiting, taskid)
}

// AddPipelineInProgress2Queue adds the pipeline to the running ones and
// drops it from the waiting list.
func (d *Database) AddPipelineInProgress2Queue(qid, pipelineid string) error {
	return d.addToQueue(qid, fieldPipelinesInProgress, pipelineid,
		errPipelinePresent, fieldPipelinesWaiting)
}

func (d *Database) DelPipelineInProgress2Queue(qid, pipelineid string) error {
	return d.delFromQueue(qid, fieldPipelinesInProgress, pipelineid)
}

func (d *Database) AddPipelineInWaiting2Queue(qid, pipelineid string) error {
	return d.addToQueue(qid, fieldPipelinesWaiting, pipelineid, errPipelinePresent)
}

func (d *Database) DelPipelineInWaiting2Queue(qid, pipelineid string) error {
	return d.delFromQueue(qid, fieldPipelinesWaiting, pipelineid)
}

func (d *Database) ResetQueueByQid(qid string) error {
	QueueMutex.Lock()
	defer QueueMutex.Unlock()

	q, err := d.queueByQidLocked(qid)
	if err != nil {
		return err
	}
	return d.UpdateQueue(q.ID, map[string]interface{}{
		fieldPipelinesWaiting:    []string{},
		fieldPipelinesInProgress: []string{},
		fieldTasksInProgress:     []string{},
		fieldTasksWaiting:        []string{},
		"update_date":            queueUpdateDate(),
	})
}
