/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// The routes callable by the agents are registered with a toggle that
// accepts the agents (AgentAllowed) and the signed in users: the
// handlers check the permissions with these helpers.

// The queues and the nodes belong to an organization: they are managed
// by the managers of the organization and by the superadmins (the
// scheduler uses a superadmin token).

// checkManager returns true if the caller is a signed in user with the
// manager profile or a superadmin: the handlers must check then the
// organization with checkOrgManager. It writes the response on failure.
func checkManager(ctx *context.Context) bool {
	if ctx.IsAgent() || !ctx.IsLogged || ctx.User == nil ||
		!(ctx.User.IsManager() || ctx.User.IsAdmin()) {
		ctx.NoPermission()
		return false
	}
	return true
}

// checkOrgManager returns true if the caller manages the organization.
// It writes the response on failure.
func checkOrgManager(ctx *context.Context, orgID string) bool {
	if !checkManager(ctx) {
		return false
	}
	if !ctx.CanManageOrg(orgID) {
		ctx.NoPermission()
		return false
	}
	return true
}

// checkManagerOrAgentNode returns true for managers and for agents with
// a registered node.
func checkManagerOrAgentNode(ctx *context.Context) bool {
	if ctx.IsAgent() {
		return ctx.CheckAgentNode()
	}
	return checkManager(ctx)
}

// managedQueue returns the queue if the caller manages its
// organization. It writes the response on failure.
func managedQueue(ctx *context.Context, db *database.Database, qid string) (*queues.Queue, bool) {
	if !checkManager(ctx) {
		return nil, false
	}
	q, err := db.Driver.GetQueueByQid(qid)
	if err != nil || q.ID == "" {
		ctx.NotFound()
		return nil, false
	}
	if !checkOrgManager(ctx, q.OrgID) {
		return nil, false
	}
	return &q, true
}

// managedNode returns the node of the node queue (akey, nodeid) if the
// caller manages its organization. It writes the response on failure.
func managedNode(ctx *context.Context, db *database.Database, akey, nodeid string) (*nodes.Node, bool) {
	if !checkManager(ctx) {
		return nil, false
	}
	n, err := nodeOfQueue(db, akey, nodeid)
	if err != nil || n.ID == "" {
		ctx.NotFound()
		return nil, false
	}
	if !checkOrgManager(ctx, n.OrgID) {
		return nil, false
	}
	return n, true
}

// agentQueue returns the queue if it belongs to the organization of the
// calling agent. It writes the response on failure.
func agentQueue(ctx *context.Context, db *database.Database, qid string) (*queues.Queue, bool) {
	q, err := db.Driver.GetQueueByQid(qid)
	if err != nil || q.ID == "" {
		ctx.NotFound()
		return nil, false
	}
	if q.OrgID == "" || q.OrgID != ctx.Agent.OrgID() {
		ctx.NoPermission()
		return nil, false
	}
	return &q, true
}

// agentTask returns the task if the calling agent can access it:
// accessible (running on the node or in its node queue) or only of the
// same organization (sameOrg).
func agentTask(ctx *context.Context, db *database.Database, tid string, sameOrg bool) (*task.Task, bool) {
	t, err := db.Driver.GetTask(db.Config, tid)
	if err != nil || t.ID == "" {
		ctx.NotFound()
		return nil, false
	}
	allowed := false
	if sameOrg {
		org := context.TaskOrgID(db.Driver, &t)
		allowed = org != "" && org == ctx.Agent.OrgID()
	} else {
		allowed = ctx.AgentCanAccessTask(&t)
	}
	if !allowed {
		ctx.NoPermission()
		return nil, false
	}
	return &t, true
}

// checkAgentQueueTask validates the queue and the task for the queue
// operations of the agents.
func checkAgentQueueTask(ctx *context.Context, db *database.Database, qid, tid string, sameOrg bool) bool {
	if !ctx.CheckAgentNode() {
		return false
	}
	q, ok := agentQueue(ctx, db, qid)
	if !ok {
		return false
	}
	t, ok := agentTask(ctx, db, tid, sameOrg)
	if !ok {
		return false
	}
	if t.Queue != q.Name {
		ctx.APIActionFailed("", "", "The task doesn't belong to the queue", "", 400)
		return false
	}
	return true
}

// nodeQueueTarget returns the key of the node queue to use: the node of
// the calling agent (the body is ignored) or the node of the body for
// the managers.
func nodeQueueTarget(ctx *context.Context, body NodeQueue) (string, string) {
	if ctx.IsAgent() && ctx.Agent.Node != nil {
		return ctx.Agent.Node.TokenID, ctx.Agent.Node.NodeID
	}
	return body.AgentKey, body.NodeId
}

// nodeOfQueue returns the node of the node queue.
func nodeOfQueue(db *database.Database, akey, nodeid string) (*nodes.Node, error) {
	n, err := db.Driver.GetNode(nodes.NodeDocID(akey, nodeid))
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// authorizeQueueTask authorizes the operations on the tasks of a queue:
// the managers of the organization of the queue can always execute them,
// the agents only on the queues of their organization and on the tasks
// accessible by their node (or of their organization with sameOrg).
func authorizeQueueTask(ctx *context.Context, db *database.Database, qid, tid string, sameOrg bool) bool {
	if !ctx.IsAgent() {
		_, ok := managedQueue(ctx, db, qid)
		return ok
	}
	return checkAgentQueueTask(ctx, db, qid, tid, sameOrg)
}
