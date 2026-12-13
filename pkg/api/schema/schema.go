/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package schema

import (
	"io"
	"net/http"
	"strings"

	echo "github.com/labstack/echo/v5"
)

const (
	ContentTypeFormUrlEncoded = "application/x-www-form-urlencoded"
	ContentTypeJson           = "application/json"
)

type RouteGenerator interface {
	GetTaskRoute(s string) Route
	GetNodeRoute(s string) Route
	GetQueueRoute(s string) Route
	GetNodeQueueRoute(s string) Route
	GetWebHookRoute(s string) Route
	GetSecretRoute(s string) Route
	GetNamespaceRoute(s string) Route
	GetUserRoute(s string) Route
	GetTokenRoute(s string) Route
	GetStorageRoute(s string) Route
	GetStatsRoute(s string) Route
	GetSettingRoute(s string) Route
	GetAuthRoute(s string) Route
	GetOrganizationRoute(s string) Route
	GetSchedulerRoute(s string) Route
	GetAliasRoute(s string) Route
	GetInstanceRoute(s string) Route
	GetIntegrationRoute(s string) Route
	GetAuditRoute(s string) Route
	GetRepositoryRoute(s string) Route

	Groups() map[string]map[string]Route
}

type APIRouteGenerator struct {
	Task      map[string]Route
	Node      map[string]Route
	Queue     map[string]Route
	NodeQueue map[string]Route
	WebHook   map[string]Route
	Secret    map[string]Route
	Namespace map[string]Route
	User      map[string]Route
	Token     map[string]Route
	Storage   map[string]Route
	Stats     map[string]Route
	Setting   map[string]Route
	// Authentication: login with the providers, sessions, captcha.
	Auth map[string]Route
	// Organizations, projects, ACL, agents and schedulers of the
	// organizations.
	Organization map[string]Route
	// API used by the schedulers (registration and runtime config).
	Scheduler map[string]Route
	// Global aliases of the namespaces.
	Alias map[string]Route
	// History of the server instances (superadmin).
	Instance map[string]Route
	// Providers, browser callbacks and events of the integrations (SCM
	// providers) of the organizations.
	Integration map[string]Route
	// Audit trail of the operations.
	Audit map[string]Route
	// Repositories of the projects (git repository and branch with the
	// workflows and the IaC of the project): API of the agents.
	Repository map[string]Route
}

// Groups returns the routes grouped by API area. The group names are
// used by the OpenAPI spec as tags and by the swagger configuration.
func (g *APIRouteGenerator) Groups() map[string]map[string]Route {
	return map[string]map[string]Route{
		"tasks":        g.Task,
		"nodes":        g.Node,
		"queues":       g.Queue,
		"nodequeues":   g.NodeQueue,
		"webhooks":     g.WebHook,
		"secrets":      g.Secret,
		"namespaces":   g.Namespace,
		"users":        g.User,
		"tokens":       g.Token,
		"storages":     g.Storage,
		"stats":        g.Stats,
		"settings":     g.Setting,
		"auth":         g.Auth,
		"orgs":         g.Organization,
		"schedulers":   g.Scheduler,
		"aliases":      g.Alias,
		"instances":    g.Instance,
		"integrations": g.Integration,
		"audit":        g.Audit,
		"repositories": g.Repository,
	}
}

// InternalGroups are the API groups used only by agents, scheduler and
// web UI.
var InternalGroups = []string{"queues", "nodequeues", "schedulers"}

func (g *APIRouteGenerator) GetOrganizationRoute(s string) Route {
	r, ok := g.Organization[s]
	if ok {
		return r
	}

	return nil
}

func (g *APIRouteGenerator) GetSecretRoute(s string) Route {
	r, ok := g.Secret[s]
	if ok {
		return r
	}

	return nil
}

func (g *APIRouteGenerator) GetTaskRoute(s string) Route {
	r, ok := g.Task[s]
	if ok {
		return r
	}

	return nil
}

func (g *APIRouteGenerator) GetNodeRoute(s string) Route {
	r, ok := g.Node[s]
	if ok {
		return r
	}

	return nil
}

func (g APIRouteGenerator) GetWebHookRoute(s string) Route {
	r, ok := g.WebHook[s]
	if ok {
		return r
	}

	return nil
}
func (g *APIRouteGenerator) GetNamespaceRoute(s string) Route {
	r, ok := g.Namespace[s]
	if ok {
		return r
	}

	return nil
}
func (g *APIRouteGenerator) GetUserRoute(s string) Route {
	r, ok := g.User[s]
	if ok {
		return r
	}

	return nil
}
func (g *APIRouteGenerator) GetTokenRoute(s string) Route {
	r, ok := g.Token[s]
	if ok {
		return r
	}

	return nil
}
func (g *APIRouteGenerator) GetStorageRoute(s string) Route {
	r, ok := g.Storage[s]
	if ok {
		return r
	}

	return nil
}
func (g *APIRouteGenerator) GetStatsRoute(s string) Route {
	r, ok := g.Stats[s]
	if ok {
		return r
	}

	return nil
}
func (g *APIRouteGenerator) GetSettingRoute(s string) Route {
	r, ok := g.Setting[s]
	if ok {
		return r
	}

	return nil
}

