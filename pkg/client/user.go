/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
)

func (f *Fetcher) UserCreate(data map[string]interface{}) (event.APIResponse, error) {

	req := &schema.Request{
		Route:   v1.Schema.GetUserRoute("create"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) UserRemove(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetUserRoute("delete"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) UserUpdate(id string, data map[string]interface{}) (event.APIResponse, error) {
	data[":id"] = id

	req := &schema.Request{
		Route:   v1.Schema.GetUserRoute("edit"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) UserSet(id, t string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetUserRoute("set_" + t),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) UserUnset(id, t string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetUserRoute("unset_" + t),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}
