/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
)

func authRoute(n string) schema.Route     { return v1.Schema.GetAuthRoute(n) }
func taskRoute(n string) schema.Route     { return v1.Schema.GetTaskRoute(n) }
func orgRoute(n string) schema.Route      { return v1.Schema.GetOrganizationRoute(n) }
func nodeRoute(n string) schema.Route     { return v1.Schema.GetNodeRoute(n) }
func queueRoute(n string) schema.Route    { return v1.Schema.GetQueueRoute(n) }
func nsRoute(n string) schema.Route       { return v1.Schema.GetNamespaceRoute(n) }
func storageRoute(n string) schema.Route  { return v1.Schema.GetStorageRoute(n) }
func schedRoute(n string) schema.Route    { return v1.Schema.GetSchedulerRoute(n) }
func instanceRoute(n string) schema.Route { return v1.Schema.GetInstanceRoute(n) }
func userRoute(n string) schema.Route     { return v1.Schema.GetUserRoute(n) }
func statsRoute(n string) schema.Route    { return v1.Schema.GetStatsRoute(n) }

// Doc is a JSON object returned by the API.
type Doc = map[string]interface{}

// Row is a row of a resource view.
type Row struct {
	ID    string
	Cells []string
	Raw   Doc
}

// Action is a verb on the selected row.
type Action struct {
	Key  string
	Name string
	// Mutating actions are disabled in read-only mode.
	Mutating bool
	// Confirm asks a confirmation (y/n) before the execution.
	Confirm bool
	// Run executes the action and returns the message to show.
	Run func(e *Env, r Row) (string, error)
}

// Resource is a kind of object of the server shown in a table.
type Resource struct {
	Name    string
	Aliases []string
	Short   string
	Columns []string
	// Scoped resources are filtered by the organization of the scope.
	Scoped bool
	// List returns the rows (arg is the argument of the command, e.g.
	// the status for ":tasks running").
	List func(e *Env, arg string) ([]Row, error)
	// Describe returns the object to show (default the raw document).
	Describe func(e *Env, r Row) (interface{}, error)
	// Enter is the command executed with enter (default describe).
	Enter func(e *Env, r Row) string
	// Logs follows the output of the row (tasks).
	Logs    bool
	Actions []Action
}

// Resources are the resources of the TUI in the order of the help.
var Resources []*Resource

// FindResource returns the resource of a name or alias.
func FindResource(name string) *Resource {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, r := range Resources {
		if r.Name == name {
			return r
		}
		for _, a := range r.Aliases {
			if a == name {
				return r
			}
		}
	}
	return nil
}

// --- helpers of the documents ---

func str(d Doc, keys ...string) string {
	for _, k := range keys {
		switch v := d[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		case bool:
			return strconv.FormatBool(v)
		}
	}
	return ""
}

func count(d Doc, key string) int {
	switch v := d[key].(type) {
	case []interface{}:
		return len(v)
	case map[string]interface{}:
		return len(v)
	}
	return 0
}

func itoa(n int) string { return strconv.Itoa(n) }

func joinKeys(d Doc, key string) string {
	m, ok := d[key].(map[string]interface{})
	if !ok {
		return ""
	}
	ans := make([]string, 0, len(m))
	for k, v := range m {
		ans = append(ans, fmt.Sprintf("%s:%v", k, v))
	}
	sort.Strings(ans)
	return strings.Join(ans, ",")
}

func joinList(d Doc, key string) string {
	l, ok := d[key].([]interface{})
	if !ok {
		return ""
	}
	ans := make([]string, 0, len(l))
	for _, v := range l {
		ans = append(ans, fmt.Sprint(v))
	}
	return strings.Join(ans, ",")
}

// parseTime parses the times of the server.
func parseTime(ts string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "20060102150405", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, ts); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// duration of a task (until now if running).
func duration(start, end string) string {
	s, ok := parseTime(start)
	if !ok {
		return ""
	}
	e, ok := parseTime(end)
	if !ok {
		e = time.Now()
	}
	if e.Before(s) {
		return ""
	}
	return ui.Duration(e.Sub(s).Round(time.Second))
}

// list decodes a JSON array in docs.
func list(e *Env, r schema.Route, opts map[string]interface{}) ([]Doc, error) {
	var docs []Doc
	err := e.Call(r, opts, &docs)
	return docs, err
}

// tuiPageSize is the size of the pages of the paginated lists (users,
// organizations).
const tuiPageSize = 100

