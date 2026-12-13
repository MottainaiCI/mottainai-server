/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package launchers

import (
	"io"
	"net/http/httptest"
	"net/url"
	"testing"

	echo "github.com/labstack/echo/v5"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
)

// The names are any string: the clients escape them in the path.
func TestNameFromPath(t *testing.T) {
	e := echo.New()
	route := v1.Schema.GetOrganizationRoute("launcher_run")
	route.ToEcho(e, func(c *echo.Context) error { return c.String(200, name(c)) })
	for _, n := range []string{"deploy", "Deploy prod / web", "50% off", "a?b#c", "è ✓"} {
		path := route.InterpolatePath(map[string]interface{}{":org": "acme", ":name": url.PathEscape(n)})
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest("POST", path, nil))
		body, _ := io.ReadAll(rec.Body)
		if rec.Code != 200 || string(body) != n {
			t.Errorf("%q: got %d %q (path %s)", n, rec.Code, body, path)
		}
	}
}
