/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package v1 defines the route table of the version 1 of the API. The
// table is shared by the server (registration of the handlers) and by
// the clients (CLI, agent, scheduler).
package v1

import (
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
)

const (
	// Version of the API.
	Version = "v1"
	// Prefix of all the routes of the version.
	Prefix = "/api/" + Version
)

func get(p string) schema.Route  { return &schema.APIRoute{Path: Prefix + p, Type: "get"} }
func del(p string) schema.Route  { return &schema.APIRoute{Path: Prefix + p, Type: "delete"} }
func post(p string) schema.Route { return &schema.APIRoute{Path: Prefix + p, Type: "post"} }
func put(p string) schema.Route  { return &schema.APIRoute{Path: Prefix + p, Type: "put"} }
func postForm(p string) schema.Route {
	return &schema.APIRoute{Path: Prefix + p, Type: "post", ContentType: schema.ContentTypeFormUrlEncoded}
}
func postJSON(p string) schema.Route {
	return &schema.APIRoute{Path: Prefix + p, Type: "post", ContentType: schema.ContentTypeJson}
}
func putJSON(p string) schema.Route {
	return &schema.APIRoute{Path: Prefix + p, Type: "put", ContentType: schema.ContentTypeJson}
}
func delJSON(p string) schema.Route {
	return &schema.APIRoute{Path: Prefix + p, Type: "delete", ContentType: schema.ContentTypeJson}
}

