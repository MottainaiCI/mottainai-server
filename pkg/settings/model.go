/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"encoding/json"
	"reflect"
)

type Setting struct {
	ID    string `json:"id" form:"id"`
	Key   string `json:"key" form:"key"`
	Value string `json:"value" form:"value"`
}

func (s *Setting) IsEnabled() bool {

	if s.Value == "yes" || s.Value == "true" {
		return true
	}
	return false

}
func (s *Setting) IsDisabled() bool {
	return !s.IsEnabled()
}

func (s *Setting) Clear() {
	s.Key = ""
	s.Value = ""
	s.ID = ""
}

// TODO: Port NewUserFromMap Task to same or make it common func
func NewSettingFromMap(t map[string]interface{}) Setting {
	u := &Setting{}
	val := reflect.ValueOf(u).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag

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
	}
	return *u
}

func NewSettingFromJson(data []byte) Setting {
	var t Setting
	json.Unmarshal(data, &t)
	return t
}

func (t *Setting) ToMap() map[string]interface{} {

	ts := make(map[string]interface{})
	val := reflect.ValueOf(t).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)

		tag := typeField.Tag

		ts[tag.Get("form")] = valueField.Interface()
	}
	return ts
}
