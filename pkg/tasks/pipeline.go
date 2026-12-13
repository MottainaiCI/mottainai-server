/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"encoding/json"
	"reflect"
	"time"

	"gopkg.in/yaml.v3"

	"io/ioutil"
)

type Pipeline struct {
	ID string `json:"ID" yaml:"ID,omitempty" form:"ID"` // ARMv7l overflows :(

	Chain []string `json:"chain,omitempty" yaml:"chain,omitempty" form:"chain"`
	Chord []string `json:"chord,omitempty" yaml:"chord,omitempty" form:"chord"`
	Group []string `json:"group,omitempty" yaml:"group,omitempty" form:"group"`
	// Dag: dependencies of the tasks (task -> tasks that must end with
	// success before it). Alternative to chain/group/chord.
	Dag   map[string][]string `json:"dag,omitempty" yaml:"dag,omitempty" form:"dag"`
	Tasks map[string]Task     `json:"tasks" yaml:"tasks,omitempty" form:"tasks"`

	Queue string `json:"queue" yaml:"queue,omitempty" form:"queue,omitempty"`

	Owner string `json:"pipeline_owner_id" yaml:"pipeline_owner_id,omitempty" form:"pipeline_owner_id"`
	// Project of the pipeline (and of its tasks). On creation it could be
	// also "<org>/<project>".
	ProjectID   string `json:"project_id,omitempty" yaml:"project_id,omitempty" form:"project_id"`
	Name        string `json:"pipeline_name" yaml:"pipeline_name,omitempty" form:"pipeline_name"`
	CreatedTime string `json:"created_time" yaml:"created_time,omitempty" form:"created_time"`
	StartTime   string `json:"start_time,omitempty" yaml:"start_time,omitempty" form:"start_time"`
	EndTime     string `json:"end_time,omitempty" yaml:"end_time,omitempty" form:"end_time"`
	UpdateTime  string `json:"update_time" yaml:"update_time,omitempty" form:"update_time"`
	Concurrency string `json:"concurrency" yaml:"concurrency,omitempty" form:"concurrency"`
}

func PipelineFromJsonFile(file string) (*Pipeline, error) {
	var t *Pipeline
	content, err := ioutil.ReadFile(file)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(content, &t); err != nil {
		return t, err
	}
	return t, nil
}

func PipelineFromYamlFile(file string) (*Pipeline, error) {
	var t *Pipeline
	content, err := ioutil.ReadFile(file)
	if err != nil {
		return t, err
	}
	if err := yaml.Unmarshal(content, &t); err != nil {
		return t, err
	}
	return t, nil
}

func (t *Pipeline) Reset() {

	t.CreatedTime = time.Now().UTC().Format("20060102150405")
	t.EndTime = ""
	t.StartTime = ""
}

type PipelineForm struct {
	*Pipeline
	Tasks string
	// DAG of the pipeline encoded in JSON (the forms don't support the
	// maps).
	DagJSON string `form:"dag"`
}

func (p *Pipeline) IsTaskUsed(taskName string) bool {
	if p.IsDag() {
		for t, deps := range p.Dag {
			if t == taskName {
				return true
			}
			for _, d := range deps {
				if d == taskName {
					return true
				}
			}
		}
		return false
	}
	if len(p.Chain) > 0 {
		for _, t := range p.Chain {
			if taskName == t {
				return true
			}
		}
	}

	if len(p.Chord) > 0 {
		for _, t := range p.Chord {
			if taskName == t {
				return true
			}
		}
	}

	if len(p.Group) > 0 {
		for _, t := range p.Group {
			if taskName == t {
				return true
			}
		}
	}

	return false
}

func (t *Pipeline) ToMap(serialize bool) map[string]interface{} {

	ts := make(map[string]interface{})
	val := reflect.ValueOf(t).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag

		// XXX: Otherwise gob is confused
		//fmt.Println(valueField.Type(), reflect.ValueOf(t.Tasks).Kind())
		if valueField.Kind() == reflect.ValueOf(t.Tasks).Kind() && serialize {
			m := make(map[string]interface{})
			elem, _ := valueField.Interface().(map[string]Task)

			for i, o := range elem {
				f := &o
				m[i] = f.ToMap()
			}

			ts[tag.Get("form")] = m
		} else {
			ts[tag.Get("form")] = valueField.Interface()
		}

		//fmt.Printf("Field Name: %s,\t Field Value: %v,\t Tag Value: %s\n", typeField.Name, valueField.Interface(), tag.Get("tag_name"))
	}
	return ts
}

// TODO: Port NewUserFromMap Task to same or make it common func
func NewPipelineFromMap(t map[string]interface{}) Pipeline {
	u := &Pipeline{}
	val := reflect.ValueOf(u).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag
		if typeField.Type.String() == "int" {
			if str, ok := t[tag.Get("form")].(int); ok {
				valueField.SetInt(int64(str))
			}
		}
		if typeField.Type.String() == "string" {
			if str, ok := t[tag.Get("form")].(string); ok {
				valueField.SetString(str)
			}
		}

		if typeField.Type.String() == "[]string" {
			if b, ok := t[tag.Get("form")].([]string); ok {
				valueField.Set(reflect.ValueOf(b))
			} else if b, ok := t[tag.Get("form")].([]interface{}); ok {
				// convert all to string before set
				var r []string
				for _, f := range b {
					r = append(r, f.(string))
				}
				valueField.Set(reflect.ValueOf(r))
			}
		}

		if typeField.Type.String() == "map[string][]string" {
			switch b := t[tag.Get("form")].(type) {
			case map[string][]string:
				valueField.Set(reflect.ValueOf(b))
			case map[string]interface{}:
				m := map[string][]string{}
				for k, v := range b {
					m[k] = []string{}
					if l, ok := v.([]interface{}); ok {
						for _, e := range l {
							if s, ok := e.(string); ok {
								m[k] = append(m[k], s)
							}
						}
					}
				}
				valueField.Set(reflect.ValueOf(m))
			}
			continue
		}

		if typeField.Type.Kind() == reflect.ValueOf(u.Tasks).Kind() {
			if b, ok := t[tag.Get("form")].(map[string]interface{}); ok {

				m := make(map[string]Task)
				for k, v := range b {
					m[k] = NewTaskFromMap(v.(map[string]interface{}))
				}

				valueField.Set(reflect.ValueOf(m))
			} else if b, ok := t[tag.Get("form")].([]interface{}); ok {
				// convert all to string before set
				var r []string
				for _, f := range b {
					r = append(r, f.(string))
				}
				valueField.Set(reflect.ValueOf(r))
			}
		}
	}
	return *u
}

func NewPipelineFromJson(data []byte) Pipeline {
	var t Pipeline
	json.Unmarshal(data, &t)
	return t
}
