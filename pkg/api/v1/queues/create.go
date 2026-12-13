/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"errors"
	"time"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	"github.com/gofrs/uuid"
)

type NodeQueue struct {
	AgentKey string              `json:"akey" form:"akey"`
	NodeId   string              `json:"nodeid" form:"nodeid"`
	Queues   map[string][]string `json:"queues,omitempty" form:"queues"`
}

func APICreate(queue NodeQueue, ctx *context.Context, db *database.Database) error {
	if _, ok := managedNode(ctx, db, queue.AgentKey, queue.NodeId); !ok {
		return nil
	}
	id, err := Create(queue, ctx, db)
	if err != nil {
		return err
	}

	ctx.APICreationSuccess(id, "queue")
	return nil
}

func APIQueueCreate(ctx *context.Context, db *database.Database) error {
	qid, err := uuid.NewV4()
	name := ctx.Param("name")
	ct := time.Now().UTC().Format("20060102150405")

	if name == "" {
		return errors.New("Invalid queue name")
	}
	// The queues belong to an organization (id).
	org := ctx.QueryParam("org")
	if org == "" {
		return errors.New("Missing organization id (query parameter org)")
	}
	if o, err := db.Driver.GetOrganization(org); err != nil || o.ID == "" {
		return errors.New("Organization " + org + " not found")
	}
	if !checkOrgManager(ctx, org) {
		return nil
	}
	if q, err := db.Driver.GetQueueByOrgName(org, name); err != nil {
		return err
	} else if q.ID != "" {
		return errors.New("Queue " + name + " already present")
	}

	_, err = db.Driver.CreateQueue(map[string]interface{}{
		"qid":              qid.String(),
		"name":             name,
		"organization_id":  org,
		"tasks_waiting":    []string{},
		"tasks_inprogress": []string{},
		"creation_date":    ct,
		"update_date":      ct,
	})
	if err != nil {
		return err
	}

	ctx.APICreationSuccess(qid.String(), "queue")
	return nil
}

func Create(queue NodeQueue, ctx *context.Context, db *database.Database) (string, error) {
	// TODO: Add fields check

	ct := time.Now().UTC().Format("20060102150405")

	docID, err := db.Driver.CreateNodeQueues(map[string]interface{}{
		"akey":          queue.AgentKey,
		"nodeid":        queue.NodeId,
		"queues":        queue.Queues,
		"creation_date": ct,
	})

	return docID, err
}

func AddTaskInProgress(ctx *context.Context, db *database.Database) error {
	qid := ctx.Param("qid")
	tid := ctx.Param("tid")

	if qid == "" {
		return errors.New("Invalid queue id")
	}

	if tid == "" {
		return errors.New("Invalid task id")
	}

	if !authorizeQueueTask(ctx, db, qid, tid, false) {
		return nil
	}

	err := db.Driver.AddTaskInProgress2Queue(qid, tid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func AddTaskInWaiting(ctx *context.Context, db *database.Database) error {
	qid := ctx.Param("qid")
	tid := ctx.Param("tid")

	if qid == "" {
		return errors.New("Invalid queue id")
	}

	if tid == "" {
		return errors.New("Invalid task id")
	}

	q, ok := managedQueue(ctx, db, qid)
	if !ok {
		return nil
	}
	// Only the tasks of the organization of the queue.
	t, err := db.Driver.GetTask(db.Config, tid)
	if err != nil || t.ID == "" {
		ctx.NotFound()
		return nil
	}
	if context.TaskOrgID(db.Driver, &t) != q.OrgID {
		ctx.APIActionFailed("", "", "The task doesn't belong to the organization of the queue", "", 403)
		return nil
	}

	err = db.Driver.AddTaskInWaiting2Queue(qid, tid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func AddPipelineInProgress(ctx *context.Context, db *database.Database) error {
	qid := ctx.Param("qid")
	pid := ctx.Param("pid")

	if qid == "" {
		return errors.New("Invalid queue id")
	}

	if pid == "" {
		return errors.New("Invalid pipeline id")
	}

	if _, ok := managedQueue(ctx, db, qid); !ok {
		return nil
	}

	err := db.Driver.AddPipelineInProgress2Queue(qid, pid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func AddPipelineInWaiting(ctx *context.Context, db *database.Database) error {
	qid := ctx.Param("qid")
	pid := ctx.Param("pid")

	if qid == "" {
		return errors.New("Invalid queue id")
	}

	if pid == "" {
		return errors.New("Invalid pipeline id")
	}

	if _, ok := managedQueue(ctx, db, qid); !ok {
		return nil
	}

	err := db.Driver.AddPipelineInWaiting2Queue(qid, pid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
