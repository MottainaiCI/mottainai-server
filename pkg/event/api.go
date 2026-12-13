/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package event

import (
	"encoding/json"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
)

// APIResponse represent an API payload response
type APIResponse struct {
	ID        string `json:"id,omitempty"`
	ObjType   string `json:"type,omitempty"`
	Processed string `json:"processed,omitempty"`
	Event     string `json:"event,omitempty"`
	Error     string `json:"error,omitempty"`
	Status    string `json:"status,omitempty"`
	Data      string `json:"data,omitempty"`

	Request *schema.Request `json:"-"`
}

// DecodeAPIResponse returns an APIResponse from []byte
func DecodeAPIResponse(data []byte) (APIResponse, error) {
	var r APIResponse
	err := json.Unmarshal(data, &r)
	return r, err
}
