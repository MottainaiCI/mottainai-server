/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

func Remove(q NodeQueue, ctx *context.Context, db *database.Database) error {
	doc, err := db.Driver.GetNodeQueuesByKey(q.AgentKey, q.NodeId)
	if err != nil {
		return err // Do not treat it as an error, we have no node with such id.
	}

	if doc.ID == "" {
		return errors.New("Node queue not found")
	}
	if _, ok := managedNode(ctx, db, doc.AgentKey, doc.NodeId); !ok {
		return nil
	}

	err = db.Driver.DeleteNodeQueues(doc.ID)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func RemoveById(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	if id == "" {
		return errors.New("Invalid node queue id")
	}

	doc, err := db.Driver.GetNodeQueues(id)
	if err != nil {
		return err // Do not treat it as an error, we have no node with such id.
	}

	if doc.ID == "" {
		return errors.New("Node queue not found")
	}
	if _, ok := managedNode(ctx, db, doc.AgentKey, doc.NodeId); !ok {
		return nil
	}

	err = db.Driver.DeleteNodeQueues(doc.ID)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func RemoveQueue(ctx *context.Context, db *database.Database) error {
	qid := ctx.Param("qid")

	if qid == "" {
		return errors.New("Invalid queue id")
	}

	doc, err := db.Driver.GetQueueByQid(qid)
	if err != nil {
		return err // Do not treat it as an error, we have no node with such id.
	}

	if doc.ID == "" {
		return errors.New("Queue not found")
	}
	if !checkOrgManager(ctx, doc.OrgID) {
		return nil
	}

	// The queue can be removed only when it isn't used by the agents of
	// the organization and it has no tasks/pipelines.
	nodesList, err := db.Driver.GetNodesByOrg(doc.OrgID)
	if err != nil {
		return err
	}
	tokens, err := db.Driver.GetAgentTokensByOrg(doc.OrgID)
	if err != nil {
		return err
	}
	if users := QueueUsers(doc.Name, nodesList, tokens); len(users) > 0 {
		ctx.APIActionFailed(doc.Qid, "queue",
			"the queue is used by the agents: "+strings.Join(users, ", "),
			"", http.StatusConflict)
		return nil
	}
	if !doc.IsEmpty() {
		ctx.APIActionFailed(doc.Qid, "queue",
			"the queue has tasks or pipelines waiting/in progress", "", http.StatusConflict)
		return nil
	}

	err = db.Driver.DeleteQueue(doc.ID)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func DelTaskInProgress(ctx *context.Context, db *database.Database) error {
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

	err := db.Driver.DelTaskInProgress2Queue(qid, tid)

	if err != nil {
		fmt.Println(fmt.Sprintf("Error on remove task %s from queue %s: %s.",
			tid, qid, err.Error()))
		return err
	}
	fmt.Println(fmt.Sprintf("Removed task %s from queue %s.", tid, qid))

	ctx.APIActionSuccess()
	return nil
}

func DelTaskInWaiting(ctx *context.Context, db *database.Database) error {
	qid := ctx.Param("qid")
	tid := ctx.Param("tid")

	if qid == "" {
		return errors.New("Invalid queue id")
	}

	if tid == "" {
		return errors.New("Invalid task id")
	}

	if !authorizeQueueTask(ctx, db, qid, tid, true) {
		return nil
	}

	err := db.Driver.DelTaskInWaiting2Queue(qid, tid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func DelTask(queue NodeQueue, ctx *context.Context, db *database.Database) error {
	q := ctx.Param("queue")
	tid := ctx.Param("tid")

	if q == "" {
		return errors.New("Invalid queue")
	}

	if tid == "" {
		return errors.New("Invalid task id")
	}

	if !checkManagerOrAgentNode(ctx) {
		return nil
	}
	// The agents can remove the tasks only from the queue of their node.
	queue.AgentKey, queue.NodeId = nodeQueueTarget(ctx, queue)
	if !ctx.IsAgent() {
		if _, ok := managedNode(ctx, db, queue.AgentKey, queue.NodeId); !ok {
			return nil
		}
	}

	if queue.AgentKey == "" {
		return errors.New("Invalid agent key")
	}

	if queue.NodeId == "" {
		return errors.New("Invalid node id")
	}

	err := db.Driver.DelNodeQueuesTask(queue.AgentKey, queue.NodeId, q, tid)
	if err != nil {
		fmt.Println(fmt.Sprintf("Error on remove task %s from node queue %s (%s, %s): %s.",
			tid, q, queue.AgentKey, queue.NodeId, err.Error()))
		return err
	}

	fmt.Println(fmt.Sprintf("Removed task %s from node queue %s (%s, %s).",
		tid, q, queue.AgentKey, queue.NodeId))
	ctx.APIActionSuccess()
	return nil
}

func DelPipelineInWaiting(ctx *context.Context, db *database.Database) error {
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

	err := db.Driver.DelPipelineInWaiting2Queue(qid, pid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func DelPipelineInProgress(ctx *context.Context, db *database.Database) error {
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

	err := db.Driver.DelPipelineInProgress2Queue(qid, pid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

// QueueUsers returns the agents that use the queue: the nodes that have
// it in the effective queues or in the queues configured by the agent or
// by an administrator, and the agent tokens with an override that
// contains it.
func QueueUsers(name string, nodesList []nodes.Node, tokens []nodes.AgentToken) []string {
	ans := []string{}
	for _, n := range nodesList {
		_, eff := n.Queues[name]
		_, agent := n.AgentQueues[name]
		override := false
		if n.QueuesOverride != nil {
			_, override = n.QueuesOverride.Queues[name]
		}
		if eff || agent || override {
			ans = append(ans, "node "+n.Hostname+" ("+n.ID+")")
		}
	}
	for _, t := range tokens {
		if t.QueuesOverride == nil {
			continue
		}
		if _, ok := t.QueuesOverride.Queues[name]; ok {
			ans = append(ans, "token "+t.Name+" ("+t.ID+")")
		}
	}
	return ans
}
