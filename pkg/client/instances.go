/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
)

// InstanceView is a server instance returned by the API (see
// pkg/instances; redefined here to avoid an import cycle).
type InstanceView struct {
	ID               string                 `json:"id"`
	IDFile           string                 `json:"id_file,omitempty"`
	Hostname         string                 `json:"hostname"`
	Services         []string               `json:"services"`
	Version          string                 `json:"version"`
	Commit           string                 `json:"build_commit,omitempty"`
	GoVersion        string                 `json:"go_version,omitempty"`
	PID              int                    `json:"pid"`
	URL              string                 `json:"url,omitempty"`
	Listen           string                 `json:"listen,omitempty"`
	Status           string                 `json:"status"`
	FirstStartedTime string                 `json:"first_started_time,omitempty"`
	Restarts         int                    `json:"restarts"`
	StartedTime      string                 `json:"started_time"`
	LastSeen         string                 `json:"last_seen"`
	StoppedTime      string                 `json:"stopped_time,omitempty"`
	Alive            bool                   `json:"alive"`
	Config           map[string]interface{} `json:"config,omitempty"`
}

// InstanceFilter filters the history of the server instances.
type InstanceFilter struct {
	Hostname string
	// Service exposed: api, files, webhook.
	Service string
	// running, stopped or unreachable.
	Status string
}

// InstanceList returns the server instances, newest first, without
// the configuration (superadmin).
func InstanceList(c HttpClient, f InstanceFilter) ([]InstanceView, error) {
	opts := map[string]interface{}{}
	for k, v := range map[string]string{"hostname": f.Hostname, "service": f.Service, "status": f.Status} {
		if v != "" {
			opts[k] = v
		}
	}
	var ans []InstanceView
	err := routeCall(c, v1.Schema.GetInstanceRoute("show_all"), opts, nil, &ans)
	return ans, err
}

// InstanceShow returns a server instance with its configuration.
func InstanceShow(c HttpClient, id string) (*InstanceView, error) {
	var ans InstanceView
	err := routeCall(c, v1.Schema.GetInstanceRoute("show"), map[string]interface{}{":id": id}, nil, &ans)
	if err != nil {
		return nil, err
	}
	return &ans, nil
}

// InstanceDelete removes an instance from the history.
func InstanceDelete(c HttpClient, id string) error {
	return routeCall(c, v1.Schema.GetInstanceRoute("delete"), map[string]interface{}{":id": id}, nil, nil)
}
