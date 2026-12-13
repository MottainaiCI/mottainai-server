/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodesapi

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

const (
	// A node is considered active if its last keepalive is more recent
	// than activeNodeTimeout (the max keepalive interval is 70 seconds).
	activeNodeTimeout = 5 * time.Minute
	// The last usage of the agent token is updated at most once in
	// tokenTouchInterval.
	tokenTouchInterval = time.Minute
)

// NodeUpdate is the body of the registration (keepalive) of an agent.
// The node id is the X-Mottainai-Node-Id header: the nodeid field is
// optional and when present it must be equal to the header.
type NodeUpdate struct {
	NodeID      string         `json:"nodeid" form:"nodeid"`
	Hostname    string         `json:"hostname" form:"hostname"`
	Standalone  bool           `json:"standalone" form:"standalone"`
	Queues      map[string]int `json:"queues" form:"queues"`
	Concurrency int            `json:"concurrency" form:"concurrency"`
	Executors   []string       `json:"executors" form:"executors"`
	// Remotes reachable with the ssh executor: sent by the agent at the
	// first registration after the start (nil: unchanged).
	Remotes *[]nodes.Remote `json:"remotes,omitempty" form:"-"`
}

// RegisterNode is the keepalive of the agents: it creates/updates the node
// of the calling agent, calculates the effective queues and aligns the
// node queue.
func RegisterNode(nodedata NodeUpdate, ctx *context.Context, db *database.Database) {
	if !ctx.IsAgent() {
		ctx.NoPermission()
		return
	}
	agent := ctx.Agent
	if agent.NodeID == "" {
		ctx.APIActionFailed("", "", "Missing header "+nodes.NodeIDHeader, "", 400)
		return
	}
	if nodedata.NodeID != "" && nodedata.NodeID != agent.NodeID {
		ctx.APIActionFailed("", "", "The node id doesn't match the header "+nodes.NodeIDHeader, "", 400)
		return
	}

	now := time.Now().UTC()
	node := newRegisteredNode(agent, nodedata, db.Driver, now)
	if err := db.Driver.UpsertNode(node); err != nil {
		ctx.ServerError("Error on update node", err)
		return
	}

	if nodedata.Remotes != nil {
		if err := orgmanager.NewManager(db.Driver).SyncNodeRemotes(node, *nodedata.Remotes); err != nil {
			ctx.ServerError("Error on update the remotes of the node", err)
			return
		}
	}

	nq, err := syncNodeQueues(db.Driver, node, now)
	if err != nil {
		ctx.ServerError("Error on update node queue", err)
		return
	}

	touchAgentToken(db.Driver, agent.Token, now)

	orgNodes, err := db.Driver.GetNodesByOrg(node.OrgID)
	if err != nil {
		ctx.ServerError("Error on retrieve nodes", err)
		return
	}
	num, pos := NodePosition(orgNodes, node.ID, now)

	resp := &nodes.NodeRegisterResponse{
		NumNodes:     num,
		Position:     pos,
		TaskInQueue:  nq.HasTasks(),
		NodeUniqueId: nq.ID,
		Queues:       node.Queues,
		Concurrency:  node.Concurrency,
		QueuesSource: node.QueuesSource,
	}

	ctx.APIEventReport(event.APIResponse{
		Data:      resp.ToJson(),
		Processed: "true",
		Status:    "ok",
	}, 200)
}

// newRegisteredNode returns the node of the agent updated with the data
// of the keepalive. The override defined by the administrators is kept.
func newRegisteredNode(agent *context.AgentIdentity, data NodeUpdate,
	d database.DatabaseDriver, now time.Time) *nodes.Node {
	node := &nodes.Node{}
	// Reload the node to avoid losing an override set after the
	// authentication of the request.
	if n, err := d.GetNode(nodes.NodeDocID(agent.Token.ID, agent.NodeID)); err == nil &&
		n.TokenID == agent.Token.ID {
		node = &n
	} else if agent.Node != nil {
		c := *agent.Node
		node = &c
	}

	node.NodeID = agent.NodeID
	node.TokenID = agent.Token.ID
	node.OrgID = agent.Token.OrgID
	node.Hostname = data.Hostname
	node.Standalone = data.Standalone
	node.Executors = data.Executors
	node.AgentQueues = data.Queues
	if node.AgentQueues == nil {
		node.AgentQueues = map[string]int{}
	}
	node.AgentConcurrency = data.Concurrency
	node.LastReport = now.Format(setting.Timeformat)
	node.ApplyQueues(agent.Token)
	return node
}

// syncNodeQueues creates the node queue of the node if missing and aligns
// its queues with the effective queues of the node.
func syncNodeQueues(d database.DatabaseDriver, node *nodes.Node, now time.Time) (queues.NodeQueues, error) {
	nq, err := d.GetNodeQueuesByKey(node.TokenID, node.NodeID)
	if err != nil {
		return nq, err
	}

	q, changed := queues.SyncNodeQueueKeys(nq.Queues, node.Queues)
	if nq.ID == "" {
		nq = queues.NodeQueues{
			AgentKey:     node.TokenID,
			NodeId:       node.NodeID,
			Queues:       q,
			CreationDate: now.Format(setting.Timeformat),
		}
		nq.ID, err = d.CreateNodeQueues(map[string]interface{}{
			"akey":          nq.AgentKey,
			"nodeid":        nq.NodeId,
			"queues":        nq.Queues,
			"creation_date": nq.CreationDate,
		})
		if err != nil {
			return nq, errors.New("Error on create node queue: " + err.Error())
		}
		return nq, nil
	}

	if changed {
		// NOTE: a task added between the read and this update could be
		// lost only when its queue is removed from the node.
		if err := d.UpdateNodeQueues(nq.ID, map[string]interface{}{"queues": q}); err != nil {
			return nq, fmt.Errorf("error on update node queue: %w", err)
		}
		nq.Queues = q
	}
	return nq, nil
}

// touchAgentToken updates the last usage of the token (at most once in
// tokenTouchInterval).
func touchAgentToken(d database.DatabaseDriver, t *nodes.AgentToken, now time.Time) {
	if t.LastUsed != "" {
		if last, err := time.Parse(time.RFC3339, t.LastUsed); err == nil &&
			now.Sub(last) < tokenTouchInterval {
			return
		}
	}
	if err := d.TouchAgentToken(t.ID, now.Format(time.RFC3339)); err != nil {
		fmt.Println("Error on update the last usage of the agent token " + t.ID + ": " + err.Error())
	}
}

// NodePosition returns the number of the active nodes of the list and
// the position of the node between them. The node itself is always
// considered active.
func NodePosition(list []nodes.Node, nodeID string, now time.Time) (int, int) {
	active := []string{}
	for _, n := range list {
		if n.ID == nodeID {
			active = append(active, n.ID)
			continue
		}
		if n.LastReport == "" {
			continue
		}
		last, err := time.Parse(setting.Timeformat, n.LastReport)
		if err != nil || now.Sub(last) > activeNodeTimeout {
			continue
		}
		active = append(active, n.ID)
	}
	found := false
	for _, id := range active {
		if id == nodeID {
			found = true
			break
		}
	}
	if !found {
		active = append(active, nodeID)
	}
	sort.Strings(active)
	pos := sort.SearchStrings(active, nodeID)
	return len(active), pos
}
