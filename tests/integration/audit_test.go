/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/url"
	"strings"
	"testing"
	"time"

	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

func auditEvents(t *testing.T, q audit.Query) []audit.Event {
	t.Helper()
	l, _, err := audit.List(helpers.DB.Driver, q)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestAuditTrail checks the data of the events recorded by the API (on
// the database) and the cleanup.
func TestAuditTrail(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	db := helpers.DB
	admin := helpers.Tokens[0].Key
	aliceID, alice := newUser(t, "alice")
	newUser(t, "bob")
	m := orgmanager.NewManager(db.Driver)
	if _, err := m.CreateOrganization(orgmanager.Actor{ID: aliceID}, "audited", ""); err != nil {
		t.Fatal(err)
	}

	// Creation of a repository: action, target and data of the request.
	spec := `{"name":"infra","url":"https://git.example.org/acme/infra.git","secret":"infra-token",
		"iac":{"net":{"tool":"opentofu","environment":["API_TOKEN=xyz"]}}}`
	if code := callBody(t, "POST", "/api/v1/orgs/audited/projects/default/repositories", alice, "application/json", spec); code != 201 {
		t.Fatalf("create repository: %d", code)
	}
	l := auditEvents(t, audit.Query{Action: "orgs.repository_create"})
	if len(l) != 1 {
		t.Fatalf("events: %+v", l)
	}
	e := l[0]
	if e.UserID != aliceID || e.UserName != "alice" || e.Resource != "repositories" || e.ResourceID != "infra" ||
		e.Status != 201 || e.Organization != "audited" || e.OrgID == "" || e.ProjectID == "" ||
		e.Details["project"] != "default" || e.Details["req.url"] != "https://git.example.org/acme/infra.git" ||
		e.Details["resp.id"] == "" || e.Time == "" {
		t.Fatalf("unexpected event %+v", e)
	}
	if strings.Contains(e.Details["req.iac"], "xyz") {
		t.Fatalf("credentials in the event: %s", e.Details["req.iac"])
	}
	// A failed operation records the error.
	callBody(t, "POST", "/api/v1/orgs/audited/projects/default/repositories", alice, "application/json", spec)
	l = auditEvents(t, audit.Query{Action: "orgs.repository_create"})
	if len(l) != 2 || l[0].Status != 409 || l[0].Details["resp.error"] == "" {
		t.Fatalf("failed operation: %+v", l[0])
	}
	// Member by name: the user is in the data of the request.
	callBody(t, "PUT", "/api/v1/orgs/audited/members", alice, "application/json", `{"user":"bob","role":"member"}`)
	l = auditEvents(t, audit.Query{Action: "orgs.set_member"})
	if len(l) != 1 || l[0].ResourceID != "audited" || l[0].Details["req.user"] != "bob" || l[0].Details["req.role"] != "member" {
		t.Fatalf("set member: %+v", l)
	}
	// Passwords are never stored.
	form := url.Values{"email": {"alice@example.net"}, "password": {"N3wPassw0rd!"}}.Encode()
	if code := callBody(t, "PUT", "/api/v1/users/"+aliceID, admin, "application/x-www-form-urlencoded", form); code != 200 {
		t.Fatalf("edit user: %d", code)
	}
	l = auditEvents(t, audit.Query{Action: "users.edit"})
	if len(l) != 1 || l[0].ResourceID != aliceID || l[0].Details["req.password"] != audit.Redacted ||
		l[0].Details["req.email"] != "alice@example.net" {
		t.Fatalf("edit user: %+v", l)
	}

	// Cleanup (native removal on the database).
	old := &audit.Event{Action: "old", Time: time.Now().UTC().AddDate(0, 0, -40).Format(audit.TimeFormat)}
	if err := audit.Record(db.Driver, old); err != nil {
		t.Fatal(err)
	}
	total := len(auditEvents(t, audit.Query{PageSize: 500}))
	n, err := audit.Cleanup(db.Driver, 30, time.Now())
	if err != nil || n != 1 || len(auditEvents(t, audit.Query{PageSize: 500})) != total-1 {
		t.Fatalf("cleanup: %d %v", n, err)
	}
}
