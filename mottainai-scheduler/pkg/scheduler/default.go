/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scheduler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	setting "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/config"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/client"
	"github.com/MottainaiCI/mottainai-server/pkg/nodes"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
	msetting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

type DefaultTaskScheduler struct {
	Config  *setting.Config
	Fetcher client.HttpClient

	Mutex sync.Mutex

	DefaultQueue string
	Agents       map[string]nodes.Node

	// Queues to monitor (configuration or runtime remapping received
	// with the heartbeat).
	runtime Runtime
}

func NewDefaultTaskScheduler(config *setting.Config) *DefaultTaskScheduler {
	ans := &DefaultTaskScheduler{
		Config:       config,
		DefaultQueue: "general",
		Agents:       make(map[string]nodes.Node, 0),
		Mutex:        sync.Mutex{},
	}

	// Initialize fetcher
	fetcher := client.NewTokenClient(
		config.GetWeb().AppURL,
		config.GetScheduler().ApiKey,
		config.ToMottainaiConfig(),
	)

	ans.Fetcher = fetcher
	ans.initRuntime()

	return ans
}

func (s *DefaultTaskScheduler) Setup() error {
	// Registration on the server and queues to monitor.
	if err := s.Heartbeat(); err != nil {
		return err
	}

	// Initialize list of the nodes
	err := s.RetrieveNodes()
	if err != nil {
		return err
	}

	err = s.RetrieveDefaultQueue()
	if err != nil {
		return err
	}

	return nil
}

// RetrieveDefaultQueue updates the default queue: it's returned by the
// server with the heartbeat.
func (s *DefaultTaskScheduler) RetrieveDefaultQueue() error {
	return s.Heartbeat()
}

func (s *DefaultTaskScheduler) RetrieveNodes() error {
	var (
		n        []nodes.Node
		filtered []nodes.Node
	)

	req := &schema.Request{
		Route:  v1.Schema.GetNodeRoute("show_all"),
		Target: &n,
	}

	err := s.Fetcher.Handle(req)
	if err != nil {
		return err
	}

	rt := s.GetRuntime()
	if rt.OrgID != "" {
		inOrg := []nodes.Node{}
		for _, node := range n {
			if node.OrgID == rt.OrgID {
				inOrg = append(inOrg, node)
			}
		}
		n = inOrg
	}
	if len(rt.Queues.Queues) > 0 {
		for _, node := range n {
			valid := false
			for _, q := range rt.Queues.Queues {
				if node.HasQueue(q) {
					valid = true
					break
				}
			}
			if valid {
				filtered = append(filtered, node)
			}
		}
		n = filtered
	}

	s.Mutex.Lock()
	defer s.Mutex.Unlock()

	m := make(map[string]nodes.Node, 0)

	for _, node := range n {
		m[NodeKey(node.TokenID, node.NodeID)] = node
	}
	// Store agent data
	s.Agents = m

	return nil
}

func (s *DefaultTaskScheduler) GetQueues() ([]queues.Queue, error) {
	var n []queues.Queue

	req := &schema.Request{
		Route:  v1.Schema.GetQueueRoute("show_all"),
		Target: &n,
	}

	rt := s.GetRuntime()
	if len(rt.Queues.Queues) > 0 {
		// POST: Get only defined queues
		body := map[string]interface{}{
			"queues": rt.Queues.Queues,
		}

		b, err := json.Marshal(body)
		if err != nil {
			return n, err
		}

		req.Body = bytes.NewBuffer(b)
	}

	err := s.Fetcher.Handle(req)
	if err != nil {
		return n, err
	}

	filtered := []queues.Queue{}
	for _, q := range n {
		if rt.OrgID != "" && q.OrgID != rt.OrgID {
			continue
		}
		if !rt.Queues.Monitors(q.Name) {
			continue
		}
		filtered = append(filtered, q)
	}
	s.setMonitored(filtered)

	return filtered, nil
}

