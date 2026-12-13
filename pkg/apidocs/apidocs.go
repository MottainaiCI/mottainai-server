/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package apidocs generates the OpenAPI (swagger 2.0) spec of the REST
// API from the routes schema, filtered by the swagger configuration.
package apidocs

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/go-openapi/spec"
)

// RouteDoc contains the optional documentation of a route.
type RouteDoc struct {
	Summary     string
	Description string
	// Query parameters
	Query []string
	// JSON body example (for POST/PUT/PATCH with JSON content type).
	Body interface{}
}

// Docs contains the documentation of the routes, by group and name.
var Docs = map[string]map[string]RouteDoc{
	"stats": {
		"info": {Summary: "Current tasks counters"},
		"daily": {
			Summary:     "Daily task statistics",
			Description: "Statistics calculated periodically by the stats job. Dates in format YYYY-MM-DD, default last 30 days.",
			Query:       []string{"from", "to"},
		},
		"daily_refresh": {Summary: "Force the update of the daily task statistics (admin)"},
	},
	"namespaces": {
		"sync": {
			Summary:     "Synchronize the namespace with another namespace",
			Description: "Copies new/modified files from the source namespace. With delete the extra files are removed.",
			Body: map[string]interface{}{
				"from": "source-namespace", "delete": false, "dry_run": true,
				"filters": []string{`\.tar\.gz$`},
			},
		},
	},
	"orgs": {
		"create": {
			Summary:     "Create an organization",
			Description: "The user becomes manager of the organization (manager profile) and the project default is created.",
			Body:        map[string]interface{}{"name": "acme", "description": "ACME"},
		},
		"set_member": {
			Summary:     "Set the role of an organization member",
			Description: "Roles: manager, member (empty or none removes the user). Only the managers of the organization can set the roles.",
			Body:        map[string]interface{}{"user_id": "", "role": "member"},
		},
		"project_create": {Summary: "Create a project", Body: map[string]interface{}{"name": "ci", "description": "", "visibility": "private"}},
		"project_update": {Summary: "Update a project", Body: map[string]interface{}{"description": "", "visibility": "public"}},
		"project_set_member": {
			Summary: "Set the role of a project member",
			Body:    map[string]interface{}{"user_id": "", "role": "admin"},
		},
		"project_resource": {
			Summary: "Link/unlink a resource to the project",
			Body:    map[string]interface{}{"kind": "namespace", "id": "", "action": "link"},
		},
		"project_tasks":     {Summary: "Tasks of the project (newest first)"},
		"project_pipelines": {Summary: "Pipelines of the project (newest first)"},
		"acl_show_all":      {Summary: "ACLs of the resources administered by the organization (org admins)"},
		"acl_show":          {Summary: "Show the ACL of a namespace, storage or secret (kind: namespace|storage|secret)"},
		"acl_set": {
			Summary:     "Configure the ACL of a namespace, storage or secret",
			Description: "Allowed to the resource owner, system admins and admins of the organization that administers the resource. Visibility: private, internal, public. Subjects: user, org, project.",
			Body: map[string]interface{}{
				"org": "acme", "visibility": "private",
				"entries": []map[string]string{{"subject": "project", "id": "<project id>", "perm": "read"}},
			},
		},
		"acl_delete": {Summary: "Remove the ACL restoring the default access rules"},
	},
}

var pathParam = regexp.MustCompile(`:([A-Za-z0-9_]+)|\*`)

// convertPath converts a macaron path in an OpenAPI path and returns the
// path parameters.
func convertPath(p string) (string, []string) {
	params := []string{}
	n := 0
	out := pathParam.ReplaceAllStringFunc(p, func(m string) string {
		if m == "*" {
			n++
			name := "path"
			if n > 1 {
				name = "path" + string(rune('0'+n))
			}
			params = append(params, name)
			return "{" + name + "}"
		}
		params = append(params, m[1:])
		return "{" + m[1:] + "}"
	})
	return out, params
}

