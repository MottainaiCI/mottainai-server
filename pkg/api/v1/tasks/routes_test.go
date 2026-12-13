/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
)

func TestSetupRoutes(t *testing.T) {
	e := echo.New()
	m := &mottainai.Mottainai{
		Echo:   e,
		App:    e.Group(""),
		Config: setting.NewConfig(nil),
		Logger: logging.New(),
	}
	Register(api.NewHandler(m, nil))

	routes := map[string]bool{}
	for _, r := range e.Router().Routes() {
		routes[r.Method+" "+r.Path] = true
	}
	for _, want := range []string{
		"GET /api/v1/tasks/:id",
		"POST /api/v1/tasks",
		"GET /api/v1/tasks/:id/storages/:sid/files/*",
		"GET /api/v1/pipelines/:id",
		"POST /api/v1/pipelines/:id/completed",
		"POST /api/v1/tasks/:id/artefacts",
	} {
		if !routes[want] {
			t.Errorf("route %s not registered", want)
		}
	}
	for r := range routes {
		if r == "GET /api/v1/tasks/:id.yaml" || r == "GET /api/v1/pipelines/:id.yaml" {
			t.Errorf("route %s must be dispatched by the :id route", r)
		}
	}
}

func TestYamlSuffix(t *testing.T) {
	e := echo.New()
	var got string
	h := yamlSuffix(
		func(c *echo.Context) error { got = "json:" + c.Param("id"); return nil },
		func(c *echo.Context) error { got = "yaml:" + c.Param("id"); return nil },
	)
	e.GET("/api/tasks/:id", h)

	for path, want := range map[string]string{
		"/api/tasks/abc":      "json:abc",
		"/api/tasks/abc.yaml": "yaml:abc",
	} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if got != want {
			t.Errorf("%s: got %q want %q", path, got, want)
		}
	}
}
