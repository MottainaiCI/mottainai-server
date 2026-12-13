/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"errors"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
)

// ACLEntry grants a permission to a subject (user, org, project).
type ACLEntry struct {
	Subject string `json:"subject"`
	ID      string `json:"id"`
	Perm    string `json:"perm"`
}

// ResourceACL is the ACL of a namespace, storage or secret.
type ResourceACL struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Resource    string     `json:"resource"`
	OrgID       string     `json:"organization_id"`
	Visibility  string     `json:"visibility"`
	Entries     []ACLEntry `json:"entries"`
	UpdatedBy   string     `json:"updated_by,omitempty"`
	UpdatedTime string     `json:"updated_time,omitempty"`
}

// ACLView is the response of the ACL show.
type ACLView struct {
	Kind       string       `json:"kind"`
	Resource   string       `json:"resource"`
	Org        string       `json:"org,omitempty"`
	ACL        *ResourceACL `json:"acl,omitempty"`
	Permission string       `json:"permission"`

	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ACLSpec is the body of the ACL set request.
type ACLSpec struct {
	Org        string     `json:"org,omitempty"`
	Visibility string     `json:"visibility,omitempty"`
	Entries    []ACLEntry `json:"entries"`
}

type aclResult struct {
	ResourceACL
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

func aclRoute(name string) schema.Route { return v1.Schema.GetOrganizationRoute(name) }

// The ACL functions use only the HttpClient interface so they work with
// every implementation.

func ACLShow(c HttpClient, kind, resource string) (*ACLView, error) {
	var v ACLView
	err := c.Handle(&schema.Request{
		Route:   aclRoute("acl_show"),
		Options: map[string]interface{}{":kind": kind, ":resource": resource},
		Target:  &v,
	})
	if err == nil && v.Error != "" {
		err = errors.New(v.Error)
	}
	return &v, err
}

func ACLSet(c HttpClient, kind, resource string, spec ACLSpec) (*ResourceACL, error) {
	if spec.Entries == nil {
		spec.Entries = []ACLEntry{}
	}
	body, err := jsonBody(spec)
	if err != nil {
		return nil, err
	}
	var r aclResult
	err = c.Handle(&schema.Request{
		Route:   aclRoute("acl_set"),
		Options: map[string]interface{}{":kind": kind, ":resource": resource},
		Body:    body,
		Target:  &r,
	})
	if err == nil && r.Error != "" {
		err = errors.New(r.Error)
	}
	return &r.ResourceACL, err
}

func ACLDelete(c HttpClient, kind, resource string) error {
	resp, err := c.HandleAPIResponse(&schema.Request{
		Route:   aclRoute("acl_delete"),
		Options: map[string]interface{}{":kind": kind, ":resource": resource},
	})
	if err == nil && resp.Error != "" {
		err = errors.New(resp.Error)
	}
	return err
}

func ACLListByOrg(c HttpClient, org string) ([]ResourceACL, error) {
	var list []ResourceACL
	err := c.Handle(&schema.Request{
		Route:   aclRoute("acl_show_all"),
		Options: map[string]interface{}{":org": org},
		Target:  &list,
	})
	return list, err
}
