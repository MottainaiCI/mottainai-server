/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// NewAgentClient returns the client used by the agents: every request is
// authenticated with the headers
//
//	Authorization: Agent <token>
//	X-Mottainai-Node-Id: <nodeid>
func NewAgentClient(host, token, nodeID string, config *setting.Config) HttpClient {
	f := NewBasicClient(config).(*Fetcher)
	f.SetBaseURL(host)
	f.SetAgentCredentials(token, nodeID)
	return f
}

// NewAgentClientFromConfig returns the agent client with the token and
// the node id of the agent configuration (agent.token and the node id
// resolved on startup).
func NewAgentClientFromConfig(config *setting.Config) HttpClient {
	token, _ := config.GetAgent().GetToken()
	return NewAgentClient(config.GetWeb().AppURL, token, config.GetAgent().NodeID, config)
}

// NewAgentFetcher returns an agent client for the task docID.
func NewAgentFetcher(docID string, config *setting.Config) HttpClient {
	f := NewAgentClientFromConfig(config)
	f.Doc(docID)
	return f
}

// SetAgentCredentials sets the agent token and the node id used to
// authenticate the requests (they win over the user token).
func (f *Fetcher) SetAgentCredentials(token, nodeID string) {
	f.AgentToken = token
	f.NodeID = nodeID
}
