/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/url"
	"strconv"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
)

// The types of the repositories are in pkg/repository (not imported to
// avoid the import cycle with pkg/tasks): the functions decode the
// responses in the target in input.

func repositoryOpts(org, prj, name string) map[string]interface{} {
	return map[string]interface{}{":org": org, ":project": prj, ":name": url.PathEscape(name)}
}

// PageOpts are the options of the paginated lists.
type PageOpts struct {
	Page     int
	PageSize int
	Search   string
	// Additional filters of the query (e.g. workflow, task_id, type).
	Filters map[string]string
}

// apply adds the options to the request: the options that aren't
// parameters of the path are sent as query parameters.
func (p PageOpts) apply(opts map[string]interface{}) map[string]interface{} {
	if p.Page > 0 {
		opts["page"] = strconv.Itoa(p.Page)
	}
	if p.PageSize > 0 {
		opts["page_size"] = strconv.Itoa(p.PageSize)
	}
	if p.Search != "" {
		opts["search"] = p.Search
	}
	for k, v := range p.Filters {
		if v != "" {
			opts[k] = v
		}
	}
	return opts
}

// RepositoryList returns a page of the repositories of the project.
func RepositoryList(c HttpClient, org, prj string, p PageOpts, target interface{}) error {
	return orgCall(c, "repository_show_all", p.apply(projectOpts(org, prj)), nil, target)
}

// RepositoryShow returns a repository.
func RepositoryShow(c HttpClient, org, prj, name string, target interface{}) error {
	return orgCall(c, "repository_show", repositoryOpts(org, prj, name), nil, target)
}

// RepositoryCreate adds a repository to the project (spec: name, url,
// branch, secret, properties, workflows, iac).
func RepositoryCreate(c HttpClient, org, prj string, spec interface{}, target interface{}) error {
	return orgCall(c, "repository_create", projectOpts(org, prj), spec, target)
}

// RepositoryUpdate changes a repository.
func RepositoryUpdate(c HttpClient, org, prj, name string, spec interface{}, target interface{}) error {
	return orgCall(c, "repository_update", repositoryOpts(org, prj, name), spec, target)
}

// RepositoryDelete removes a repository.
func RepositoryDelete(c HttpClient, org, prj, name string) error {
	return orgCall(c, "repository_delete", repositoryOpts(org, prj, name), nil, nil)
}

// RepositoryRun executes a workflow ({workflow, action, commit,
// environment}).
func RepositoryRun(c HttpClient, org, prj, name string, spec interface{}, target interface{}) error {
	return orgCall(c, "repository_run", repositoryOpts(org, prj, name), spec, target)
}

// RepositoryState returns the state of the workflows.
func RepositoryState(c HttpClient, org, prj, name string, target interface{}) error {
	return orgCall(c, "repository_state", repositoryOpts(org, prj, name), nil, target)
}

// RepositoryEvents returns a page of the events.
func RepositoryEvents(c HttpClient, org, prj, name string, p PageOpts, target interface{}) error {
	return orgCall(c, "repository_events", p.apply(repositoryOpts(org, prj, name)), nil, target)
}

// RepositoryReports returns a page of the reports (without content).
func RepositoryReports(c HttpClient, org, prj, name string, p PageOpts, target interface{}) error {
	return orgCall(c, "repository_reports", p.apply(repositoryOpts(org, prj, name)), nil, target)
}

// RepositoryReport returns a report with its content.
func RepositoryReport(c HttpClient, org, prj, name, id string, target interface{}) error {
	opts := repositoryOpts(org, prj, name)
	opts[":id"] = id
	return orgCall(c, "repository_report", opts, nil, target)
}

// Agents: events, reports and state of the workflow of the task in
// execution. The body contains the fields of repository.Event,
// repository.Report and repository.State; the task is added here.

func withTask(taskID string, body map[string]interface{}) map[string]interface{} {
	ans := map[string]interface{}{}
	for k, v := range body {
		ans[k] = v
	}
	ans["task"] = taskID
	return ans
}

// RepositoryAddEvent records an event of the workflow of the task.
func RepositoryAddEvent(c HttpClient, repoID, taskID string, ev map[string]interface{}) error {
	return routeCall(c, v1.Schema.GetRepositoryRoute("event"), map[string]interface{}{":id": repoID},
		withTask(taskID, ev), nil)
}

// RepositoryAddReport stores a report of the workflow of the task.
func RepositoryAddReport(c HttpClient, repoID, taskID string, rep map[string]interface{}) error {
	return routeCall(c, v1.Schema.GetRepositoryRoute("report"), map[string]interface{}{":id": repoID},
		withTask(taskID, rep), nil)
}

// RepositorySetState updates the state of the workflow of the task.
func RepositorySetState(c HttpClient, repoID, taskID string, st map[string]interface{}) error {
	return routeCall(c, v1.Schema.GetRepositoryRoute("state"), map[string]interface{}{":id": repoID},
		withTask(taskID, st), nil)
}

// AuditList returns a page of the audit trail (superadmins all, the
// other users their operations) or of an organization (org not empty,
// managers).
func AuditList(c HttpClient, org string, p PageOpts, target interface{}) error {
	if org != "" {
		return orgCall(c, "audit", p.apply(orgOpts(org)), nil, target)
	}
	return routeCall(c, v1.Schema.GetAuditRoute("show_all"), p.apply(map[string]interface{}{}), nil, target)
}

// RemoteList returns the remotes of the agents of the organization
// (node: document id of a node, optional).
func RemoteList(c HttpClient, org, node, name string, target interface{}) error {
	if node != "" {
		return orgCall(c, "node_remotes", map[string]interface{}{":org": org, ":id": node}, nil, target)
	}
	opts := orgOpts(org)
	if name != "" {
		opts["name"] = name
	}
	return orgCall(c, "remote_show_all", opts, nil, target)
}

// OrgManagers returns the managers of the organization.
func OrgManagers(c HttpClient, org string, target interface{}) error {
	return orgCall(c, "managers", orgOpts(org), nil, target)
}
