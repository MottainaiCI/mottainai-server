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

func (f *Fetcher) PlanDelete(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetTaskRoute("plan_delete"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) PlanCreate(taskdata map[string]interface{}) (event.APIResponse, error) {
	req := &schema.Request{
		Route:   v1.Schema.GetTaskRoute("create_plan"),
		Options: taskdata,
	}

	return f.HandleAPIResponse(req)
}
