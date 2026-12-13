/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Source of the queues configuration of a node.
const (
	QueuesFromAgent = "agent"
	QueuesFromToken = "token"
	QueuesFromNode  = "node"
)

// Node is an agent process registered with an agent token. The node
// belongs to the organization of the token and it can run only the tasks
// of the projects of that organization.
type Node struct {
	ID       string `json:"ID"`
	NodeID   string `json:"nodeid" form:"nodeid"`
	OrgID    string `json:"organization_id" form:"organization_id"`
	TokenID  string `json:"token_id" form:"token_id"`
	Hostname string `json:"hostname" form:"hostname"`

	LastReport string   `json:"last_report" form:"last_report"`
	Standalone bool     `json:"standalone" form:"standalone"`
	Executors  []string `json:"executors,omitempty" form:"executors"`

	// Effective queues and concurrency used by the scheduler.
	Queues       map[string]int `json:"queues" form:"queues"`
	Concurrency  int            `json:"concurrency" form:"concurrency"`
	QueuesSource string         `json:"queues_source,omitempty" form:"queues_source"`

	// Queues and concurrency defined in the configuration of the agent.
	AgentQueues      map[string]int `json:"agent_queues,omitempty" form:"agent_queues"`
	AgentConcurrency int            `json:"agent_concurrency,omitempty" form:"agent_concurrency"`

	// Queues defined by an administrator for this node.
	QueuesOverride *QueuesConfig `json:"queues_override,omitempty" form:"queues_override"`

	// Projects (ids) whose tasks the node can run, from the override of
	// the token: nil means all the projects of the organization.
	Projects []string `json:"projects,omitempty" form:"projects"`
}

// AllowsProject returns true if the node can run the tasks of the
// project.
func (t *Node) AllowsProject(projectID string) bool {
	if t == nil || t.Projects == nil {
		return true
	}
	for _, p := range t.Projects {
		if p == projectID {
			return true
		}
	}
	return false
}

// NodeRegisterResponse is the response of the registration (keepalive)
// of the agent. Queues and Concurrency are the effective configuration
// that the agent must use: they could be different from the agent
// configuration if an administrator has overridden them.
type NodeRegisterResponse struct {
	NumNodes     int            `json:"num_nodes"`
	Position     int            `json:"position"`
	TaskInQueue  bool           `json:"tasks_in_queue"`
	NodeUniqueId string         `json:"node_uid"`
	Queues       map[string]int `json:"queues,omitempty"`
	Concurrency  int            `json:"concurrency,omitempty"`
	QueuesSource string         `json:"queues_source,omitempty"`
}

// NodeDocID returns the id of the document of the node registered with
// the token.
func NodeDocID(tokenID, nodeID string) string {
	h := sha256.Sum256([]byte(tokenID + "\x00" + nodeID))
	return hex.EncodeToString(h[:16])
}

func NewFromJson(data []byte) Node {
	var t Node
	json.Unmarshal(data, &t)
	return t
}

func (resp *NodeRegisterResponse) ToJson() string {
	data, _ := json.Marshal(resp)
	return string(data)
}

func NewNodeFromMap(t map[string]interface{}) Node {
	var ans Node
	if data, err := json.Marshal(t); err == nil {
		json.Unmarshal(data, &ans)
	}
	if ans.ID == "" {
		if id, ok := t["id"].(string); ok {
			ans.ID = id
		}
	}
	return ans
}

// ApplyQueues calculates the effective queues of the node: the override
// of the node wins over the override of the token that wins over the
// configuration of the agent. The projects come from the override of the
// token.
func (t *Node) ApplyQueues(token *AgentToken) {
	t.Projects = nil
	if token != nil && token.ProjectsOverride != nil {
		t.Projects = append([]string{}, token.ProjectsOverride.Projects...)
	}
	switch {
	case t.QueuesOverride != nil:
		t.Queues = copyQueues(t.QueuesOverride.Queues)
		t.Concurrency = t.QueuesOverride.Concurrency
		t.QueuesSource = QueuesFromNode
	case token != nil && token.QueuesOverride != nil:
		t.Queues = copyQueues(token.QueuesOverride.Queues)
		t.Concurrency = token.QueuesOverride.Concurrency
		t.QueuesSource = QueuesFromToken
	default:
		t.Queues = copyQueues(t.AgentQueues)
		t.Concurrency = t.AgentConcurrency
		t.QueuesSource = QueuesFromAgent
	}
	if t.Concurrency <= 0 && t.AgentConcurrency > 0 {
		t.Concurrency = t.AgentConcurrency
	}
}

func copyQueues(q map[string]int) map[string]int {
	ans := make(map[string]int, len(q))
	for k, v := range q {
		ans[k] = v
	}
	return ans
}

func (t *Node) HasQueue(queue string) bool {
	_, ok := t.Queues[queue]
	return ok
}

// ToMap returns the document to store (without id).
func (t *Node) ToMap() map[string]interface{} {
	ans := map[string]interface{}{}
	if data, err := json.Marshal(t); err == nil {
		json.Unmarshal(data, &ans)
	}
	delete(ans, "ID")
	return ans
}
