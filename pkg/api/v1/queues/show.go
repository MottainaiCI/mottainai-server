/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"errors"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
)

type QueueFilter struct {
	Queues []string `json:"queues,omitempty"`
}

func Show(ctx *context.Context, db *database.Database) {

	if !checkManagerOrAgentNode(ctx) {
		return
	}
	id := ctx.Param("id")
	queue, err := db.Driver.GetNodeQueues(id)
	if err != nil || queue.ID == "" {
		ctx.NotFound()
		return
	}
	// The agents can read only the queue of their node, the managers
	// the queues of the nodes of their organizations.
	if ctx.IsAgent() {
		if queue.AgentKey != ctx.Agent.Node.TokenID || queue.NodeId != ctx.Agent.Node.NodeID {
			ctx.NoPermission()
			return
		}
	} else if _, ok := managedNode(ctx, db, queue.AgentKey, queue.NodeId); !ok {
		return
	}
	ctx.JSON(200, queue)

}

// ShowAll returns the node queues of the nodes of the organizations
// managed by the caller (all for the superadmins).
func ShowAll(ctx *context.Context, db *database.Database) {
	if !checkManager(ctx) {
		return
	}
	all := db.Driver.AllNodesQueues()
	managed := ctx.ManagedOrgIDs()
	if managed == nil {
		ctx.JSON(200, all)
		return
	}
	ans := []queues.NodeQueues{}
	for _, nq := range all {
		if n, err := nodeOfQueue(db, nq.AgentKey, nq.NodeId); err == nil && managed[n.OrgID] {
			ans = append(ans, nq)
		}
	}
	ctx.JSON(200, ans)
}

// ShowAllQueues returns the queues of the organizations managed by the
// caller (all for the superadmins).
func ShowAllQueues(filter QueueFilter, ctx *context.Context, db *database.Database) {
	if !checkManager(ctx) {
		return
	}
	all := db.Driver.AllQueues(filter.Queues)
	managed := ctx.ManagedOrgIDs()
	if managed == nil {
		ctx.JSON(200, all)
		return
	}
	ans := []queues.Queue{}
	for _, q := range all {
		if managed[q.OrgID] {
			ans = append(ans, q)
		}
	}
	ctx.JSON(200, ans)
}

func GetQid(ctx *context.Context, db *database.Database) error {
	q := ctx.Param("name")

	if q == "" {
		return errors.New("Invalid queue name")
	}

	var (
		queue queues.Queue
		err   error
	)
	switch {
	case ctx.IsAgent():
		// The agents see only the queues of their organization.
		queue, err = db.Driver.GetQueueByOrgName(ctx.Agent.OrgID(), q)
	case ctx.QueryParam("org") != "":
		// The queue names are unique inside an organization.
		queue, err = db.Driver.GetQueueByOrgName(ctx.QueryParam("org"), q)
	default:
		queue, err = db.Driver.GetQueueByKey(q)
	}
	if err != nil {
		return err
	}
	// The users see only the queues of the organizations they manage.
	if !ctx.IsAgent() && queue.ID != "" && !checkOrgManager(ctx, queue.OrgID) {
		return nil
	}

	ctx.JSON(200, queue.Qid)

	return nil
}

func ShowNode(queue NodeQueue, ctx *context.Context, db *database.Database) error {
	if queue.AgentKey == "" {
		return errors.New("Invalid agent key")
	}

	if queue.NodeId == "" {
		return errors.New("Invalid node id")
	}

	if _, ok := managedNode(ctx, db, queue.AgentKey, queue.NodeId); !ok {
		return nil
	}

	nq, err := db.Driver.GetNodeQueuesByKey(queue.AgentKey, queue.NodeId)
	if err != nil {
		return err
	}
	ctx.JSON(200, nq)

	return nil
}
