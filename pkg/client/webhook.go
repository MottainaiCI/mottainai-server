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

func (f *Fetcher) WebHookTaskUpdate(id string, data map[string]interface{}) (event.APIResponse, error) {
	data[":id"] = id
	req := &schema.Request{
		Route:   v1.Schema.GetWebHookRoute("update_task"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) WebHookPipelineUpdate(id string, data map[string]interface{}) (event.APIResponse, error) {
	data[":id"] = id

	req := &schema.Request{
		Route:   v1.Schema.GetWebHookRoute("update_pipeline"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) WebHookDelete(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetWebHookRoute("delete"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) WebHookDeleteTask(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetWebHookRoute("delete_task"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) WebHookDeletePipeline(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetWebHookRoute("delete_pipeline"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) WebHookEdit(data map[string]interface{}) (event.APIResponse, error) {

	req := &schema.Request{
		Route:   v1.Schema.GetWebHookRoute("set_field"),
		Options: data,
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) WebHookCreate(t string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetWebHookRoute("create"),
		Options: map[string]interface{}{
			":type": t,
		},
	}

	return f.HandleAPIResponse(req)
}
