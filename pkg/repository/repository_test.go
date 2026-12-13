/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package repository

import (
	"testing"

	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func TestValidate(t *testing.T) {
	ok := func() *Repository {
		return &Repository{Name: "infra", URL: "git@git.example.org:acme/infra.git",
			IaC:       map[string]Workflow{"net": {Tool: ToolOpenTofu, Directory: "tofu"}},
			Workflows: map[string]Workflow{"ci": {Tool: ToolGitlab}}}
	}
	r := ok()
	if err := r.Validate(); err != nil || r.Branch != "main" {
		t.Fatalf("valid repository: %v %q", err, r.Branch)
	}
	cases := map[string]func(r *Repository){
		"name":             func(r *Repository) { r.Name = "../x" },
		"url":              func(r *Repository) { r.URL = "file:///etc" },
		"url option":       func(r *Repository) { r.URL = "-oProxyCommand=x" },
		"branch":           func(r *Repository) { r.Branch = "a..b" },
		"branch option":    func(r *Repository) { r.Branch = "-x" },
		"directory":        func(r *Repository) { r.IaC = map[string]Workflow{"net": {Tool: ToolOpenTofu, Directory: "../.."}} },
		"absolute dir":     func(r *Repository) { r.IaC = map[string]Workflow{"net": {Tool: ToolOpenTofu, Directory: "/etc"}} },
		"iac in workflows": func(r *Repository) { r.Workflows = map[string]Workflow{"x": {Tool: ToolLxdCompose}} },
		"ci in iac":        func(r *Repository) { r.IaC = map[string]Workflow{"x": {Tool: ToolArgo}} },
		"tool":             func(r *Repository) { r.IaC = map[string]Workflow{"x": {Tool: "terraform"}} },
		"duplicate name":   func(r *Repository) { r.Workflows = map[string]Workflow{"net": {Tool: ToolGitlab}} },
		"task without def": func(r *Repository) { r.Workflows = map[string]Workflow{"x": {Tool: ToolTask}} },
		"def for ci tool": func(r *Repository) {
			r.Workflows = map[string]Workflow{"x": {Tool: ToolArgo, Task: &tasks.Task{}}}
		},
		"environment": func(r *Repository) {
			r.Workflows = map[string]Workflow{"x": {Tool: ToolArgo, Environment: []string{"NOVALUE"}}}
		},
		"property": func(r *Repository) { r.Properties = map[string]string{"a b": "x"} },
		"task credentials": func(r *Repository) {
			r.Workflows = map[string]Workflow{"x": {Tool: ToolTask, Task: &tasks.Task{PrivKey: "auth:u:p"}}}
		},
	}
	for name, change := range cases {
		r := ok()
		change(r)
		if err := r.Validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestWorkflowActions(t *testing.T) {
	w := &Workflow{Tool: ToolOpenTofu}
	if w.DefaultAction() != "plan" || !w.HasAction("apply") || w.HasAction("run") {
		t.Fatal("unexpected opentofu actions")
	}
	if TaskType(ToolTask) != "" || TaskType(ToolLxdCompose) != "lxd-compose" || !IsIaCTool(ToolSshCompose) || IsIaCTool(ToolGitlab) {
		t.Fatal("unexpected tool mapping")
	}
	r := &Repository{Properties: map[string]string{"a": "1", "b": "2"}}
	w.Properties = map[string]string{"b": "3"}
	if p := r.MergedProperties(w); p["a"] != "1" || p["b"] != "3" {
		t.Fatalf("merged properties: %v", p)
	}
	if l := (&Workflow{Properties: map[string]string{"z": "1", "a": "2"}}).PropertyList(); l[0] != "a=2" || l[1] != "z=1" {
		t.Fatalf("property list: %v", l)
	}
}
