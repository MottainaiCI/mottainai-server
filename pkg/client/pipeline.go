/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"encoding/json"
	"reflect"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
)

func (f *Fetcher) PipelineDelete(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetTaskRoute("pipeline_delete"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) PipelineCreate(taskdata map[string]interface{}) (event.APIResponse, error) {
	// The DAG is sent as JSON (the forms don't support the maps).
	if dag, ok := taskdata["dag"]; ok {
		if _, isString := dag.(string); !isString {
			if dag == nil || reflect.ValueOf(dag).Len() == 0 {
				delete(taskdata, "dag")
			} else {
				data, err := json.Marshal(dag)
				if err != nil {
					return event.APIResponse{}, err
				}
				taskdata["dag"] = string(data)
			}
		}
	}
	req := &schema.Request{
		Route:   v1.Schema.GetTaskRoute("create_pipeline"),
		Options: taskdata,
	}

	return f.HandleAPIResponse(req)
}
