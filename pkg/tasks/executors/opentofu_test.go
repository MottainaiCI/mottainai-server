/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func TestParseTofuOptions(t *testing.T) {
	task := &tasks.Task{Properties: []string{
		"workspace=staging", "var_file=env/staging.tfvars, common.tfvars", "vars=region=eu-west-1, size=2,tag=a=b",
	}}
	o, err := parseTofuOptions(task)
	if err != nil {
		t.Fatal(err)
	}
	if o.Workspace != "staging" {
		t.Errorf("workspace %q", o.Workspace)
	}
	if !reflect.DeepEqual(o.VarFiles, []string{"env/staging.tfvars", "common.tfvars"}) {
		t.Errorf("var files %v", o.VarFiles)
	}
	if !reflect.DeepEqual(o.Vars, []string{"region=eu-west-1", "size=2", "tag=a=b"}) {
		t.Errorf("vars %v", o.Vars)
	}

	for _, bad := range [][]string{
		{"var_file=../secret.tfvars"},
		{"var_file=/etc/passwd"},
		{"vars=novalue"},
		{"vars=-bad=1"},
		{"workspace=a b"},
	} {
		if _, err := parseTofuOptions(&tasks.Task{Properties: bad}); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}

	o, err = parseTofuOptions(&tasks.Task{})
	if err != nil || o.Workspace != "" || len(o.varArgs()) != 0 {
		t.Errorf("empty options: %+v %v", o, err)
	}
}

func TestTofuSteps(t *testing.T) {
	o := &tofuOptions{Workspace: "prod", VarFiles: []string{"prod.tfvars"}, Vars: []string{"a=1"}}

	init := tofuInitSteps(o)
	if len(init) != 2 ||
		strings.Join(init[0].Args, " ") != "init -input=false -no-color" ||
		strings.Join(init[1].Args, " ") != "workspace select -or-create=true prod" {
		t.Errorf("init steps %+v", init)
	}
	if len(tofuInitSteps(&tofuOptions{})) != 1 {
		t.Error("workspace selected without workspace")
	}

	cases := map[string]string{
		"plan":    "plan -input=false -no-color -out=" + tofuPlanFile + " -var-file=prod.tfvars -var a=1",
		"apply":   "apply -input=false -no-color -auto-approve -var-file=prod.tfvars -var a=1",
		"destroy": "destroy -input=false -no-color -auto-approve -var-file=prod.tfvars -var a=1",
	}
	for action, want := range cases {
		steps := tofuActionSteps(action, o)
		if len(steps) != 1 || strings.Join(steps[0].Args, " ") != want || steps[0].Quiet {
			t.Errorf("%s: %+v", action, steps)
		}
	}
	if len(tofuActionSteps("output", o)) != 0 {
		t.Error("output has action steps")
	}
}

func TestTofuPlanSummary(t *testing.T) {
	plan := `{"format_version":"1.2","resource_changes":[
	 {"address":"a.x","change":{"actions":["create"]}},
	 {"address":"a.y","change":{"actions":["create"]}},
	 {"address":"b.x","change":{"actions":["update"]}},
	 {"address":"c.x","change":{"actions":["delete","create"]}},
	 {"address":"d.x","change":{"actions":["delete"]}},
	 {"address":"e.x","change":{"actions":["no-op"]}},
	 {"address":"data.f.x","change":{"actions":["read"]}}]}`
	sum, err := tofuPlanSummary([]byte(plan))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"add": 3, "change": 1, "destroy": 2}
	if !reflect.DeepEqual(sum, want) {
		t.Errorf("summary %v, want %v", sum, want)
	}
	if _, err := tofuPlanSummary([]byte("not json")); err == nil {
		t.Error("expected error")
	}
}

func TestTofuApplySummary(t *testing.T) {
	out := "aws_instance.x: Creating...\n\nApply complete! Resources: 2 added, 1 changed, 3 destroyed.\n\nOutputs:\n"
	if s := tofuApplySummary(out); !reflect.DeepEqual(s, map[string]int{"add": 2, "change": 1, "destroy": 3}) {
		t.Errorf("apply summary %v", s)
	}
	if s := tofuApplySummary("Destroy complete! Resources: 4 destroyed.\n"); !reflect.DeepEqual(s, map[string]int{"add": 0, "change": 0, "destroy": 4}) {
		t.Errorf("destroy summary %v", s)
	}
	if s := tofuApplySummary("Error: something"); s != nil {
		t.Errorf("unexpected summary %v", s)
	}
}

func TestTofuOutputs(t *testing.T) {
	data := `{
	 "ip": {"sensitive": false, "type": "string", "value": "10.0.0.1"},
	 "password": {"sensitive": true, "type": "string", "value": "s3cr3t"},
	 "list": {"sensitive": false, "type": ["list","number"], "value": [1,2]}}`
	outs, err := tofuOutputs([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if outs["ip"] != "10.0.0.1" || outs["password"] != iacRedacted {
		t.Errorf("outputs %v", outs)
	}
	if l, ok := outs["list"].([]interface{}); !ok || len(l) != 2 {
		t.Errorf("list output %v", outs["list"])
	}
	if strings.Contains(fmt.Sprint(outs), "s3cr3t") {
		t.Error("sensitive value not redacted")
	}
}

func TestTofuResources(t *testing.T) {
	state := `{"format_version":"1.0","terraform_version":"1.9.0","values":{"root_module":{
	  "resources":[
	    {"address":"null_resource.b","mode":"managed","type":"null_resource","name":"b","provider_name":"registry.opentofu.org/hashicorp/null","values":{"id":"1"}},
	    {"address":"data.http.a","mode":"data","type":"http","name":"a","provider_name":"registry.opentofu.org/hashicorp/http"}],
	  "child_modules":[{"address":"module.net","resources":[
	    {"address":"module.net.aws_vpc.main","mode":"managed","type":"aws_vpc","name":"main","provider_name":"registry.opentofu.org/hashicorp/aws"}],
	    "child_modules":[{"resources":[{"address":"module.net.module.sub.x.y","mode":"managed","type":"x","name":"y","provider_name":"p"}]}]}]}}}`
	res, err := tofuResources([]byte(state))
	if err != nil {
		t.Fatal(err)
	}
	want := []repository.Resource{
		{Address: "data.http.a", Type: "http", Name: "a", Provider: "registry.opentofu.org/hashicorp/http", Mode: "data"},
		{Address: "module.net.aws_vpc.main", Type: "aws_vpc", Name: "main", Provider: "registry.opentofu.org/hashicorp/aws", Mode: "managed"},
		{Address: "module.net.module.sub.x.y", Type: "x", Name: "y", Provider: "p", Mode: "managed"},
		{Address: "null_resource.b", Type: "null_resource", Name: "b", Provider: "registry.opentofu.org/hashicorp/null", Mode: "managed"},
	}
	if !reflect.DeepEqual(res, want) {
		t.Errorf("resources\n%+v\nwant\n%+v", res, want)
	}

	// Empty state.
	res, err = tofuResources([]byte(`{"format_version":"1.0"}`))
	if err != nil || res == nil || len(res) != 0 {
		t.Errorf("empty state: %v %v", res, err)
	}
}
