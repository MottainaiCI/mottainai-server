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

func (f *Fetcher) SettingCreate(data map[string]interface{}) (event.APIResponse, error) {

	req := &schema.Request{
		Route:   v1.Schema.GetSettingRoute("create"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) SettingRemove(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetSettingRoute("remove"),
		Options: map[string]interface{}{
			":key": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) SettingUpdate(data map[string]interface{}) (event.APIResponse, error) {

	req := &schema.Request{
		Route:   v1.Schema.GetSettingRoute("update"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}