func humanize(name string) string {
	s := strings.ReplaceAll(name, "_", " ")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// IsGroupVisible applies the include/exclude/hide_internal options.
func IsGroupVisible(cfg *setting.SwaggerConfig, group string) bool {
	if cfg.HideInternal {
		for _, g := range schema.InternalGroups {
			if g == group {
				// An explicit include wins.
				found := false
				for _, i := range cfg.Include {
					if strings.EqualFold(i, group) {
						found = true
					}
				}
				if !found {
					return false
				}
			}
		}
	}
	return cfg.IsGroupVisible(group)
}

// Build returns the spec of the visible routes.
func Build(config *setting.Config, groups map[string]map[string]schema.Route) *spec.Swagger {
	cfg := config.GetSwagger()
	web := config.GetWeb()

	sw := &spec.Swagger{}
	sw.Swagger = "2.0"
	sw.Info = &spec.Info{InfoProps: spec.InfoProps{
		Title:       web.AppName + " API",
		Description: "REST API of the Mottainai server. Authentication with header `Authorization: token <api-key>`.",
		Version:     setting.MOTTAINAI_VERSION,
	}}
	sw.Produces = []string{"application/json"}

	if u, err := url.Parse(web.AppURL); err == nil && u.Host != "" {
		sw.Host = u.Host
		if u.Scheme != "" {
			sw.Schemes = []string{u.Scheme}
		}
	}
	sw.BasePath = web.GroupAppPath()
	if sw.BasePath == "" {
		sw.BasePath = "/"
	}

	sw.SecurityDefinitions = spec.SecurityDefinitions{
		"token": spec.APIKeyAuth("Authorization", "header"),
	}
	sw.Security = []map[string][]string{{"token": {}}}
	sw.Paths = &spec.Paths{Paths: map[string]spec.PathItem{}}

	groupNames := make([]string, 0, len(groups))
	for g := range groups {
		groupNames = append(groupNames, g)
	}
	sort.Strings(groupNames)

	for _, group := range groupNames {
		if !IsGroupVisible(cfg, group) {
			continue
		}
		sw.Tags = append(sw.Tags, spec.NewTag(group, "", nil))

		names := make([]string, 0, len(groups[group]))
		for n := range groups[group] {
			names = append(names, n)
		}
		sort.Strings(names)

		for _, name := range names {
			route := groups[group][name]
			if route == nil {
				continue
			}
			addRoute(sw, group, name, route)
		}
	}

	return sw
}

func addRoute(sw *spec.Swagger, group, name string, route schema.Route) {
	p, params := convertPath(route.GetPath())
	doc := Docs[group][name]

	op := spec.NewOperation(group + "_" + name).WithTags(group)
	if doc.Summary != "" {
		op.WithSummary(doc.Summary)
	} else {
		op.WithSummary(humanize(name))
	}
	if doc.Description != "" {
		op.WithDescription(doc.Description)
	}
	for _, pp := range params {
		op.AddParam(spec.PathParam(pp).Typed("string", ""))
	}
	for _, q := range doc.Query {
		op.AddParam(spec.QueryParam(q).Typed("string", "").AsOptional())
	}

	method := strings.ToUpper(route.GetType())
	ct := route.GetContentType()
	if method == "POST" || method == "PUT" || method == "PATCH" {
		switch {
		case ct == schema.ContentTypeJson || doc.Body != nil:
			body := &spec.Schema{}
			body.Typed("object", "")
			if doc.Body != nil {
				body.WithExample(doc.Body)
			}
			op.WithConsumes(schema.ContentTypeJson)
			op.AddParam(spec.BodyParam("body", body))
		case ct != "":
			op.WithConsumes(ct)
		}
	}
	op.RespondsWith(200, spec.NewResponse().WithDescription("Success"))
	op.WithDefaultResponse(spec.NewResponse().WithDescription("Error"))

	item := sw.Paths.Paths[p]
	switch method {
	case "GET":
		item.Get = op
	case "POST":
		item.Post = op
	case "PUT":
		item.Put = op
	case "PATCH":
		item.Patch = op
	case "DELETE":
		item.Delete = op
	default:
		return
	}
	sw.Paths.Paths[p] = item
}

// Doc implements swag.Swagger returning the JSON spec.
type Doc struct {
	Config *setting.Config
	Groups map[string]map[string]schema.Route

	once sync.Once
	json string
}

func NewDoc(config *setting.Config, groups map[string]map[string]schema.Route) *Doc {
	return &Doc{Config: config, Groups: groups}
}

// ReadDoc returns the spec. It's generated only the first time because
// the routes and the configuration don't change at runtime.
func (d *Doc) ReadDoc() string {
	d.once.Do(func() {
		data, err := json.Marshal(Build(d.Config, d.Groups))
		if err != nil {
			d.json = "{}"
			return
		}
		d.json = string(data)
	})
	return d.json
}
