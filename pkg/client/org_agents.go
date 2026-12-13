/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
)

// AgentTokenSpec is the body of the creation of an agent token.
type AgentTokenSpec struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Duration (e.g. 720h, 30d) or RFC3339 date. Empty: no expiration.
	Expires string `json:"expires,omitempty"`
}

// AgentTokenCreated is the token created: Token is the secret in clear
// returned only on creation.
type AgentTokenCreated struct {
	nodes.AgentToken
	Token string `json:"token"`
}

// QueuesSpec is the body of the override of the queues.
type QueuesSpec struct {
	Queues      map[string]int `json:"queues"`
	Concurrency int            `json:"concurrency"`
}

func orgItemOpts(org, id string) map[string]interface{} {
	return map[string]interface{}{":org": org, ":id": id}
}

// ---------------------------------------------------------------------
// Agent tokens
// ---------------------------------------------------------------------

func AgentTokenList(c HttpClient, org string) ([]nodes.AgentToken, error) {
	list := []nodes.AgentToken{}
	err := orgCall(c, "agent_token_show_all", orgOpts(org), nil, &list)
	return list, err
}

func AgentTokenCreate(c HttpClient, org string, spec AgentTokenSpec) (*AgentTokenCreated, error) {
	var t AgentTokenCreated
	err := orgCall(c, "agent_token_create", orgOpts(org), spec, &t)
	return &t, err
}

func AgentTokenShow(c HttpClient, org, id string) (*nodes.AgentToken, error) {
	var t nodes.AgentToken
	err := orgCall(c, "agent_token_show", orgItemOpts(org, id), nil, &t)
	return &t, err
}

// AgentTokenSetExpiration changes the expiration of an agent token: a
// duration (e.g. 720h, 90d), a RFC3339 date or "never".
func AgentTokenSetExpiration(c HttpClient, org, id, expires string) (*nodes.AgentToken, error) {
	var t nodes.AgentToken
	err := orgCall(c, "agent_token_expiration", orgItemOpts(org, id),
		map[string]string{"expires": expires}, &t)
	return &t, err
}

func AgentTokenRevoke(c HttpClient, org, id string) (*nodes.AgentToken, error) {
	var t nodes.AgentToken
	err := orgCall(c, "agent_token_revoke", orgItemOpts(org, id), nil, &t)
	return &t, err
}

func AgentTokenDelete(c HttpClient, org, id string) error {
	return orgCall(c, "agent_token_delete", orgItemOpts(org, id), nil, nil)
}

// AgentTokenSetQueues sets (spec != nil) or clears (spec == nil) the
// queues override of all the nodes of the token.
func AgentTokenSetQueues(c HttpClient, org, id string, spec *QueuesSpec) (*nodes.AgentToken, error) {
	var t nodes.AgentToken
	var err error
	if spec != nil {
		err = orgCall(c, "agent_token_queues_set", orgItemOpts(org, id), spec, &t)
	} else {
		err = orgCall(c, "agent_token_queues_clear", orgItemOpts(org, id), nil, &t)
	}
	return &t, err
}

// AgentTokenSetProjects restricts the nodes of the token to the projects
// (names); nil removes the override (all the projects).
func AgentTokenSetProjects(c HttpClient, org, id string, projects []string) (*nodes.AgentToken, error) {
	var t nodes.AgentToken
	var err error
	if projects != nil {
		err = orgCall(c, "agent_token_projects_set", orgItemOpts(org, id),
			map[string]interface{}{"projects": projects}, &t)
	} else {
		err = orgCall(c, "agent_token_projects_clear", orgItemOpts(org, id), nil, &t)
	}
	return &t, err
}

// ---------------------------------------------------------------------
// Nodes of the organization
// ---------------------------------------------------------------------

func OrgNodeList(c HttpClient, org string) ([]nodes.Node, error) {
	list := []nodes.Node{}
	err := orgCall(c, "node_show_all", orgOpts(org), nil, &list)
	return list, err
}