func (s *DefaultTaskScheduler) GetNodeQueues() ([]queues.NodeQueues, error) {
	var (
		n        []queues.NodeQueues
		filtered []queues.NodeQueues
	)

	// TODO: Add filter options
	req := &schema.Request{
		Route:  v1.Schema.GetNodeQueueRoute("show_all"),
		Target: &n,
	}

	err := s.Fetcher.Handle(req)
	if err != nil {
		return n, err
	}

	// Get The queues of the nodes available
	for _, q := range n {
		if _, ok := s.Agents[NodeKey(q.AgentKey, q.NodeId)]; ok {
			filtered = append(filtered, q)
		}
	}

	return filtered, nil
}

// NodeKey returns the key of a node: the id of the node document that is
// calculated from the agent token (akey of the node queue) and the node
// id.
func NodeKey(tokenID, nodeID string) string {
	return nodes.NodeDocID(tokenID, nodeID)
}

// FailTask sets the task in failure and removes it from the queue (of the
// organization orgID).
func (s *DefaultTaskScheduler) FailTask(tid, queue, orgID, errmsg string) error {

	req := &schema.Request{
		Route: v1.Schema.GetTaskRoute("update"),
		Options: map[string]interface{}{
			"id":     tid,
			"result": msetting.TASK_RESULT_FAILED,
			"status": msetting.TASK_STATE_DONE,
		},
	}

	_, err := s.Fetcher.HandleAPIResponse(req)
	if err != nil {
		return err
	}

	req = &schema.Request{
		Route: v1.Schema.GetTaskRoute("append"),
		Options: map[string]interface{}{
			"id":     tid,
			"output": errmsg,
		},
	}

	_, err = s.Fetcher.HandleAPIResponse(req)
	if err != nil {
		return err
	}

	// Delete task from the queue
	err = s.DelTask2Queue(tid, queue, orgID)
	if err != nil {
		return err
	}

	return nil
}

// GetQid returns the id of the queue of the organization orgID.
func (s *DefaultTaskScheduler) GetQid(queue, orgID string) (string, error) {
	var qid string

	if queue == "" {
		queue = s.DefaultQueue
	}

	// The queue names are unique inside an organization.
	req := &schema.Request{
		Route: v1.Schema.GetQueueRoute("get_qid"),
		Options: map[string]interface{}{
			":name": queue,
			"org":   orgID,
		},
		Target: &qid,
	}

	if err := s.Fetcher.Handle(req); err != nil {
		return "", err
	}
	if qid == "" {
		return "", fmt.Errorf("queue %s of the organization %s not found", queue, orgID)
	}
	return qid, nil
}

func (s *DefaultTaskScheduler) DelTask2Queue(tid, queue, orgID string) error {
	qid, err := s.GetQid(queue, orgID)
	if err != nil {
		return err
	}
	return s.DelTask2QueueByQid(tid, qid)
}

func (s *DefaultTaskScheduler) DelTask2QueueByQid(tid, qid string) error {
	req := &schema.Request{
		Route: v1.Schema.GetQueueRoute("del_task"),
		Options: map[string]interface{}{
			":qid": qid,
			":tid": tid,
		},
	}

	_, err := s.Fetcher.HandleAPIResponse(req)

	fmt.Println(fmt.Sprintf("Deleted task %s from queue %s", tid, qid))

	return err
}

func (s *DefaultTaskScheduler) AddTask2Queue(tid, queue, orgID string) error {
	qid, err := s.GetQid(queue, orgID)
	if err != nil {
		return err
	}
	return s.AddTask2QueueByQid(tid, qid)
}

func (s *DefaultTaskScheduler) AddTask2QueueByQid(tid, qid string) error {
	req := &schema.Request{
		Route: v1.Schema.GetQueueRoute("add_task"),
		Options: map[string]interface{}{
			":qid": qid,
			":tid": tid,
		},
	}

	_, err := s.Fetcher.HandleAPIResponse(req)

	return err
}