func (g *APIRouteGenerator) GetQueueRoute(s string) Route {
	r, ok := g.Queue[s]
	if ok {
		return r
	}
	return nil
}

func (g *APIRouteGenerator) GetNodeQueueRoute(s string) Route {
	r, ok := g.NodeQueue[s]
	if ok {
		return r
	}
	return nil
}

type Route interface {
	InterpolatePath(map[string]interface{}) string
	NewRequest(string, map[string]string, string, io.Reader) (*http.Request, error)
	NewAPIRequest(string, map[string]interface{}, string, io.Reader) (*http.Request, error)

	ToEcho(Router, echo.HandlerFunc, ...echo.MiddlewareFunc)
	GetPath() string
	GetType() string
	GetContentType() string
	RemoveInterpolations(map[string]interface{}) map[string]interface{}
}
type APIRoute struct {
	Path        string
	Type        string
	ContentType string
}

func (r *APIRoute) GetPath() string {
	return r.Path
}

func (r *APIRoute) GetType() string {
	return r.Type
}

func (r *APIRoute) GetContentType() string {
	return r.ContentType
}

func (r *APIRoute) InterpolatePath(opts map[string]interface{}) string {
	res := r.Path
	for k, v := range opts {
		rv, ok := v.(string)
		if !ok {
			continue
		}
		relaxedK := strings.TrimPrefix(k, ":")
		res = strings.Replace(res, ":"+relaxedK, rv, -1)
	}
	return res
}

func (r *APIRoute) RemoveInterpolations(opts map[string]interface{}) map[string]interface{} {

	res := make(map[string]interface{})
	for k, v := range opts {
		relaxedK := strings.TrimPrefix(k, ":")

		if !strings.Contains(r.Path, ":"+relaxedK) {
			res[k] = v
		}

	}
	return res
}

func (r *APIRoute) NewAPIRequest(
	baseURL string,
	interpolate map[string]interface{},
	contentType string,
	body io.Reader) (*http.Request, error) {

	req, err := http.NewRequest(
		strings.ToUpper(r.GetType()),
		baseURL+r.InterpolatePath(interpolate), body,
	)

	if err != nil {
		return req, err
	}

	if contentType != "" {
		req.Header.Add("Content-Type", contentType)
	}

	return req, nil
}

// DUP for now, it will be removed once we remove all the calls with Interpolations
func (r *APIRoute) NewRequest(
	baseURL string,
	interpolate map[string]string,
	contentType string,
	body io.Reader) (*http.Request, error) {

	m := make(map[string]interface{})
	for k, v := range interpolate {
		m[k] = interface{}(v)
	}
	return r.NewAPIRequest(baseURL, m, contentType, body)
}

// Router is the subset of *echo.Echo and *echo.Group used to register
// the routes.
type Router interface {
	Add(method, path string, handler echo.HandlerFunc, middleware ...echo.MiddlewareFunc) echo.RouteInfo
}

// ToEcho registers the route with the middlewares (executed in order
// before the handler). The ANY type registers every method. The paths
// with a suffix after a parameter (e.g. /:id.yaml) aren't supported by
// the echo router: they must be dispatched by the handler of the
// parameter.
func (r *APIRoute) ToEcho(g Router, h echo.HandlerFunc, mw ...echo.MiddlewareFunc) {
	t := strings.ToUpper(r.GetType())
	p := r.GetPath()
	if t == "ANY" {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut,
			http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodHead} {
			g.Add(method, p, h, mw...)
		}
		return
	}
	g.Add(t, p, h, mw...)
}

func (g *APIRouteGenerator) GetAuthRoute(s string) Route        { return g.Auth[s] }
func (g *APIRouteGenerator) GetSchedulerRoute(s string) Route   { return g.Scheduler[s] }
func (g *APIRouteGenerator) GetAliasRoute(s string) Route       { return g.Alias[s] }
func (g *APIRouteGenerator) GetInstanceRoute(s string) Route    { return g.Instance[s] }
func (g *APIRouteGenerator) GetIntegrationRoute(s string) Route { return g.Integration[s] }
func (g *APIRouteGenerator) GetAuditRoute(s string) Route       { return g.Audit[s] }
func (g *APIRouteGenerator) GetRepositoryRoute(s string) Route  { return g.Repository[s] }