var Schema schema.RouteGenerator = &schema.APIRouteGenerator{
	Auth: map[string]schema.Route{
		// Authentication providers enabled (local, ldap, github, gitea).
		"providers": get("/auth/providers"),
		// Login with user/password: {provider, username, password}.
		// Without provider the password providers are tried in order.
		"login":    postForm("/auth/login"),
		"logout":   post("/auth/logout"),
		"register": postForm("/auth/register"),
		// Signed in user.
		"user": get("/auth/user"),
		// Password of the signed in user ({current_password, password,
		// password_confirm}). Only for the local accounts.
		"password": putJSON("/auth/password"),
		// OAuth: start the login (or the link of the account with
		// ?link=true) with a provider and the callback of the provider.
		"oauth_begin":    get("/auth/oauth/:provider"),
		"oauth_callback": get("/auth/oauth/:provider/callback"),
		// Unlink the identity of a provider from the signed in user.
		"oauth_unlink":  del("/auth/oauth/:provider"),
		"captcha_new":   get("/auth/captcha"),
		"captcha_image": get("/auth/captcha/:id"),
	},
	Setting: map[string]schema.Route{
		"show_all": get("/settings"),
		"create":   postForm("/settings"),
		"update":   &schema.APIRoute{Path: Prefix + "/settings/:key", Type: "put", ContentType: schema.ContentTypeFormUrlEncoded},
		"remove":   del("/settings/:key"),
	},
	Stats: map[string]schema.Route{
		// Statistics visible to the user: the tasks of the user and of
		// the projects of the user.
		"info":  get("/stats"),
		"daily": get("/stats/daily"),
		// Statistics of an organization (managers of the organization).
		"org_info":  get("/orgs/:org/stats"),
		"org_daily": get("/orgs/:org/stats/daily"),
		// Statistics of the whole platform and per organization
		// (superadmin).
		"platform":      get("/stats/platform"),
		"platform_orgs": get("/stats/platform/orgs"),
		"daily_refresh": post("/stats/daily/refresh"),
		"dashboard":     get("/stats/dashboard"),
	},
	Storage: map[string]schema.Route{
		// ?org=&project=&scope=
		"show_all": get("/storages"),
		// {org, project, scope (org|project|user|personal), name}
		"create": postJSON("/storages"),
		// ?ref=<ref>[&org=&project=|&task=]
		"resolve":        get("/storages/resolve"),
		"show":           get("/storages/:id"),
		"update":         putJSON("/storages/:id"),
		"delete":         del("/storages/:id"),
		"show_artefacts": get("/storages/:id/files"),
		"upload":         postForm("/storages/:id/files"),
		"remove_path":    delJSON("/storages/:id/files"),
		// Clone in another project: {org, project, scope, name}
		"clone": postJSON("/storages/:id/clone"),
		// Projects of the organization allowed to use the storage.
		"projects": putJSON("/storages/:id/projects"),
	},
	Token: map[string]schema.Route{
		"show":   get("/tokens"),
		"create": post("/tokens"),
		"delete": del("/tokens/:id"),
		// New expiration of a token ({"expires": "90d"}).
		"renew": putJSON("/tokens/:id/expiration"),
	},
	User: map[string]schema.Route{
		// Paginated (?page=&page_size=&search=): in community mode the
		// managers get the directory of all the registered users.
		"show_all": get("/users"),
		// Autocomplete: users whose name starts with ?q= (case
		// insensitive, ?limit= default 10, max 50), same visibility of
		// the list: [{id, name, email}].
		"suggest":     get("/suggest/users"),
		"show":        get("/users/:id"),
		"create":      postForm("/users"),
		"edit":        &schema.APIRoute{Path: Prefix + "/users/:id", Type: "put", ContentType: schema.ContentTypeFormUrlEncoded},
		"delete":      del("/users/:id"),
		"set_admin":   post("/users/:id/admin"),
		"unset_admin": del("/users/:id/admin"),
	},
	Namespace: map[string]schema.Route{
		// ?org=&project=&scope=&owner=
		"show_all": get("/namespaces"),
		// {org, project, scope (project|user), name, visibility, cache}
		"create": postJSON("/namespaces"),
		// ?ref=<ref>[&org=&project=|&task=]
		"resolve": get("/namespaces/resolve"),
		"show":    get("/namespaces/:id"),
		// {visibility, cache}
		"update": putJSON("/namespaces/:id"),
		"delete": del("/namespaces/:id"),
		// Files of the namespace.
		"show_artefacts": get("/namespaces/:id/files"),
		"upload":         postForm("/namespaces/:id/files"),
		"remove":         delJSON("/namespaces/:id/files"),
		// Synchronization of the artefacts of a task: the namespace
		// becomes equal to the artefacts (only the changed files are
		// copied). {task}
		"tag": postJSON("/namespaces/:id/tag"),
		// Copies the artefacts of a task without removing the files.
		"append": postJSON("/namespaces/:id/append"),
		// {source, delete, dry_run, filters}
		"sync": postJSON("/namespaces/:id/sync"),
		// Mirror of another namespace: sync with delete. {source}
		"clone": postJSON("/namespaces/:id/clone"),
		// Tar stream of the files (?compression=none|gz|zstd|xz|bz2,
		// &filter=<regex>) and upload of a tar stream.
		"archive":        get("/namespaces/:id/archive"),
		"archive_upload": post("/namespaces/:id/archive"),
		// Export with a specfile of tar-formers (filters and renames).
		"archive_export": postJSON("/namespaces/:id/archive/export"),
		// Migration of the files to another backend (managers of the
		// organization): {backend, delete_source}; the namespace is
		// read-only during the migration. DELETE cancels a failed
		// migration (?force=true also a running one).
		"migrate":        postJSON("/namespaces/:id/migrate"),
		"migrate_cancel": del("/namespaces/:id/migrate"),
		// Backends available for the namespaces (default first).
		"backends": get("/namespace-backends"),
		// Quota of the namespace: {limit: "10G"}
		"quota":        get("/namespaces/:id/quota"),
		"quota_set":    putJSON("/namespaces/:id/quota"),
		"quota_delete": del("/namespaces/:id/quota"),
	},
	Alias: map[string]schema.Route{
		"show_all": get("/aliases"),
		"show":     get("/aliases/:alias"),
		// {namespace}
		"set":    putJSON("/aliases/:alias"),
		"delete": del("/aliases/:alias"),
	},
	WebHook: map[string]schema.Route{
		"show_all":        get("/webhooks"),
		"create":          post("/webhooks/:type"),
		"show":            get("/webhooks/:id"),
		"delete":          del("/webhooks/:id"),
		"update_task":     postForm("/webhooks/:id/task"),
		"delete_task":     del("/webhooks/:id/task"),
		"update_pipeline": postForm("/webhooks/:id/pipeline"),
		"delete_pipeline": del("/webhooks/:id/pipeline"),
		"set_field":       postForm("/webhooks/:id/fields"),
	},
	Audit: map[string]schema.Route{
		// Audit trail: superadmins all the events, the other users only
		// their operations (same filters of the organization trail).
		"show_all": get("/audit"),
	},
	Organization: map[string]schema.Route{
		// Paginated (?page=&page_size=&search=); ?all=true in community
		// mode lists all the organizations (directory).
		"show_all": get("/orgs"),
		// Autocomplete: organizations whose name starts with ?q=
		// (?all=true: directory in community mode): [{id, name, role}].
		"suggest":    get("/suggest/orgs"),
		"create":     postJSON("/orgs"),
		"show":       get("/orgs/:org"),
		"delete":     del("/orgs/:org"),
		"set_member": putJSON("/orgs/:org/members"),
		// Managers of the organization (visible to the members).
		"managers": get("/orgs/:org/managers"),
		// Backends of the namespaces usable by the organization (form of
		// creation of the namespaces) and their configuration
		// (superadmins): {backends: [...], default}.
		"namespace_backends":     get("/orgs/:org/namespace-backends"),
		"namespace_backends_set": putJSON("/orgs/:org/namespace-backends"),
		// Audit trail of the organization (managers): ?user_id=&action=
		// &source=&resource=&resource_id=&task_id=&search=&page=&page_size=
		"audit": get("/orgs/:org/audit"),

		"project_show_all":   get("/orgs/:org/projects"),
		"project_create":     postJSON("/orgs/:org/projects"),
		"project_show":       get("/orgs/:org/projects/:project"),
		"project_update":     putJSON("/orgs/:org/projects/:project"),
		"project_delete":     del("/orgs/:org/projects/:project"),
		"project_set_member": putJSON("/orgs/:org/projects/:project/members"),
		"project_resource":   postJSON("/orgs/:org/projects/:project/resources"),
		"project_tasks":      get("/orgs/:org/projects/:project/tasks"),
		"project_pipelines":  get("/orgs/:org/projects/:project/pipelines"),

		// ACL of namespaces, storages and secrets
		"acl_show_all": get("/orgs/:org/acl"),
		"acl_show":     get("/acl/:kind/:resource"),
		"acl_set":      putJSON("/acl/:kind/:resource"),
		"acl_delete":   del("/acl/:kind/:resource"),

		// Agent tokens of the organization
		"agent_token_show_all": get("/orgs/:org/agent-tokens"),
		"agent_token_create":   postJSON("/orgs/:org/agent-tokens"),
		"agent_token_show":     get("/orgs/:org/agent-tokens/:id"),
		"agent_token_delete":   del("/orgs/:org/agent-tokens/:id"),
		"agent_token_revoke":   post("/orgs/:org/agent-tokens/:id/revoke"),
		// New expiration of an agent token ({"expires": "90d"}).
		"agent_token_expiration":   putJSON("/orgs/:org/agent-tokens/:id/expiration"),
		"agent_token_queues_set":   putJSON("/orgs/:org/agent-tokens/:id/queues"),
		"agent_token_queues_clear": del("/orgs/:org/agent-tokens/:id/queues"),
		// Projects whose tasks the nodes of the token can run
		// ({"projects": ["web", "ci"]}; clear: all the projects).
		"agent_token_projects_set":   putJSON("/orgs/:org/agent-tokens/:id/projects"),
		"agent_token_projects_clear": del("/orgs/:org/agent-tokens/:id/projects"),

		// Agents (nodes) of the organization
		"node_show_all":     get("/orgs/:org/agents"),
		"node_show":         get("/orgs/:org/agents/:id"),
		"node_delete":       del("/orgs/:org/agents/:id"),
		"node_queues_set":   putJSON("/orgs/:org/agents/:id/queues"),
		"node_queues_clear": del("/orgs/:org/agents/:id/queues"),

		// Quotas of the organization and of its namespaces
		"quota_show_all": get("/orgs/:org/quotas"),
		"quota_set":      putJSON("/orgs/:org/quotas/:area"),
		"quota_delete":   del("/orgs/:org/quotas/:area"),

		// Integrations of the organization (SCM providers, e.g.
		// github-app; managers): creation (specification of the
		// provider, optionally with a browser step), connections (e.g.
		// installations of a GitHub App) linked with a browser flow and
		// mapping of their repositories to the projects.
		"integration_show_all":    get("/orgs/:org/integrations"),
		"integration_create":      postJSON("/orgs/:org/integrations/:provider"),
		"integration_show":        get("/orgs/:org/integrations/:provider/:id"),
		"integration_update":      putJSON("/orgs/:org/integrations/:provider/:id"),
		"integration_delete":      del("/orgs/:org/integrations/:provider/:id"),
		"integration_connect":     get("/orgs/:org/integrations/:provider/:id/connect"),
		"integration_connections": get("/orgs/:org/integrations/:provider/:id/connections"),
		"integration_repos":       get("/orgs/:org/integrations/:provider/:id/connections/:conn/repositories"),
		"integration_repos_set":   putJSON("/orgs/:org/integrations/:provider/:id/connections/:conn/repositories"),
		"integration_disconnect":  del("/orgs/:org/integrations/:provider/:id/connections/:conn"),

		// Launchers of the organization: inventory of the definitions of
		// tasks and pipelines of the projects (key organization and name,
		// any string escaped in the path), started only by run by the
		// authorized users with the identity of the owner.
		"launcher_show_all": get("/orgs/:org/launchers"),
		"launcher_create":   postJSON("/orgs/:org/launchers"),
		"launcher_show":     get("/orgs/:org/launchers/:name"),
		"launcher_update":   putJSON("/orgs/:org/launchers/:name"),
		"launcher_delete":   del("/orgs/:org/launchers/:name"),
		"launcher_run":      post("/orgs/:org/launchers/:name/run"),
		"launcher_runs":     get("/orgs/:org/launchers/:name/runs"),

		// Remotes reachable by the agents with the ssh executor (sent by
		// the agents at the start): ?name=
		"remote_show_all": get("/orgs/:org/remotes"),
		"node_remotes":    get("/orgs/:org/agents/:id/remotes"),

		// Repositories of the projects: git repository and branch with
		// the workflows (task, pipeline, gitlab, argo) and the IaC
		// (opentofu, lxd-compose, ssh-compose). Read: readers of the
		// project, run: writers, changes: admins of the project.
		"repository_show_all": get("/orgs/:org/projects/:project/repositories"),
		"repository_create":   postJSON("/orgs/:org/projects/:project/repositories"),
		"repository_show":     get("/orgs/:org/projects/:project/repositories/:name"),
		"repository_update":   putJSON("/orgs/:org/projects/:project/repositories/:name"),
		"repository_delete":   del("/orgs/:org/projects/:project/repositories/:name"),
		// Run of a workflow: {workflow, action, commit, environment}.
		"repository_run": postJSON("/orgs/:org/projects/:project/repositories/:name/run"),
		// State of the workflows (deployed infrastructure).
		"repository_state": get("/orgs/:org/projects/:project/repositories/:name/state"),
		// Events and reports of the actions (?workflow=&task_id=&type=
		// &page=&page_size=).
		"repository_events":  get("/orgs/:org/projects/:project/repositories/:name/events"),
		"repository_reports": get("/orgs/:org/projects/:project/repositories/:name/reports"),
		"repository_report":  get("/orgs/:org/projects/:project/repositories/:name/reports/:id"),

		// Schedulers of the organization
		"scheduler_show_all":     get("/orgs/:org/schedulers"),
		"scheduler_show":         get("/orgs/:org/schedulers/:id"),
		"scheduler_delete":       del("/orgs/:org/schedulers/:id"),
		"scheduler_queues_set":   putJSON("/orgs/:org/schedulers/:id/queues"),
		"scheduler_queues_clear": del("/orgs/:org/schedulers/:id/queues"),
	},
	Repository: map[string]schema.Route{
		// Agents: events, reports and state of the workflow of the task
		// in execution ({task, ...}).
		"event":  postJSON("/repositories/:id/events"),
		"report": postJSON("/repositories/:id/reports"),
		"state":  putJSON("/repositories/:id/state"),
	},
	Scheduler: map[string]schema.Route{
		// Registration and heartbeat of a scheduler: the response
		// contains the queues to monitor (runtime remapping).
		"heartbeat": putJSON("/schedulers/:id"),
		"show_all":  get("/schedulers"),
	},
	Integration: map[string]schema.Route{
		// SCM providers available.
		"providers": get("/integrations/providers"),
		// Browser callbacks of the platform (validated by the signed
		// state of the provider): they redirect to the dashboard (or
		// ?format=json). E.g. github-app: manifest and setup.
		"callback": get("/integrations/:provider/:id/callback/:step"),
		// Events of the platform (verified by the provider).
		"webhook": post("/integrations/:provider/:id/webhook"),
	},
	Instance: map[string]schema.Route{
		// History of the server instances (superadmin):
		// ?hostname=&service=&status= (running, stopped, unreachable).
		"show_all": get("/instances"),
		// Instance with its configuration (without credentials).
		"show":   get("/instances/:id"),
		"delete": del("/instances/:id"),
	},
	Secret: map[string]schema.Route{
		"show_all":     get("/secrets"),
		"create":       post("/secrets/:name"),
		"show":         get("/secrets/:id"),
		"show_by_name": get("/secrets/name/:name"),
		"delete":       del("/secrets/:id"),
		"set_field":    postForm("/secrets/:id/fields"),
	},
	Node: map[string]schema.Route{
		// System administrators
		"show_all": get("/nodes"),
		"show":     get("/nodes/:id"),
		"delete":   del("/nodes/:id"),
		// Agents: registration and tasks of the calling node
		"register":   postJSON("/nodes/register"),
		"self_tasks": get("/nodes/self/tasks"),
	},
	NodeQueue: map[string]schema.Route{
		"show_all":     get("/nodequeues"),
		"create":       postJSON("/nodequeues"),
		"show":         get("/nodequeues/:id"),
		"show_byagent": get("/nodequeues/node/:nodeid"),
		"delete":       delJSON("/nodequeues"),
		"delete_byid":  del("/nodequeues/:id"),
		"add_task":     &schema.APIRoute{Path: Prefix + "/nodequeues/tasks/:queue/:tid", Type: "put", ContentType: schema.ContentTypeJson},
		"del_task":     delJSON("/nodequeues/tasks/:queue/:tid"),
	},
	Queue: map[string]schema.Route{
		"show_all": get("/queues"),
		"get_qid":  get("/queues/name/:name"),
		"create":   postJSON("/queues/name/:name"),
		"show":     get("/queues/:qid"),
		"delete":   del("/queues/:qid"),
		"reset":    post("/queues/:qid/reset"),

		"add_task":                 post("/queues/:qid/tasks/:tid"),
		"del_task":                 del("/queues/:qid/tasks/:tid"),
		"add_task_in_progress":     post("/queues/:qid/tasks-in-progress/:tid"),
		"del_task_in_progress":     del("/queues/:qid/tasks-in-progress/:tid"),
		"add_pipeline":             post("/queues/:qid/pipelines/:pid"),
		"del_pipeline":             del("/queues/:qid/pipelines/:pid"),
		"add_pipeline_in_progress": post("/queues/:qid/pipelines-in-progress/:pid"),
		"del_pipeline_in_progress": del("/queues/:qid/pipelines-in-progress/:pid"),
	},
	Task: map[string]schema.Route{
		"show_all":          get("/tasks"),
		"show_all_filtered": get("/tasks/search"),
		"status":            get("/tasks/status/:status"),
		"create":            postForm("/tasks"),
		"as_json":           get("/tasks/:id"),
		"as_yaml":           get("/tasks/:id.yaml"),
		"delete":            del("/tasks/:id"),
		"start":             post("/tasks/:id/start"),
		"stop":              post("/tasks/:id/stop"),
		"clone":             post("/tasks/:id/clone"),

		// Agents: updates of the task in execution.
		"update":       post("/tasks/:id/update"),
		"update_field": post("/tasks/:id/field"),
		"update_node":  post("/tasks/:id/node"),
		"append":       postForm("/tasks/:id/output"),

		"stream_output": get("/tasks/:id/output/stream/:pos"),
		"tail_output":   get("/tasks/:id/output/tail/:pos"),

		// Artefacts of the task
		"artefact_list":     get("/tasks/:id/artefacts"),
		"artefact_upload":   postForm("/tasks/:id/artefacts"),
		"all_artefact_list": get("/artefacts"),
		// Tar stream of the artefacts (?compression=&filter=) and upload
		// of the artefacts as tar stream (agents).
		"artefact_archive":        get("/tasks/:id/artefacts/archive"),
		"artefact_archive_upload": post("/tasks/:id/artefacts/archive"),
		"artefact_archive_export": postJSON("/tasks/:id/artefacts/archive/export"),

		// Agents: storages and secrets of the task
		"storage_key":      postJSON("/tasks/:id/storage-key"),
		"storage_files":    get("/tasks/:id/storages/:sid/files"),
		"storage_download": get("/tasks/:id/storages/:sid/files/*"),
		"secrets":          post("/tasks/:id/secrets"),

		// Plans
		"plan_list":   get("/plans"),
		"create_plan": postForm("/plans"),
		"plan_show":   get("/plans/:id"),
		"plan_delete": del("/plans/:id"),

		// Pipelines
		"pipeline_list":      get("/pipelines"),
		"create_pipeline":    postForm("/pipelines"),
		"pipeline_show":      get("/pipelines/:id"),
		"pipeline_as_yaml":   get("/pipelines/:id.yaml"),
		"pipeline_delete":    del("/pipelines/:id"),
		"pipeline_completed": post("/pipelines/:id/completed"),

		// Build log of the task (file server, outside of the API).
		// :key is the key of the artefacts of the task (artefacts_key).
		"task_log": &schema.APIRoute{Path: "/artefact/:key/build_:id.log", Type: "get"},
	},
}
