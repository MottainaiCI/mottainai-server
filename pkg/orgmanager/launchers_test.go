/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	launcher "github.com/MottainaiCI/mottainai-server/pkg/launcher"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func TestLaunchers(t *testing.T) {
	// alice manager of acme; bob member of acme and of the project ci;
	// carol member of acme only; dave outside of acme.
	m, u, _ := setupAcme(t)
	alice, bob, carol, dave := Actor{ID: u["alice"]}, Actor{ID: u["bob"]}, Actor{ID: u["carol"]}, Actor{ID: u["dave"]}
	m.CreateProject(alice, "acme", ProjectSpec{Name: "other"})
	name := "Deploy prod / web ✓"
	spec := LauncherSpec{Name: name, Project: "ci", Type: launcher.TypeTask,
		Task: &tasks.Task{Image: "debian", Script: []string{"deploy"}}}

	// Only who can create tasks in the project defines a launcher.
	if _, err := m.CreateLauncher(carol, "acme", spec); !errors.Is(err, ErrForbidden) {
		t.Fatalf("carol can't create tasks in ci: %v", err)
	}
	if _, err := m.CreateLauncher(dave, "acme", spec); err == nil {
		t.Fatal("dave isn't a member of acme")
	}
	for _, bad := range []LauncherSpec{
		{Name: "x", Project: "missing", Type: "task", Task: spec.Task},
		{Name: "x", Project: "ci", Type: "pipeline", Task: spec.Task},
		{Name: "x", Project: "ci", Type: "plan", Task: spec.Task},
		{Name: strings.Repeat("a", 513), Project: "ci", Type: "task", Task: spec.Task},
		{Name: "x", Type: "task", Task: spec.Task},
	} {
		if _, err := m.CreateLauncher(bob, "acme", bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: expected invalid: %v", bad, err)
		}
	}
	v, err := m.CreateLauncher(bob, "acme", spec)
	if err != nil {
		t.Fatal(err)
	}
	if v.Owner != u["bob"] || v.Project != "ci" || v.Type != "task" || v.Task == nil || v.Permission != "admin" ||
		v.Visibility != "private" || v.Name != name || v.LastRun != nil {
		t.Fatalf("unexpected launcher %+v", v)
	}
	// The key is organization and name.
	if _, err := m.CreateLauncher(alice, "acme", spec); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicated name: %v", err)
	}

	// Private: carol doesn't see it, alice (manager) is admin.
	if _, err := m.ShowLauncher(carol, "acme", name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("carol sees a private launcher: %v", err)
	}
	if v, err := m.ShowLauncher(alice, "acme", name); err != nil || v.Permission != "admin" || v.Task == nil {
		t.Fatalf("manager: %+v %v", v, err)
	}

	// Internal: carol sees it without the definition but can't run it.
	if _, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Visibility: acl.VisibilityInternal}); err != nil {
		t.Fatal(err)
	}
	if v, err := m.ShowLauncher(carol, "acme", name); err != nil || v.Permission != "read" || v.Task != nil || v.Entries != nil {
		t.Fatalf("internal launcher for carol: %+v %v", v, err)
	}
	if _, err := m.PrepareRun(carol, "acme", name); !errors.Is(err, ErrForbidden) {
		t.Fatalf("carol can't run: %v", err)
	}

	// Grant run (write) to carol; only subjects of acme.
	for _, e := range []acl.Entry{{Subject: "user", ID: "dave", Perm: "write"}, {Subject: "org", ID: "other", Perm: "write"}} {
		if _, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Entries: &[]acl.Entry{e}}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: expected invalid: %v", e, err)
		}
	}
	if _, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Entries: &[]acl.Entry{
		{Subject: "user", ID: "carol", Perm: "write"}}}); err != nil {
		t.Fatal(err)
	}
	if v, err := m.ShowLauncher(carol, "acme", name); err != nil ||
		v.Permission != "write" || v.Task == nil || v.Task.Image != "debian" || v.Entries != nil {
		t.Fatalf("task detail for carol: %+v %v", v, err)
	}
	if list, err := m.ListLaunchers(carol, "acme"); err != nil || len(list) != 1 ||
		list[0].Task != nil || list[0].Entries != nil {
		t.Fatalf("launcher list for carol: %+v %v", list, err)
	}
	if _, err := m.UpdateLauncher(carol, "acme", name, LauncherSpec{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("carol can't update: %v", err)
	}

	// Run: copy of the definition with the identity of the owner.
	prep, err := m.PrepareRun(carol, "acme", name)
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(prep.Task.Environment, " ")
	if prep.Task.Owner != u["bob"] || prep.Owner.ID != u["bob"] || prep.Run.By != u["carol"] || prep.Run.Type != "task" ||
		!strings.Contains(env, "MOTTAINAI_LAUNCHER_USER=carol") || !strings.Contains(env, "MOTTAINAI_LAUNCHER="+name) {
		t.Fatalf("unexpected run %+v %+v", prep.Run, prep.Task)
	}
	prep.Run.TaskID = "new"
	if err := m.SaveRun(prep.Run); err != nil {
		t.Fatal(err)
	}
	if runs, err := m.ListLauncherRuns(carol, "acme", name, 10); err != nil || len(runs) != 1 || runs[0].TaskID != "new" {
		t.Fatalf("runs: %v %v", runs, err)
	}
	if v, _ := m.ShowLauncher(carol, "acme", name); v.LastRun == nil || v.LastRun.By != u["carol"] {
		t.Fatalf("last run: %+v", v.LastRun)
	}

	// Change of type: pipeline.
	pipe := &tasks.Pipeline{Chain: []string{"a", "b"}, Tasks: map[string]tasks.Task{"a": {}, "b": {}}}
	if v, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Type: launcher.TypePipeline, Pipeline: pipe}); err != nil ||
		v.Type != "pipeline" || v.Task != nil || v.Pipeline == nil {
		t.Fatalf("pipeline: %+v %v", v, err)
	}
	if v, err := m.ShowLauncher(carol, "acme", name); err != nil ||
		v.Permission != "write" || v.Pipeline == nil || len(v.Pipeline.Tasks) != 2 || v.Entries != nil {
		t.Fatalf("pipeline detail for carol: %+v %v", v, err)
	}
	if prep, err := m.PrepareRun(carol, "acme", name); err != nil || prep.Pipeline == nil || prep.Pipeline.Tasks["b"].Owner != u["bob"] {
		t.Fatalf("pipeline run: %v", err)
	}
	// Move to a project where the owner can't create tasks.
	if _, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Project: "other"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("project of another owner: %v", err)
	}

	// Disabled.
	off, on := true, false
	m.UpdateLauncher(bob, "acme", name, LauncherSpec{Disabled: &off})
	if _, err := m.PrepareRun(carol, "acme", name); !errors.Is(err, ErrConflict) {
		t.Fatalf("disabled launcher: %v", err)
	}
	m.UpdateLauncher(bob, "acme", name, LauncherSpec{Disabled: &on})

	// The owner leaves the project: a new owner takes it.
	if _, err := m.SetProjectRole(alice, "acme", "ci", u["bob"], "none"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PrepareRun(carol, "acme", name); !errors.Is(err, ErrConflict) {
		t.Fatalf("owner without permission: %v", err)
	}
	// Only the owner transfers the launcher: the managers and the other
	// members can't take it.
	if _, err := m.UpdateLauncher(alice, "acme", name, LauncherSpec{Owner: u["alice"]}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("manager takes the ownership: %v", err)
	}
	if _, err := m.UpdateLauncher(carol, "acme", name, LauncherSpec{Owner: "carol"}); err == nil {
		t.Fatal("member takes the ownership")
	}
	if _, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Owner: "dave"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("transfer outside the organization: %v", err)
	}
	if v, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Owner: "alice"}); err != nil || v.Owner != u["alice"] {
		t.Fatalf("transfer: %+v %v", v, err)
	}
	// The previous owner isn't admin anymore.
	if _, err := m.UpdateLauncher(bob, "acme", name, LauncherSpec{Owner: "bob"}); err == nil {
		t.Fatal("previous owner transfers back the launcher")
	}
	if prep, err := m.PrepareRun(carol, "acme", name); err != nil || prep.Pipeline.Owner != u["alice"] {
		t.Fatalf("run after take ownership: %v", err)
	}

	if err := m.DeleteLauncher(carol, "acme", name); !errors.Is(err, ErrForbidden) {
		t.Fatalf("carol can't delete: %v", err)
	}
	if err := m.DeleteLauncher(alice, "acme", name); err != nil {
		t.Fatal(err)
	}
	if runs, _ := m.Driver.FindDocuments(launcher.RunsColl, nil, ""); len(runs) != 0 {
		t.Fatal("runs not removed")
	}
}

func TestLauncherSpecJSON(t *testing.T) {
	var spec LauncherSpec
	data := `{"name":"build","project":"ci","type":"pipeline","visibility":"internal",
		"entries":[{"subject":"project","id":"ci","perm":"write"}],
		"pipeline":{"chain":["a","b"],"tasks":{
			"a":{"image":"debian:12","script":["make"],"secrets":[{"name":"token","env":"TOKEN"}]},
			"b":{"image":"debian:12","script":["make test"]}}}}`
	if err := json.Unmarshal([]byte(data), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Pipeline == nil || len(spec.Pipeline.Tasks) != 2 || spec.Pipeline.Tasks["a"].Secrets[0].Env != "TOKEN" {
		t.Fatalf("unexpected spec %+v", spec.Pipeline)
	}
	m, u, _ := setupAcme(t)
	v, err := m.CreateLauncher(Actor{ID: u["bob"]}, "acme", spec)
	if err != nil {
		t.Fatal(err)
	}
	// The project entry is resolved by name.
	if v.Type != launcher.TypePipeline || len(v.Entries) != 1 || v.Entries[0].ID == "ci" {
		t.Fatalf("unexpected launcher %+v", v)
	}
}
