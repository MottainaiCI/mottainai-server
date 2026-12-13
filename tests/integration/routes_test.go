/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/http"
	"strings"
	"testing"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// Routes of the schema that aren't registered as they are: the paths
// with a suffix after a parameter are dispatched by the route of the
// parameter, the task log is served by the static artefact handler.
// The routes with an empty alternative aren't registered.
var unregisteredRoutes = map[string]string{
	"/api/v1/tasks/:id.yaml":       "/api/v1/tasks/:id",
	"/api/v1/pipelines/:id.yaml":   "/api/v1/pipelines/:id",
	"/artefact/:key/build_:id.log": "/artefact/*",
	// Never implemented.
	"/api/v1/queues/:qid": "",
}

// TestSchemaRoutes checks that every route of the API schema is
// registered on the echo router with the same method.
func TestSchemaRoutes(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, r := range helpers.Server.Echo.Router().Routes() {
		registered[r.Method+" "+r.Path] = true
	}

	prefix := helpers.Config.GetWeb().GroupAppPath()
	for group, routes := range v1.Schema.Groups() {
		for name, r := range routes {
			p := r.GetPath()
			if alt, ok := unregisteredRoutes[p]; ok {
				if alt == "" {
					continue
				}
				p = alt
			}
			method := strings.ToUpper(r.GetType())
			if method == "ANY" {
				method = http.MethodGet
			}
			if !registered[method+" "+prefix+p] {
				t.Errorf("%s/%s: %s %s not registered", group, name, method, prefix+p)
			}
		}
	}
}
