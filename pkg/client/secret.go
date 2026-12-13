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

func (f *Fetcher) SecretDelete(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetSecretRoute("delete"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) SecretEdit(data map[string]interface{}) (event.APIResponse, error) {

	req := &schema.Request{
		Route:   v1.Schema.GetSecretRoute("set_field"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) SecretCreate(t string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetSecretRoute("create"),
		Options: map[string]interface{}{
			":name": t,
		},
	}

	return f.HandleAPIResponse(req)
}