func OrgNodeShow(c HttpClient, org, id string) (*nodes.Node, error) {
	var n nodes.Node
	err := orgCall(c, "node_show", orgItemOpts(org, id), nil, &n)
	return &n, err
}

func OrgNodeDelete(c HttpClient, org, id string) error {
	return orgCall(c, "node_delete", orgItemOpts(org, id), nil, nil)
}

// OrgNodeSetQueues sets (spec != nil) or clears (spec == nil) the queues
// override of the node.
func OrgNodeSetQueues(c HttpClient, org, id string, spec *QueuesSpec) (*nodes.Node, error) {
	var n nodes.Node
	var err error
	if spec != nil {
		err = orgCall(c, "node_queues_set", orgItemOpts(org, id), spec, &n)
	} else {
		err = orgCall(c, "node_queues_clear", orgItemOpts(org, id), nil, &n)
	}
	return &n, err
}

// ---------------------------------------------------------------------
// Schedulers of the organization
// ---------------------------------------------------------------------

// OrgSchedulerList returns the schedulers of the organization with the
// queues that they monitor.
func OrgSchedulerList(c HttpClient, org string) ([]queues.SchedulerView, error) {
	list := []queues.SchedulerView{}
	err := orgCall(c, "scheduler_show_all", orgOpts(org), nil, &list)
	return list, err
}

// OrgSchedulerShow returns a scheduler of the organization.
func OrgSchedulerShow(c HttpClient, org, id string) (*queues.SchedulerView, error) {
	var s queues.SchedulerView
	err := orgCall(c, "scheduler_show", orgItemOpts(org, id), nil, &s)
	return &s, err
}

// OrgSchedulerDelete removes the registration of a scheduler.
func OrgSchedulerDelete(c HttpClient, org, id string) error {
	return orgCall(c, "scheduler_delete", orgItemOpts(org, id), nil, nil)
}

// OrgSchedulerSetQueues remaps (spec != nil) the queues monitored by the
// scheduler or restores (spec == nil) the queues of its configuration.
func OrgSchedulerSetQueues(c HttpClient, org, id string, spec *queues.SchedulerQueues) (*queues.SchedulerView, error) {
	var s queues.SchedulerView
	var err error
	if spec != nil {
		err = orgCall(c, "scheduler_queues_set", orgItemOpts(org, id), spec, &s)
	} else {
		err = orgCall(c, "scheduler_queues_clear", orgItemOpts(org, id), nil, &s)
	}
	return &s, err
}

// ---------------------------------------------------------------------
// Quotas of the organization
// ---------------------------------------------------------------------

// OrgQuotaList returns the quotas of the organization and of its
// namespaces with the usage.
func OrgQuotaList(c HttpClient, org string) ([]QuotaUsage, error) {
	list := []QuotaUsage{}
	err := orgCall(c, "quota_show_all", orgOpts(org), nil, &list)
	return list, err
}

// OrgQuotaSet sets the quota of the organization in an area
// (namespaces, storages, artefacts).
func OrgQuotaSet(c HttpClient, org, area, limit string) (*QuotaUsage, error) {
	var u QuotaUsage
	err := orgCall(c, "quota_set", map[string]interface{}{":org": org, ":area": area},
		map[string]string{"limit": limit}, &u)
	return &u, err
}

// OrgQuotaDelete removes the quota of the organization in an area.
func OrgQuotaDelete(c HttpClient, org, area string) error {
	return orgCall(c, "quota_delete", map[string]interface{}{":org": org, ":area": area}, nil, nil)
}

// QuotaUsage is a quota with its usage (see pkg/quota.Usage).
type QuotaUsage struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Ref            string `json:"ref"`
	OrgID          string `json:"organization_id"`
	Area           string `json:"area"`
	Path           string `json:"path"`
	LimitBytes     int64  `json:"limit_bytes"`
	Provider       string `json:"provider"`
	UsedBytes      int64  `json:"used_bytes"`
	AvailableBytes int64  `json:"available_bytes"`
	Error          string `json:"error,omitempty"`
}
