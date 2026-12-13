/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"bytes"
	"encoding/json"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
)

func (d *Fetcher) RemoveNode(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route:   v1.Schema.GetNodeRoute("delete"),
		Options: map[string]interface{}{":id": id},
	}

	return d.HandleAPIResponse(req)
}

// NodeSelfTasks returns the tasks of the node of the calling agent.
func (d *Fetcher) NodeSelfTasks(target interface{}) error {
	req := &schema.Request{
		Route:  v1.Schema.GetNodeRoute("self_tasks"),
		Target: target,
	}
	return d.Handle(req)
}

func (f *Fetcher) RegisterNode(
	ID, hostname string, standalone bool, queues map[string]int, executors []string,
	concurrency int, remotes ...nodes.Remote,
) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetNodeRoute("register"),
	}

	// The agent is authenticated with the agent token and the node id
	// header (see NewAgentClient).
	msg := map[string]interface{}{
		"nodeid":      ID,
		"hostname":    hostname,
		"standalone":  standalone,
		"queues":      queues,
		"concurrency": concurrency,
	}

	if len(executors) > 0 {
		msg["executors"] = executors
	}
	if remotes != nil {
		msg["remotes"] = remotes
	}

	b, err := json.Marshal(msg)
	if err != nil {
		return event.APIResponse{}, err
	}

	req.Body = bytes.NewBuffer(b)

	return f.HandleAPIResponse(req)
}
