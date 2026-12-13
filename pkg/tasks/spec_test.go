/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"net/url"
	"testing"

	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"

	"gopkg.in/yaml.v3"
)

const taskWithSpec = `
name: build
image: alpine
namespace: repo
tarstream_input_spec:
  match_prefix: [/amd64/]
  rename_paths:
    - source: /amd64/
      dest: /packages/
tarstream_output_spec:
  ignore_regexes: ['\.log$']
`

func TestTaskTarStreamSpecs(t *testing.T) {
	var task Task
	if err := yaml.Unmarshal([]byte(taskWithSpec), &task); err != nil {
		t.Fatal(err)
	}
	in, out := task.TarStreamInputSpec, task.TarStreamOutputSpec
	if in == nil || in.RenamePath[0].Dest != "/packages/" ||
		out == nil || out.IgnoreRegexes[0] != `\.log$` {
		t.Fatalf("specs not parsed %+v %+v", in, out)
	}
	if err := task.CheckTarStreamSpecs(); err != nil {
		t.Fatal(err)
	}

	// Map of the forms and of the database: JSON text.
	m := task.ToMap()
	text, ok := m["tarstream_input_spec"].(string)
	if !ok || text == "" {
		t.Fatalf("spec not converted in text: %#v", m["tarstream_input_spec"])
	}
	back := NewTaskFromMap(m)
	if back.TarStreamInputSpec == nil || back.TarStreamInputSpec.MatchPrefix[0] != "/amd64/" ||
		back.TarStreamOutputSpec == nil {
		t.Fatalf("specs lost in the map %+v", back)
	}
	// Documents with the spec as object.
	var obj map[string]interface{}
	json.Unmarshal([]byte(text), &obj)
	if NewTaskFromMap(map[string]interface{}{"tarstream_input_spec": obj}).TarStreamInputSpec == nil {
		t.Fatal("spec object not parsed")
	}
	if NewTaskFromMap(map[string]interface{}{"tarstream_input_spec": ""}).TarStreamInputSpec != nil {
		t.Fatal("empty spec parsed")
	}

	// Form of the API: the specfiles are YAML/JSON text.
	var form Task
	if err := binding.BindValues(&form, url.Values{
		"tarstream_input_spec":  {text},
		"tarstream_output_spec": {"ignore_files: [/a]"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if form.TarStreamInputSpec == nil || form.TarStreamOutputSpec == nil ||
		form.TarStreamOutputSpec.IgnoreFiles[0] != "/a" {
		t.Fatalf("specs not bound %+v %+v", form.TarStreamInputSpec, form.TarStreamOutputSpec)
	}
	var empty Task
	if err := binding.BindValues(&empty, url.Values{"tarstream_input_spec": {""}}, nil); err != nil ||
		empty.TarStreamInputSpec != nil {
		t.Fatalf("empty spec bound %+v %v", empty.TarStreamInputSpec, err)
	}
	if err := binding.BindValues(&form, url.Values{"tarstream_input_spec": {"ignore_regexes: ['(']"}}, nil); err == nil {
		t.Fatal("expected an error for an invalid spec")
	}

	// A specfile is an alternative to the regex filters.
	conflict := task
	conflict.NamespaceFilters = []string{"x"}
	if err := conflict.CheckTarStreamSpecs(); err == nil {
		t.Fatal("expected an error with tarstream_input_spec and namespace_filters")
	}
	conflict = task
	conflict.ArtefactPushFilters = []string{"x"}
	if err := conflict.CheckTarStreamSpecs(); err == nil {
		t.Fatal("expected an error with tarstream_output_spec and artefact_push_filters")
	}

	// JSON of the task (agent): the spec is an object.
	data, _ := json.Marshal(back)
	fetched := NewTaskFromJson(data)
	if fetched.TarStreamInputSpec == nil || fetched.TarStreamInputSpec.RenamePath[0].Source != "/amd64/" {
		t.Fatalf("spec lost in the JSON %s", data)
	}

	// Secrets: JSON text in the maps and in the forms.
	task.Secrets = SecretRefs{{Name: "token", Env: "TOKEN"}}
	m = task.ToMap()
	if m["secrets"] != `[{"name":"token","env":"TOKEN"}]` {
		t.Fatalf("unexpected secrets %#v", m["secrets"])
	}
	if back := NewTaskFromMap(m); len(back.Secrets) != 1 || back.Secrets[0].Env != "TOKEN" {
		t.Fatalf("secrets lost %+v", back.Secrets)
	}
	var f2 Task
	if err := binding.BindValues(&f2, url.Values{"secrets": {m["secrets"].(string)}}, nil); err != nil ||
		len(f2.Secrets) != 1 {
		t.Fatalf("secrets not bound %+v %v", f2.Secrets, err)
	}
	if err := binding.BindValues(&f2, url.Values{"secrets": {""}}, nil); err != nil || len(f2.Secrets) != 0 {
		t.Fatalf("empty secrets bound %+v %v", f2.Secrets, err)
	}

	// Pipelines: the tasks are gob encoded.
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(map[string]Task{"t": task}); err != nil {
		t.Fatal(err)
	}
	decoded := map[string]Task{}
	if err := gob.NewDecoder(&buf).Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	if d := decoded["t"]; d.TarStreamInputSpec == nil || d.TarStreamInputSpec.RenamePath[0].Dest != "/packages/" ||
		d.TarStreamOutputSpec == nil || len(d.Secrets) != 1 {
		t.Fatalf("pipeline task lost the specs %+v", d)
	}
}
