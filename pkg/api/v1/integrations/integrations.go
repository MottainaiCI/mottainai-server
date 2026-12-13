/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package integrations is the API of the integrations (SCM providers)
// of the organizations (see pkg/integration). The routes are the same
// for every provider: the provider is a parameter of the path.
package integrations

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	echo "github.com/labstack/echo/v5"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	providers "github.com/MottainaiCI/mottainai-server/pkg/integration/providers"
)

// Register registers the routes of the module.
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetOrganizationRoute
	r("integration_show_all").ToEcho(g, List(h), common.SignIn)
	r("integration_create").ToEcho(g, Create(h), common.SignIn)
	r("integration_show").ToEcho(g, Show(h), common.SignIn)
	r("integration_update").ToEcho(g, Update(h), common.SignIn)
	r("integration_delete").ToEcho(g, Delete(h), common.SignIn)
	r("integration_connect").ToEcho(g, Connect(h), common.SignIn)
	r("integration_connections").ToEcho(g, Connections(h), common.SignIn)
	r("integration_repos").ToEcho(g, Repositories(h), common.SignIn)
	r("integration_repos_set").ToEcho(g, SetRepositories(h), common.SignIn)
	r("integration_disconnect").ToEcho(g, Disconnect(h), common.SignIn)

	i := v1.Schema.GetIntegrationRoute
	i("providers").ToEcho(g, Providers(h), common.SignIn)
	// Browser callbacks: the user is identified by the signed state.
	i("callback").ToEcho(g, Callback(h))
}

// Registry returns the registry of the providers of the request.
func Registry(h *api.Handler) *integration.Registry {
	return providers.NewRegistry(h.DB().Driver, h.Config())
}

func provider(h *api.Handler, c *echo.Context) (integration.SCMProvider, error) {
	return Registry(h).Get(c.Param("provider"))
}

// Providers returns the SCM providers.
//
// GET /api/v1/integrations/providers
func Providers(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return common.Reply(c, Registry(h).Providers(), nil)
	}
}

// List returns the integrations of all the providers.
//
// GET /api/v1/orgs/:org/integrations
func List(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := Registry(h).List(common.Actor(c), c.Param("org"))
		return common.Reply(c, l, err)
	}
}

func rawBody(c *echo.Context) (json.RawMessage, error) {
	data, err := io.ReadAll(io.LimitReader(c.Request().Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if len(data) > 0 && !json.Valid(data) {
		return nil, echo.NewHTTPError(http.StatusBadRequest, "invalid JSON body")
	}
	return data, nil
}

// Create creates an integration with the specification of the provider.
// With a browser step the dashboard continues the flow on the platform.
//
// POST /api/v1/orgs/:org/integrations/:provider
func Create(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		spec, err := rawBody(c)
		if err != nil {
			return common.Error(c, err)
		}
		r, err := p.Create(c.Request().Context(), common.Actor(c), c.Param("org"), spec)
		return common.Reply(c, r, err)
	}
}

// Show returns an integration.
//
// GET /api/v1/orgs/:org/integrations/:provider/:id
func Show(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		v, err := p.Show(common.Actor(c), c.Param("org"), c.Param("id"))
		return common.Reply(c, v, err)
	}
}

// Update changes an integration (specification of the provider).
//
// PUT /api/v1/orgs/:org/integrations/:provider/:id
func Update(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		spec, err := rawBody(c)
		if err != nil {
			return common.Error(c, err)
		}
		v, err := p.Update(c.Request().Context(), common.Actor(c), c.Param("org"), c.Param("id"), spec)
		return common.Reply(c, v, err)
	}
}

// Delete removes an integration from Mottainai.
//
// DELETE /api/v1/orgs/:org/integrations/:provider/:id
func Delete(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, nil, p.Delete(common.Actor(c), c.Param("org"), c.Param("id")))
	}
}

// Connect returns the browser step to link a connection (?redirect=true
// redirects a GET step).
//
// GET /api/v1/orgs/:org/integrations/:provider/:id/connect
func Connect(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		step, err := p.Connect(common.Actor(c), c.Param("org"), c.Param("id"))
		if err != nil {
			return common.Error(c, err)
		}
		if c.QueryParam("redirect") == "true" && step.Method == http.MethodGet {
			return c.Redirect(http.StatusFound, step.URL)
		}
		return c.JSON(http.StatusOK, step)
	}
}

// Connections returns the connections linked to the integration.
//
// GET /api/v1/orgs/:org/integrations/:provider/:id/connections
func Connections(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		l, err := p.Connections(common.Actor(c), c.Param("org"), c.Param("id"))
		return common.Reply(c, l, err)
	}
}

// Repositories returns the repositories of a connection with their
// mapping to the projects.
//
// GET /api/v1/orgs/:org/integrations/:provider/:id/connections/:conn/repositories
func Repositories(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		l, err := p.Repositories(c.Request().Context(), common.Actor(c), c.Param("org"), c.Param("id"), c.Param("conn"))
		return common.Reply(c, l, err)
	}
}

// RepositoriesSpec is the body of SetRepositories.
type RepositoriesSpec struct {
	Repositories []integration.RepoSpec `json:"repositories"`
}

// SetRepositories replaces the mapping of the repositories
// ({"repositories": [{"repo": "owner/name", "project": "web", "filter":
// "refs/heads/main"}]}): only the mapped repositories create tasks.
//
// PUT /api/v1/orgs/:org/integrations/:provider/:id/connections/:conn/repositories
func SetRepositories(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		spec, err := common.BindJSON[RepositoriesSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		conn, err := p.SetRepositories(common.Actor(c), c.Param("org"), c.Param("id"), c.Param("conn"), spec.Repositories)
		return common.Reply(c, conn, err)
	}
}

// Disconnect unlinks a connection.
//
// DELETE /api/v1/orgs/:org/integrations/:provider/:id/connections/:conn
func Disconnect(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p, err := provider(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, nil, p.Disconnect(common.Actor(c), c.Param("org"), c.Param("id"), c.Param("conn")))
	}
}

// Callback completes a browser flow of the platform and redirects to the
// dashboard (/?integration=<provider>&id=<id>&action=<action>&result=ok
// or result=error&reason=...) or, with ?format=json, returns JSON.
//
// GET /api/v1/integrations/:provider/:id/callback/:step
func Callback(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var res *integration.CallbackResult
		p, err := provider(h, c)
		if err == nil {
			res, err = p.Callback(c.Request().Context(), c.Param("id"), c.Param("step"), c.QueryParams())
		}
		if c.QueryParam("format") == "json" {
			return common.Reply(c, res, err)
		}
		v := url.Values{}
		v.Set("integration", c.Param("provider"))
		v.Set("id", c.Param("id"))
		v.Set("step", c.Param("step"))
		if err != nil {
			v.Set("result", "error")
			v.Set("reason", err.Error())
		} else {
			v.Set("result", "ok")
			v.Set("action", res.Action)
		}
		common.Ctx(c).SubURLRedirect("/?" + v.Encode())
		return nil
	}
}