// listPage reads a page of a paginated list ({items, total, page,
// page_size}) and returns the items and the total.
func listPage(e *Env, r schema.Route, opts map[string]interface{}) ([]Doc, int, error) {
	var p struct {
		Items []Doc `json:"items"`
		Total int   `json:"total"`
	}
	err := e.Call(r, opts, &p)
	return p.Items, p.Total, err
}

// listAll reads all the pages of a paginated list.
func listAll(e *Env, r schema.Route, opts map[string]interface{}) ([]Doc, error) {
	ans := []Doc{}
	for page := 1; ; page++ {
		o := map[string]interface{}{"page": strconv.Itoa(page), "page_size": strconv.Itoa(tuiPageSize)}
		for k, v := range opts {
			o[k] = v
		}
		docs, total, err := listPage(e, r, o)
		if err != nil {
			return nil, err
		}
		ans = append(ans, docs...)
		if len(docs) == 0 || len(ans) >= total {
			return ans, nil
		}
	}
}

// pageArgs returns the options of a paginated list from the argument of
// the command: the words are the search, a number is the page (e.g.
// ":users mario 2").
func pageArgs(arg string) map[string]interface{} {
	opts := map[string]interface{}{"page": "1", "page_size": strconv.Itoa(tuiPageSize)}
	search := []string{}
	for _, w := range strings.Fields(arg) {
		if n, err := strconv.Atoi(w); err == nil && n > 0 {
			opts["page"] = w
			continue
		}
		search = append(search, w)
	}
	if len(search) > 0 {
		opts["search"] = strings.Join(search, " ")
	}
	return opts
}

func rows(docs []Doc, id func(Doc) string, cells func(Doc) []string) []Row {
	ans := make([]Row, 0, len(docs))
	for _, d := range docs {
		ans = append(ans, Row{ID: id(d), Cells: cells(d), Raw: d})
	}
	return ans
}

func byID(key string) func(Doc) string { return func(d Doc) string { return str(d, key) } }

// orgID returns the id of the organization of the scope.
func orgID(e *Env) (string, error) {
	var o Doc
	if err := e.Call(orgRoute("show"), map[string]interface{}{":org": e.Org}, &o); err != nil {
		return "", err
	}
	return str(o, "id"), nil
}

// projectsOf returns the projects (id -> name) of an organization.
func projectsOf(e *Env, org string) (map[string]string, error) {
	docs, err := list(e, orgRoute("project_show_all"), map[string]interface{}{":org": org})
	if err != nil {
		return nil, err
	}
	ans := map[string]string{}
	for _, d := range docs {
		ans[str(d, "id")] = str(d, "name")
	}
	return ans, nil
}

func callAction(route func(*Env, Row) (schema.Route, map[string]interface{}), done string) func(*Env, Row) (string, error) {
	return func(e *Env, r Row) (string, error) {
		rt, opts := route(e, r)
		var res json.RawMessage
		if err := e.Call(rt, opts, &res); err != nil {
			return "", err
		}
		return fmt.Sprintf(done, r.ID), nil
	}
}

func deleteAction(route func(*Env, Row) (schema.Route, map[string]interface{})) Action {
	return Action{Key: "ctrl+d", Name: "delete", Mutating: true, Confirm: true,
		Run: callAction(route, "%s deleted")}
}

// --- resources ---

const taskPageSize = 300

