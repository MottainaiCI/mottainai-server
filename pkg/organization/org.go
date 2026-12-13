/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package organization

import (
	"encoding/json"
	"reflect"
)

// Organization groups users and projects. Every organization has at
// least one manager: the user that created it is the first one.
type Organization struct {
	ID   string `json:"id" form:"id"`
	Name string `json:"name" form:"name"`

	Description string `json:"description" form:"description"`

	Projects []string `json:"projects" form:"projects"`

	// Users of the organization: they see only the projects (and the
	// tasks) where they are associated.
	Members []string `json:"members" form:"members"`
	// Managers administer the organization and all its projects.
	Managers []string `json:"managers" form:"managers"`

	// Backends of the namespaces usable by the organization (set by the
	// superadmins; empty: only the default backend) and the backend of
	// the namespaces created without backend.
	NamespaceBackends       []string `json:"namespace_backends,omitempty" form:"namespace_backends"`
	NamespaceBackendDefault string   `json:"namespace_backend_default,omitempty" form:"namespace_backend_default"`
}

func (org *Organization) AddManager(s string) {
	org.Managers = append(org.Managers, s)
}
func (org *Organization) AddMember(s string) {
	org.Members = append(org.Members, s)
}

func (org *Organization) ContainsManager(s string) bool {
	for _, m := range org.Managers {
		if s == m {
			return true
		}
	}
	return false
}

func (org *Organization) ContainsMember(s string) bool {
	for _, m := range org.Members {
		if s == m {
			return true
		}
	}
	return false
}

// TODO: Port NewUserFromMap Task to same or make it common func
func NewOrganizationFromMap(t map[string]interface{}) Organization {
	u := &Organization{}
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

func NewOrganizationFromJson(data []byte) Organization {
	var t Organization
	json.Unmarshal(data, &t)
	return t
}

func (t *Organization) Clear() {
}

func (t *Organization) ToMap() map[string]interface{} {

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
