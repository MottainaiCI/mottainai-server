/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package launcher

import (
	"strings"
	"testing"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func TestValidate(t *testing.T) {
	ok := func() *Launcher {
		return &Launcher{Name: "Deploy prod / web (v2) ✓", Type: TypeTask, Task: &tasks.Task{Script: []string{"deploy"}}}
	}
	l := ok()
	if err := l.Validate(); err != nil || l.Visibility != acl.VisibilityPrivate {
		t.Fatalf("valid launcher: %v %s", err, l.Visibility)
	}
	pl := &Launcher{Name: strings.Repeat("è", MaxNameLength), Type: TypePipeline,
		Pipeline: &tasks.Pipeline{Chain: []string{"a"}, Tasks: map[string]tasks.Task{"a": {}}}}
	if err := pl.Validate(); err != nil {
		t.Fatalf("pipeline with a name of 512 characters: %v", err)
	}
	for name, mod := range map[string]func(*Launcher){
		"empty name":     func(l *Launcher) { l.Name = "  " },
		"long name":      func(l *Launcher) { l.Name = strings.Repeat("a", MaxNameLength+1) },
		"control chars":  func(l *Launcher) { l.Name = "a\nb" },
		"type":           func(l *Launcher) { l.Type = "plan" },
		"no definition":  func(l *Launcher) { l.Task = nil },
		"type mismatch":  func(l *Launcher) { l.Type = TypePipeline },
		"both":           func(l *Launcher) { l.Pipeline = &tasks.Pipeline{} },
		"empty pipeline": func(l *Launcher) { l.Type, l.Task, l.Pipeline = TypePipeline, nil, &tasks.Pipeline{} },
		"credentials":    func(l *Launcher) { l.Task.PrivKey = "auth:u:p" },
		"visibility":     func(l *Launcher) { l.Visibility = "public" },
		"agent entry":    func(l *Launcher) { l.Entries = []acl.Entry{{Subject: "agent", ID: "x", Perm: "write"}} },
	} {
		l := ok()
		mod(l)
		if l.Validate() == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestInstantiate(t *testing.T) {
	env := Environment("deploy", "r1", "bob")
	l := &Launcher{Name: "deploy", Owner: "alice", ProjectID: "p1", Type: TypeTask,
		Task: &tasks.Task{ID: "x", Owner: "x", ProjectID: "y", Status: "done", Output: "log",
			Environment: []string{"MOTTAINAI_LAUNCHER=old", "KEEP=1"}}}
	task, pipe := l.Instantiate(env)
	if pipe != nil || task.ID != "" || task.Owner != "alice" || task.ProjectID != "p1" || task.Status != "" ||
		task.Output != "" || task.Result != "none" {
		t.Fatalf("unexpected task %+v", task)
	}
	if got := strings.Join(task.Environment, " "); got != "KEEP=1 MOTTAINAI_LAUNCHER=deploy MOTTAINAI_LAUNCHER_RUN=r1 MOTTAINAI_LAUNCHER_USER=bob" {
		t.Fatalf("unexpected environment %s", got)
	}
	if l.Task.ID != "x" || len(l.Task.Environment) != 2 || l.Task.Owner != "x" {
		t.Fatal("definition modified")
	}

	lp := &Launcher{Name: "build", Owner: "alice", ProjectID: "p1", Type: TypePipeline,
		Pipeline: &tasks.Pipeline{Tasks: map[string]tasks.Task{"a": {ID: "ta"}}}}
	_, p := lp.Instantiate(env)
	if p.Owner != "alice" || p.ProjectID != "p1" || p.Name != "build" || p.Tasks["a"].ID != "" || p.Tasks["a"].Owner != "alice" {
		t.Fatalf("unexpected pipeline %+v", p)
	}
	if lp.Pipeline.Tasks["a"].ID != "ta" {
		t.Fatal("definition of the pipeline modified")
	}
}