func init() {
	tasks := &Resource{
		Name: "tasks", Aliases: []string{"task", "t", "tk"}, Short: "Tasks (:tasks [status])", Scoped: true,
		Columns: []string{"ID", "NAME", "STATUS", "RESULT", "QUEUE", "NODE", "IMAGE", "AGE", "DURATION"},
		Logs:    true,
		List: func(e *Env, arg string) ([]Row, error) {
			opts := map[string]interface{}{"pageSize": strconv.Itoa(taskPageSize),
				"sort": "created_time", "sortOrder": "DESC"}
			switch arg {
			case "":
			case "success", "failed", "error":
				opts["result"] = arg
			default:
				opts["status"] = arg
			}
			var res struct {
				Tasks []Doc `json:"tasks"`
			}
			if err := e.Call(taskRoute("show_all_filtered"), opts, &res); err != nil {
				return nil, err
			}
			docs := res.Tasks
			if e.Org != "" {
				prj, err := projectsOf(e, e.Org)
				if err != nil {
					return nil, err
				}
				var f []Doc
				for _, d := range docs {
					if _, ok := prj[str(d, "project_id")]; ok {
						f = append(f, d)
					}
				}
				docs = f
			}
			return rows(docs, byID("ID"), func(d Doc) []string {
				return []string{str(d, "ID"), str(d, "name"), str(d, "status"), str(d, "result"),
					str(d, "queue"), str(d, "node_id"), str(d, "image"), ui.Age(str(d, "created_time")),
					duration(str(d, "start_time"), str(d, "end_time"))}
			}), nil
		},
		Describe: func(e *Env, r Row) (interface{}, error) {
			d := Doc{}
			for k, v := range r.Raw {
				if k != "output" {
					d[k] = v
				}
			}
			return d, nil
		},
		Actions: []Action{
			{Key: "s", Name: "stop", Mutating: true, Confirm: true,
				Run: callAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
					return taskRoute("stop"), map[string]interface{}{":id": r.ID}
				}, "stop of %s requested")},
			{Key: "r", Name: "start", Mutating: true, Confirm: true,
				Run: callAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
					return taskRoute("start"), map[string]interface{}{":id": r.ID}
				}, "%s started")},
			{Key: "c", Name: "clone", Mutating: true, Confirm: true,
				Run: callAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
					return taskRoute("clone"), map[string]interface{}{":id": r.ID}
				}, "%s cloned")},
			deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
				return taskRoute("delete"), map[string]interface{}{":id": r.ID}
			}),
		},
	}

	pipelines := &Resource{
		Name: "pipelines", Aliases: []string{"pipeline", "pl", "pp"}, Short: "Pipelines", Scoped: true,
		Columns: []string{"ID", "NAME", "QUEUE", "TASKS", "CONCURRENCY", "AGE"},
		List: func(e *Env, arg string) ([]Row, error) {
			docs, err := list(e, taskRoute("pipeline_list"), nil)
			if err != nil {
				return nil, err
			}
			if e.Org != "" {
				prj, err := projectsOf(e, e.Org)
				if err != nil {
					return nil, err
				}
				var f []Doc
				for _, d := range docs {
					if _, ok := prj[str(d, "project_id")]; ok {
						f = append(f, d)
					}
				}
				docs = f
			}
			sort.Slice(docs, func(i, j int) bool { return str(docs[i], "created_time") > str(docs[j], "created_time") })
			return rows(docs, byID("ID"), func(d Doc) []string {
				return []string{str(d, "ID"), str(d, "pipeline_name"), str(d, "queue"), itoa(count(d, "tasks")),
					str(d, "concurrency"), ui.Age(str(d, "created_time"))}
			}), nil
		},
		Actions: []Action{deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
			return taskRoute("pipeline_delete"), map[string]interface{}{":id": r.ID}
		})},
	}

	nodes := &Resource{
		Name: "nodes", Aliases: []string{"node", "no", "agents", "agent"}, Short: "Agents (nodes)", Scoped: true,
		Columns: []string{"ID", "HOSTNAME", "STATUS", "NODE ID", "QUEUES", "CONCURRENCY", "LAST REPORT"},
		List: func(e *Env, arg string) ([]Row, error) {
			var docs []Doc
			var err error
			if e.Org != "" {
				docs, err = list(e, orgRoute("node_show_all"), map[string]interface{}{":org": e.Org})
			} else {
				docs, err = list(e, nodeRoute("show_all"), nil)
			}
			if err != nil {
				if e.Org == "" {
					err = fmt.Errorf("%w (select an organization with :org <name>)", err)
				}
				return nil, err
			}
			return rows(docs, byID("ID"), func(d Doc) []string {
				return []string{str(d, "ID"), str(d, "hostname"), nodeStatus(d), str(d, "nodeid"),
					joinKeys(d, "queues"), str(d, "concurrency"), ui.Age(str(d, "last_report"))}
			}), nil
		},
		Actions: []Action{deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
			if e.Org != "" {
				return orgRoute("node_delete"), map[string]interface{}{":org": e.Org, ":id": r.ID}
			}
			return nodeRoute("delete"), map[string]interface{}{":id": r.ID}
		})},
	}

	queues := &Resource{
		Name: "queues", Aliases: []string{"queue", "q"}, Short: "Queues", Scoped: true,
		Columns: []string{"QID", "NAME", "WAITING", "RUNNING", "PIPELINES WAITING", "PIPELINES RUNNING", "UPDATED"},
		List: func(e *Env, arg string) ([]Row, error) {
			docs, err := list(e, queueRoute("show_all"), nil)
			if err != nil {
				return nil, err
			}
			if e.Org != "" {
				id, err := orgID(e)
				if err != nil {
					return nil, err
				}
				var f []Doc
				for _, d := range docs {
					if str(d, "organization_id") == id {
						f = append(f, d)
					}
				}
				docs = f
			}
			sort.Slice(docs, func(i, j int) bool { return str(docs[i], "name") < str(docs[j], "name") })
			return rows(docs, byID("qid"), func(d Doc) []string {
				return []string{str(d, "qid"), str(d, "name"), itoa(count(d, "tasks_waiting")),
					itoa(count(d, "tasks_inprogress")), itoa(count(d, "pipelines_waiting")),
					itoa(count(d, "pipelines_inprogress")), ui.Age(str(d, "update_date"))}
			}), nil
		},
		Actions: []Action{
			{Key: "x", Name: "reset", Mutating: true, Confirm: true,
				Run: callAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
					return queueRoute("reset"), map[string]interface{}{":qid": r.ID}
				}, "queue %s reset")},
			deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
				return queueRoute("delete"), map[string]interface{}{":qid": r.ID}
			}),
		},
	}

	orgs := &Resource{
		Name: "orgs", Aliases: []string{"org", "o", "organizations", "organization"}, Short: "Organizations (enter: scope; :orgs [search] [page])",
		Columns: []string{"ID", "NAME", "DESCRIPTION", "PROJECTS", "MEMBERS", "MANAGERS"},
		List: func(e *Env, arg string) ([]Row, error) {
			// Paginated: ":orgs [search] [page]".
			docs, _, err := listPage(e, orgRoute("show_all"), pageArgs(arg))
			if err != nil {
				return nil, err
			}
			sort.Slice(docs, func(i, j int) bool { return str(docs[i], "name") < str(docs[j], "name") })
			return rows(docs, byID("name"), func(d Doc) []string {
				return []string{str(d, "id"), str(d, "name"), str(d, "description"), itoa(count(d, "projects")),
					itoa(count(d, "members")), itoa(count(d, "managers"))}
			}), nil
		},
		Enter: func(e *Env, r Row) string { return "scope " + r.ID },
		Actions: []Action{
			deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
				return orgRoute("delete"), map[string]interface{}{":org": r.ID}
			}),
		},
	}

	projects := &Resource{
		Name: "projects", Aliases: []string{"project", "prj", "p"}, Short: "Projects", Scoped: true,
		Columns: []string{"ORG", "NAME", "VISIBILITY", "NAMESPACES", "STORAGES", "SECRETS", "WEBHOOKS", "AGE"},
		List: func(e *Env, arg string) ([]Row, error) {
			orgNames := []string{e.Org}
			if e.Org == "" {
				docs, err := listAll(e, orgRoute("show_all"), nil)
				if err != nil {
					return nil, err
				}
				orgNames = nil
				for _, d := range docs {
					orgNames = append(orgNames, str(d, "name"))
				}
			}
			var ans []Row
			for _, o := range orgNames {
				docs, err := list(e, orgRoute("project_show_all"), map[string]interface{}{":org": o})
				if err != nil {
					return nil, err
				}
				for _, d := range docs {
					d["organization"] = o
				}
				ans = append(ans, rows(docs, func(d Doc) string { return o + "/" + str(d, "name") }, func(d Doc) []string {
					return []string{o, str(d, "name"), str(d, "visibility"), itoa(count(d, "namespaces")),
						itoa(count(d, "storages")), itoa(count(d, "secrets")), itoa(count(d, "webhooks")),
						ui.Age(str(d, "created_time"))}
				})...)
			}
			return ans, nil
		},
		Actions: []Action{deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
			return orgRoute("project_delete"), map[string]interface{}{":org": str(r.Raw, "organization"), ":project": str(r.Raw, "name")}
		})},
	}

	namespaces := &Resource{
		Name: "namespaces", Aliases: []string{"namespace", "ns"}, Short: "Namespaces", Scoped: true,
		Columns: []string{"PATH", "ORG", "PROJECT", "SCOPE", "VISIBILITY", "PERMISSION", "ALIASES"},
		List: func(e *Env, arg string) ([]Row, error) {
			opts := map[string]interface{}{}
			if e.Org != "" {
				opts["org"] = e.Org
			}
			docs, err := list(e, nsRoute("show_all"), opts)
			if err != nil {
				return nil, err
			}
			sort.Slice(docs, func(i, j int) bool { return str(docs[i], "path") < str(docs[j], "path") })
			return rows(docs, byID("id"), func(d Doc) []string {
				return []string{str(d, "path", "ref", "name"), str(d, "organization"), str(d, "project"), str(d, "scope"),
					str(d, "visibility"), str(d, "permission"), joinList(d, "aliases")}
			}), nil
		},
		Actions: []Action{deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
			return nsRoute("delete"), map[string]interface{}{":id": r.ID}
		})},
	}

	storages := &Resource{
		Name: "storages", Aliases: []string{"storage", "st"}, Short: "Storages", Scoped: true,
		Columns: []string{"PATH", "ORG", "PROJECT", "SCOPE", "OWNER", "PERMISSION"},
		List: func(e *Env, arg string) ([]Row, error) {
			opts := map[string]interface{}{}
			if e.Org != "" {
				opts["org"] = e.Org
			}
			docs, err := list(e, storageRoute("show_all"), opts)
			if err != nil {
				return nil, err
			}
			sort.Slice(docs, func(i, j int) bool { return str(docs[i], "path") < str(docs[j], "path") })
			return rows(docs, byID("id"), func(d Doc) []string {
				return []string{str(d, "path", "name"), str(d, "organization"), str(d, "project"), str(d, "scope"),
					str(d, "owner"), str(d, "permission")}
			}), nil
		},
		Actions: []Action{deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
			return storageRoute("delete"), map[string]interface{}{":id": r.ID}
		})},
	}

	schedulers := &Resource{
		Name: "schedulers", Aliases: []string{"scheduler", "sch"}, Short: "Schedulers", Scoped: true,
		Columns: []string{"ID", "HOSTNAME", "ORG", "ALIVE", "AGENTS", "MONITORED", "LAST SEEN"},
		List: func(e *Env, arg string) ([]Row, error) {
			var docs []Doc
			var err error
			if e.Org != "" {
				docs, err = list(e, orgRoute("scheduler_show_all"), map[string]interface{}{":org": e.Org})
			} else {
				docs, err = list(e, schedRoute("show_all"), nil)
			}
			if err != nil {
				return nil, err
			}
			return rows(docs, byID("id"), func(d Doc) []string {
				return []string{str(d, "id"), str(d, "hostname"), str(d, "organization"), str(d, "alive"),
					str(d, "agents"), joinList(d, "monitored_queues"), ui.Age(str(d, "last_seen"))}
			}), nil
		},
		Actions: []Action{deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
			return orgRoute("scheduler_delete"), map[string]interface{}{":org": str(r.Raw, "organization"), ":id": r.ID}
		})},
	}

	instances := &Resource{
		Name: "instances", Aliases: []string{"instance", "inst", "servers", "srv"}, Short: "Server instances (superadmin)",
		Columns: []string{"ID", "HOSTNAME", "SERVICES", "STATUS", "VERSION", "PID", "RESTARTS", "STARTED", "LAST SEEN"},
		List: func(e *Env, arg string) ([]Row, error) {
			opts := map[string]interface{}{}
			if arg != "" {
				opts["status"] = arg
			}
			docs, err := list(e, instanceRoute("show_all"), opts)
			if err != nil {
				return nil, err
			}
			return rows(docs, byID("id"), func(d Doc) []string {
				return []string{str(d, "id"), str(d, "hostname"), joinList(d, "services"), str(d, "status"),
					str(d, "version"), str(d, "pid"), str(d, "restarts"), ui.Age(str(d, "started_time")), ui.Age(str(d, "last_seen"))}
			}), nil
		},
		Describe: func(e *Env, r Row) (interface{}, error) {
			var d Doc
			err := e.Call(instanceRoute("show"), map[string]interface{}{":id": r.ID}, &d)
			return d, err
		},
		Actions: []Action{deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
			return instanceRoute("delete"), map[string]interface{}{":id": r.ID}
		})},
	}

	users := &Resource{
		Name: "users", Aliases: []string{"user", "u"}, Short: "Users (superadmin: all, managers: their organizations; :users [search] [page])",
		Columns: []string{"ID", "NAME", "EMAIL", "ADMIN", "MANAGER"},
		List: func(e *Env, arg string) ([]Row, error) {
			// Paginated: ":users [search] [page]".
			docs, _, err := listPage(e, userRoute("show_all"), pageArgs(arg))
			if err != nil {
				return nil, err
			}
			sort.Slice(docs, func(i, j int) bool { return str(docs[i], "name") < str(docs[j], "name") })
			return rows(docs, byID("id"), func(d Doc) []string {
				return []string{str(d, "id"), str(d, "name"), str(d, "email"), str(d, "is_admin"), str(d, "is_manager")}
			}), nil
		},
		Describe: func(e *Env, r Row) (interface{}, error) {
			d := Doc{}
			for k, v := range r.Raw {
				if k != "password" {
					d[k] = v
				}
			}
			return d, nil
		},
	}

	contexts := &Resource{
		Name: "contexts", Aliases: []string{"context", "ctx", "profiles", "profile"}, Short: "Contexts (profiles, enter: use)",
		Columns: []string{"CURRENT", "NAME", "SERVER"},
		List: func(e *Env, arg string) ([]Row, error) {
			var ans []Row
			for _, n := range e.ContextNames() {
				p := e.Profiles[n]
				cur := ""
				if n == e.Context {
					cur = "*"
				}
				ans = append(ans, Row{ID: n, Cells: []string{cur, n, p.GetMaster()},
					Raw: Doc{"name": n, "master": p.GetMaster()}})
			}
			if len(ans) == 0 {
				return nil, errors.New("no profiles: create them with mottainai-cli profile create")
			}
			return ans, nil
		},
		Enter: func(e *Env, r Row) string { return "ctx " + r.ID },
	}

	launchers := &Resource{
		Name: "launchers", Aliases: []string{"launcher", "ln"}, Short: "Launchers (r: run)", Scoped: true,
		Columns: []string{"NAME", "ORG", "TYPE", "PROJECT", "OWNER", "PERMISSION", "LAST RUN", "STATUS"},
		List: func(e *Env, arg string) ([]Row, error) {
			orgNames := []string{e.Org}
			if e.Org == "" {
				docs, err := listAll(e, orgRoute("show_all"), nil)
				if err != nil {
					return nil, err
				}
				orgNames = nil
				for _, d := range docs {
					orgNames = append(orgNames, str(d, "name"))
				}
			}
			var ans []Row
			for _, o := range orgNames {
				docs, err := list(e, orgRoute("launcher_show_all"), map[string]interface{}{":org": o})
				if err != nil {
					return nil, err
				}
				ans = append(ans, rows(docs, func(d Doc) string { return str(d, "name") }, func(d Doc) []string {
					last := ""
					if lr, ok := d["last_run"].(map[string]interface{}); ok {
						last = ui.Age(str(lr, "time")) + " by " + str(lr, "by_name")
					}
					status := "enabled"
					if d["disabled"] == true {
						status = "disabled"
					}
					return []string{str(d, "name"), str(d, "organization"), str(d, "type"),
						str(d, "project"), str(d, "owner"), str(d, "permission"), last, status}
				})...)
			}
			return ans, nil
		},
		Actions: []Action{
			{Key: "r", Name: "run", Mutating: true, Confirm: true, Run: func(e *Env, r Row) (string, error) {
				var run Doc
				if err := e.Call(orgRoute("launcher_run"), launcherOpts(r), &run); err != nil {
					return "", err
				}
				if id := str(run, "task_id"); id != "" {
					return fmt.Sprintf("%s: task %s started", r.ID, id), nil
				}
				return fmt.Sprintf("%s: pipeline %s started", r.ID, str(run, "pipeline_id")), nil
			}},
			deleteAction(func(e *Env, r Row) (schema.Route, map[string]interface{}) {
				return orgRoute("launcher_delete"), launcherOpts(r)
			}),
		},
	}

	Resources = []*Resource{tasks, pipelines, launchers, nodes, queues, orgs, projects, namespaces,
		storages, schedulers, instances, users, contexts}
}

// nodeStatus returns online if the node reported in the last 5 minutes.
func nodeStatus(d Doc) string {
	t, ok := parseTime(str(d, "last_report"))
	if !ok {
		return "unknown"
	}
	if time.Since(t) <= 5*time.Minute {
		return "online"
	}
	return "offline"
}

// launcherOpts returns the path options of a launcher (the name is any
// string: escaped).
func launcherOpts(r Row) map[string]interface{} {
	return map[string]interface{}{":org": str(r.Raw, "organization"), ":name": url.PathEscape(str(r.Raw, "name"))}
}
