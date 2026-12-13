/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodes

// RemotesColl is the collection of the remotes seen by the agents.
const RemotesColl = "AgentRemotes"

// Remote is an endpoint reachable by an agent through the ssh executor
// (a remote of the ssh-compose configuration of the agent). The agents
// send their remotes on the registration at startup: the remotes of a
// node are replaced at every restart of the agent. The credentials are
// never sent.
type Remote struct {
	ID string `json:"id"`
	// Node: document id of the node, node id of the agent process.
	NodeDocID string `json:"node_doc_id"`
	NodeID    string `json:"nodeid"`
	OrgID     string `json:"organization_id"`
	TokenID   string `json:"token_id"`
	Hostname  string `json:"hostname"`

	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user,omitempty"`
	AuthMethod string `json:"auth_method,omitempty"`
	// Tunnel chain (names or hosts of the hops).
	Chain   []string `json:"chain,omitempty"`
	Default bool     `json:"default,omitempty"`
	// TPath is the directory of the tasks on the remote (option
	// mottainai_remote_tpath of the remote or agent.ssh_build_path).
	TPath string `json:"tpath,omitempty"`

	UpdatedTime string `json:"updated_time"`
}

// RemoteDocID returns the id of the document of a remote of a node.
func RemoteDocID(nodeDocID, name string) string {
	return NodeDocID(nodeDocID, "remote:"+name)
}
