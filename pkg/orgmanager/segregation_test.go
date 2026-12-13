/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"strings"
	"testing"

	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// Segregation of the permissions on the repositories, their events,
// reports and state, the audit trail and the remotes of the agents.
//
// Actors (setupAcme): alice manager of acme, bob member of acme and of
// the project ci, carol member of acme only, dave outside, root
// superadmin. A second organization "other" is managed by dave.

func tofuSpec() RepositorySpec {
	secret := "git-token"
	return RepositorySpec{
		Name:       "infra",
		URL:        "https://git.example.org/acme/infra.git",
		Branch:     "main",
		Secret:     &secret,
		Properties: map[string]string{"workspace": "prod", "region": "eu"},
		IaC: map[string]repository.Workflow{
			"network": {Tool: repository.ToolOpenTofu, Directory: "tofu/network", Queue: "iac",
				Properties:  map[string]string{"region": "us"},
				Environment: []string{"TF_LOG=info"}},
			"lab": {Tool: repository.ToolLxdCompose, Properties: map[string]string{"project": "lab"}},
		},
		Workflows: map[string]repository.Workflow{
			"build": {Tool: repository.ToolTask, Task: &tasks.Task{Image: "debian", Script: []string{"make"}}},
		},
	}
}

func TestRepositorySegregation(t *testing.T) {
	m, u, _ := setupAcme(t)
	store := m.Driver.(*memStore)
	alice, bob, carol, dave := Actor{ID: u["alice"]}, Actor{ID: u["bob"]}, Actor{ID: u["carol"]}, Actor{ID: u["dave"]}
	root := Actor{ID: "root", SysAdmin: true}
	if _, err := m.CreateOrganization(dave, "other", ""); err != nil {
		t.Fatal(err)
	}

	// Only the admins of the project create the repositories.
	if _, err := m.CreateRepository(bob, "acme", "ci", tofuSpec()); !errors.Is(err, ErrForbidden) {
		t.Fatalf("project member creates a repository: %v", err)
	}
	for _, a := range []Actor{carol, dave, {}} {
		if _, err := m.CreateRepository(a, "acme", "ci", tofuSpec()); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%v creates a repository of a private project: %v", a.ID, err)
		}
	}
	v, err := m.CreateRepository(alice, "acme", "ci", tofuSpec())
	if err != nil {
		t.Fatal(err)
	}
	if v.Permission != "admin" || v.Organization != "acme" || v.Project != "ci" {
		t.Fatalf("unexpected view %+v", v)
	}
	if _, err := m.CreateRepository(alice, "acme", "ci", tofuSpec()); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate repository: %v", err)
	}
	// Validation: the IaC tools only in the IaC, credentials refused.
	bad := tofuSpec()
	bad.Name = "bad"
	bad.Workflows = map[string]repository.Workflow{"x": {Tool: repository.ToolOpenTofu}}
	if _, err := m.CreateRepository(alice, "acme", "ci", bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("IaC tool in the workflows: %v", err)
	}
	bad = tofuSpec()
	bad.Name = "bad"
	creds := "auth:user:password"
	bad.Secret = &creds
	if _, err := m.CreateRepository(alice, "acme", "ci", bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("credentials in the secret: %v", err)
	}
	bad = tofuSpec()
	bad.Name, bad.URL = "bad", "--upload-pack=evil"
	if _, err := m.CreateRepository(alice, "acme", "ci", bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid url: %v", err)
	}

	// Read: the readers of the project (not the other members of the
	// organization nor the other organizations).
	if r, err := m.ShowRepository(bob, "acme", "ci", "infra"); err != nil || r.Permission != "write" {
		t.Fatalf("project member reads the repository: %+v %v", r, err)
	}
	for _, a := range []Actor{carol, dave} {
		if _, err := m.ShowRepository(a, "acme", "ci", "infra"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s reads the repository: %v", a.ID, err)
		}
		if _, err := m.ListRepositories(a, "acme", "ci", ListOptions{}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s lists the repositories: %v", a.ID, err)
		}
	}
	if l, err := m.ListRepositories(bob, "acme", "ci", ListOptions{Search: "INF"}); err != nil || l.Total != 1 {
		t.Fatalf("list: %+v %v", l, err)
	}
	// A token scoped on another project doesn't see the repository.
	def, _ := m.ShowProject(alice, "acme", "default")
	if _, err := m.ShowRepository(alice.WithScope(def.OrgID, def.ID), "acme", "ci", "infra"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("scoped token of another project: %v", err)
	}

	// Changes: only the admins of the project.
	desc := "x"
	if _, err := m.UpdateRepository(bob, "acme", "ci", "infra", RepositorySpec{Description: &desc}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member updates the repository: %v", err)
	}
	if err := m.DeleteRepository(bob, "acme", "ci", "infra"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member removes the repository: %v", err)
	}
	if _, err := m.UpdateRepository(alice, "acme", "ci", "infra", RepositorySpec{Name: "renamed"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rename: %v", err)
	}
	if _, err := m.UpdateRepository(root, "acme", "ci", "infra", RepositorySpec{Description: &desc}); err != nil {
		t.Fatalf("superadmin update: %v", err)
	}

	// Run: the writers of the project, with their identity.
	if _, err := m.PrepareRepositoryRun(carol, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "network"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("carol runs: %v", err)
	}
	if _, err := m.PrepareRepositoryRun(bob, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing workflow: %v", err)
	}
	if _, err := m.PrepareRepositoryRun(bob, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "network", Action: "rm -rf"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid action: %v", err)
	}
	if _, err := m.PrepareRepositoryRun(bob, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "network", Commit: "main; rm"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid commit: %v", err)
	}
	run, err := m.PrepareRepositoryRun(bob, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "network",
		Environment: []string{"A=1"}})
	if err != nil {
		t.Fatal(err)
	}
	tk := run.Task
	if run.Kind != repository.KindIaC || run.Action != "plan" || tk.Type != "opentofu" || tk.Owner != u["bob"] ||
		tk.Source != "https://git.example.org/acme/infra.git" || tk.Branch != "main" || tk.PrivKey != "git-token" ||
		tk.Directory != "tofu/network" || tk.Queue != "iac" || tk.RepositoryID != v.ID || tk.Workflow != "network" ||
		tk.Property("region") != "us" || tk.Property("workspace") != "prod" {
		t.Fatalf("unexpected task %+v", tk)
	}
	env := strings.Join(tk.Environment, " ")
	for _, e := range []string{"TF_LOG=info", "A=1", EnvRepository + "=infra", EnvAction + "=plan"} {
		if !strings.Contains(env, e) {
			t.Fatalf("missing %s in %v", e, tk.Environment)
		}
	}
	run, err = m.PrepareRepositoryRun(bob, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "build"})
	if err != nil || run.Task.Image != "debian" || run.Task.Type != "" || run.Task.Source == "" {
		t.Fatalf("native workflow: %+v %v", run, err)
	}

	// Start of a run: queued event, running state and audit.
	r, _ := m.GetRepositoryByID(v.ID)
	run, _ = m.PrepareRepositoryRun(bob, "acme", "ci", "infra", RepositoryRunSpec{Workflow: "network", Action: "apply"})
	m.StartRepositoryRun(run, "task1", "", nil)
	st, err := m.RepositoryStates(bob, "acme", "ci", "infra")
	if err != nil || len(st) != 1 || st[0].Status != repository.StateRunning || st[0].TaskID != "task1" {
		t.Fatalf("state: %+v %v", st, err)
	}
	if _, err := m.RepositoryStates(carol, "acme", "ci", "infra"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("carol reads the state: %v", err)
	}
	evs, err := m.ListRepositoryEvents(bob, "acme", "ci", "infra", RepositoryQuery{Workflow: "network"})
	if err != nil || evs.Total != 1 || evs.Items[0].Type != repository.EventQueued || evs.Items[0].OrgID != r.OrgID {
		t.Fatalf("events: %+v %v", evs, err)
	}
	if _, err := m.ListRepositoryEvents(dave, "acme", "ci", "infra", RepositoryQuery{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dave reads the events: %v", err)
	}

	// Agents: only the tasks of the repository (and of its project).
	if _, err := m.TaskRepository(&tasks.Task{ID: "t", RepositoryID: "other", ProjectID: r.ProjectID}, r.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("task of another repository: %v", err)
	}
	if _, err := m.TaskRepository(&tasks.Task{ID: "t", RepositoryID: r.ID, ProjectID: "x"}, r.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("task of another project: %v", err)
	}
	if _, err := m.TaskRepository(&tasks.Task{ID: "t"}, r.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("task without repository: %v", err)
	}
	if got, err := m.TaskRepository(&tasks.Task{ID: "t", RepositoryID: r.ID, ProjectID: r.ProjectID}, r.ID); err != nil || got.ID != r.ID {
		t.Fatalf("task of the repository: %v", err)
	}

	// Reports: visible only through their repository.
	rep := &repository.Report{Workflow: "network", Action: "plan", Content: "Plan: 1 to add"}
	if err := m.AddRepositoryReport(r, rep); err != nil {
		t.Fatal(err)
	}
	if err := m.AddRepositoryReport(r, &repository.Report{Content: strings.Repeat("x", repository.MaxReportSize+1)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("report too big: %v", err)
	}
	if l, err := m.ListRepositoryReports(bob, "acme", "ci", "infra", RepositoryQuery{}); err != nil || l.Total != 1 || l.Items[0].Content != "" {
		t.Fatalf("reports: %+v %v", l, err)
	}
	if got, err := m.ShowRepositoryReport(bob, "acme", "ci", "infra", rep.ID); err != nil || got.Content == "" {
		t.Fatalf("report: %v", err)
	}
	other := tofuSpec()
	other.Name = "other"
	if _, err := m.CreateRepository(alice, "acme", "ci", other); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ShowRepositoryReport(bob, "acme", "ci", "other", rep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("report of another repository: %v", err)
	}

	// Removal: events and reports are removed with the repository.
	if err := m.DeleteRepository(alice, "acme", "ci", "infra"); err != nil {
		t.Fatal(err)
	}
	for _, coll := range []string{repository.EventsColl, repository.ReportsColl} {
		if l, _ := store.FindDocuments(coll, dbcommon.Filter{"repository_id": r.ID}, ""); len(l) != 0 {
			t.Fatalf("%s not removed", coll)
		}
	}

	// The run is in the audit trail of the organization.
	trail, err := m.OrganizationAudit(alice, "acme", audit.Query{Action: audit.ActionRepositoryRun})
	if err != nil || trail.Total != 1 || trail.Items[0].UserID != u["bob"] {
		t.Fatalf("audit: %+v %v", trail, err)
	}
}

func TestAuditSegregation(t *testing.T) {
	m, u, _ := setupAcme(t)
	alice, bob, carol, dave := Actor{ID: u["alice"]}, Actor{ID: u["bob"]}, Actor{ID: u["carol"]}, Actor{ID: u["dave"]}
	acme, _ := m.GetOrganization("acme")
	otherOrg, err := m.CreateOrganization(dave, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []audit.Event{
		{Source: audit.SourceAPI, Action: "PUT /x", UserID: u["bob"], OrgID: acme.ID},
		{Source: audit.SourceAPI, Action: "PUT /y", UserID: u["carol"], OrgID: acme.ID},
		{Source: audit.SourceTask, Action: audit.ActionNamespaceTag, TaskID: "t1", OrgID: acme.ID},
		{Source: audit.SourceAPI, Action: "PUT /z", UserID: u["dave"], OrgID: otherOrg.ID},
	} {
		e := e
		if err := audit.Record(m.Driver, &e); err != nil {
			t.Fatal(err)
		}
	}
	// Managers: the trail of their organization only.
	if l, err := m.OrganizationAudit(alice, "acme", audit.Query{}); err != nil || l.Total != 3 {
		t.Fatalf("manager trail: %+v %v", l, err)
	}
	if l, err := m.OrganizationAudit(alice, "acme", audit.Query{Source: audit.SourceTask}); err != nil || l.Total != 1 || l.Items[0].TaskID != "t1" {
		t.Fatalf("filter: %+v %v", l, err)
	}
	if _, err := m.OrganizationAudit(bob, "acme", audit.Query{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member reads the trail: %v", err)
	}
	if _, err := m.OrganizationAudit(dave, "acme", audit.Query{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other organization reads the trail: %v", err)
	}
	if _, err := m.OrganizationAudit(alice.WithScope(otherOrg.ID, ""), "acme", audit.Query{}); err == nil {
		t.Fatal("token scoped on another organization reads the trail")
	}
	// Users: only their operations, whatever the filter.
	if l, err := m.AuditTrail(carol, audit.Query{UserID: u["bob"]}); err != nil || l.Total != 1 || l.Items[0].UserID != u["carol"] {
		t.Fatalf("user trail: %+v %v", l, err)
	}
	if l, err := m.AuditTrail(Actor{ID: "root", SysAdmin: true}, audit.Query{PageSize: 2}); err != nil || l.Total != 4 || len(l.Items) != 2 {
		t.Fatalf("superadmin trail: %+v %v", l, err)
	}
	if _, err := m.AuditTrail(Actor{}, audit.Query{}); !errors.Is(err, ErrForbidden) {
		t.Fatal("anonymous trail")
	}
}

func TestRemotesSegregation(t *testing.T) {
	m, u, _ := setupAcme(t)
	store := m.Driver.(*memStore)
	alice, carol, dave := Actor{ID: u["alice"]}, Actor{ID: u["carol"]}, Actor{ID: u["dave"]}
	acme, _ := m.GetOrganization("acme")
	otherOrg, _ := m.CreateOrganization(dave, "other", "")

	n1 := &nodes.Node{ID: "n1", NodeID: "agent1", OrgID: acme.ID, TokenID: "tk1", Hostname: "h1"}
	n2 := &nodes.Node{ID: "n2", NodeID: "agent2", OrgID: otherOrg.ID, TokenID: "tk2", Hostname: "h2"}
	for _, n := range []*nodes.Node{n1, n2} {
		if err := store.UpsertNode(n); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.SyncNodeRemotes(n1, []nodes.Remote{{Name: "r1", Host: "10.0.0.1", Port: 22}, {Name: "r2", Host: "10.0.0.2", Port: 22}}); err != nil {
		t.Fatal(err)
	}
	if err := m.SyncNodeRemotes(n2, []nodes.Remote{{Name: "r1", Host: "192.168.0.1", Port: 22}}); err != nil {
		t.Fatal(err)
	}
	// The restart of the agent replaces its remotes.
	if err := m.SyncNodeRemotes(n1, []nodes.Remote{{Name: "r2", Host: "10.0.0.20", Port: 2222}}); err != nil {
		t.Fatal(err)
	}
	l, err := m.ListRemotes(carol, "acme", "", "")
	if err != nil || len(l) != 1 || l[0].Name != "r2" || l[0].Host != "10.0.0.20" || l[0].OrgID != acme.ID {
		t.Fatalf("remotes of acme: %+v %v", l, err)
	}
	if l, err := m.ListRemotes(alice, "acme", n1.ID, ""); err != nil || len(l) != 1 {
		t.Fatalf("remotes of the node: %+v %v", l, err)
	}
	// The nodes of the other organizations aren't visible.
	if _, err := m.ListRemotes(alice, "acme", n2.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("node of another organization: %v", err)
	}
	if _, err := m.ListRemotes(dave, "acme", "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("other organization lists the remotes: %v", err)
	}
	// The removal of the node removes its remotes.
	if err := m.DeleteNode(alice, "acme", n1.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := m.ListRemotes(alice, "acme", "", ""); len(l) != 0 {
		t.Fatalf("remotes of a removed node: %+v", l)
	}
}
