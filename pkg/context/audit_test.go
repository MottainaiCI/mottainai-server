/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import "testing"

func TestAuditResource(t *testing.T) {
	for route, want := range map[string]string{
		"/api/v1/orgs/:org/launchers/:name":                      "launchers",
		"/api/v1/orgs/:org/launchers/:name/run":                  "launchers",
		"/api/v1/orgs/:org/members":                              "orgs",
		"/api/v1/orgs":                                           "orgs",
		"/api/v1/namespaces/:id/tag":                             "namespaces",
		"/api/v1/orgs/:org/projects/:project/repositories/:name": "repositories",
		"/api/v1/auth/login":                                     "login",
	} {
		if got := auditResource(route); got != want {
			t.Errorf("%s: got %q, want %q", route, got, want)
		}
	}
}

func TestAuditedRoute(t *testing.T) {
	for route, want := range map[string]bool{
		"/api/v1/auth/login":                    false,
		"/api/v1/auth/logout":                   false,
		"/api/v1/auth/oauth/:provider/callback": false,
		"/api/v1/auth/password":                 true,
		"/api/v1/orgs/:org/launchers/:name":     true,
	} {
		if got := auditedRoute(route); got != want {
			t.Errorf("%s: got %v, want %v", route, got, want)
		}
	}
}
