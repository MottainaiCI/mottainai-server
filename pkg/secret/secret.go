/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package secret

import (
	"encoding/json"

	"reflect"
)

type Secret struct {
	ID     string `json:"id" form:"id"`
	Secret string `json:"secret" form:"secret"`
	Name   string `json:"name" form:"name"`

	OwnerId string `json:"owner_id" form:"owner_id"`
}

func NewSecret() *Secret {
	return &Secret{}
}

// TODO: Port NewSecretFromMap Task to same or make it common func
func NewSecretFromMap(t map[string]interface{}) Secret {
	u := &Secret{}
	val := reflect.ValueOf(u).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag

		if typeField.Type.Name() == "string" {
			if str, ok := t[tag.Get("form")].(string); ok {
				valueField.SetString(str)
			}
		}
		if typeField.Type.Name() == "int64" {

			if i, ok := t[tag.Get("form")].(int64); ok {
				valueField.SetInt(i)
			}
		}
		if typeField.Type.Name() == "int" {

			if i, ok := t[tag.Get("form")].(int); ok {
				valueField.SetInt(int64(i))
			}
		}
		if typeField.Type.Name() == "bool" {
			if b, ok := t[tag.Get("form")].(bool); ok {
				valueField.SetBool(b)
			}
		}
		//fmt.Printf("Field Name: %s,\t Field Value: %v,\t Tag Value: %s\n", typeField.Name, valueField.Interface(), tag.Get("tag_name"))
	}
	return *u
}

func NewSecretFromJson(data []byte) Secret {
	var t Secret
	json.Unmarshal(data, &t)
	return t
}

func (t *Secret) Clear() {
}

func (t *Secret) ToMap() map[string]interface{} {

	ts := make(map[string]interface{})
	val := reflect.ValueOf(t).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)

		tag := typeField.Tag

		ts[tag.Get("form")] = valueField.Interface()
		//fmt.Printf("Field Name: %s,\t Field Value: %v,\t Tag Value: %s\n", typeField.Name, valueField.Interface(), tag.Get("tag_name"))
	}
	return ts
}
