/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"errors"
	"time"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
)

// AddTask assigns the task to a queue of the node. The task must belong
// to a project of the organization of the node.
func AddTask(queue NodeQueue, ctx *context.Context, db *database.Database) error {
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
	akey, nodeid := nodeQueueTarget(ctx, queue)
	if akey == "" || nodeid == "" {
		return errors.New("Invalid node")
	}

	node, err := nodeOfQueue(db, akey, nodeid)
	if err != nil || node.ID == "" {
		ctx.NotFound()
		return nil
	}

	mytask, err := db.Driver.GetTask(db.Config, tid)
	if err != nil {
		return err
	}
	if mytask.ID == "" {
		ctx.NotFound()
		return nil
	}
	if !ctx.IsAgent() {
		if !checkOrgManager(ctx, node.OrgID) {
			return nil
		}
		if !ctx.CheckTaskPermissions(&mytask) {
			return nil
		}
	}
	if !canRunOnNode(context.TaskOrgID(db.Driver, &mytask), node) {
		ctx.APIActionFailed("", "", "The task doesn't belong to the organization of the node", "", 403)
		return nil
	}
	if !nodeAllowsProject(db, node, mytask.ProjectID) {
		ctx.APIActionFailed("", "", "The project of the task isn't allowed by the agent token of the node", "", 403)
		return nil
	}

	err = db.Driver.AddNodeQueuesTask(akey, nodeid, q, tid)
	if err != nil {
		return err
	}

	// Add node id to the target task. This reduce race on reassign the task
	// to another node.
	db.Driver.UpdateTask(tid, map[string]interface{}{
		"node_id":          node.ID,
		"last_update_time": time.Now().UTC().Format("20060102150405"),
	})

	ctx.APIActionSuccess()
	return nil
}

// canRunOnNode returns true if the task of the organization can be
// assigned to the node.
func canRunOnNode(taskOrg string, node *nodes.Node) bool {
	return taskOrg != "" && node != nil && node.OrgID == taskOrg
}

// nodeAllowsProject returns true if the agent token of the node allows
// the project (projects override; the token is read to use its current
// configuration).
func nodeAllowsProject(db *database.Database, node *nodes.Node, projectID string) bool {
	t, err := db.Driver.GetAgentToken(node.TokenID)
	if err != nil || t == nil {
		return node.AllowsProject(projectID)
	}
	return t.AllowsProject(projectID)
}

func ResetQueue(ctx *context.Context, db *database.Database) error {
	qid := ctx.Param("qid")

	if qid == "" {
		return errors.New("Invalid queue id")
	}

	if _, ok := managedQueue(ctx, db, qid); !ok {
		return nil
	}

	err := db.Driver.ResetQueueByQid(qid)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
