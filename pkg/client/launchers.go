/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/url"
	"strconv"
)

// LauncherView is a launcher returned by the API (definition and ACL
// only for its admins).
type LauncherView struct {
	ID           string                   `json:"id"`
	Name         string                   `json:"name"`
	Description  string                   `json:"description,omitempty"`
	Organization string                   `json:"organization"`
	Project      string                   `json:"project"`
	OwnerID      string                   `json:"owner_id"`
	Owner        string                   `json:"owner,omitempty"`
	Type         string                   `json:"type"`
	Permission   string                   `json:"permission"`
	Visibility   string                   `json:"visibility"`
	Disabled     bool                     `json:"disabled,omitempty"`
	Entries      []map[string]interface{} `json:"entries,omitempty"`
	Task         map[string]interface{}   `json:"task,omitempty"`
	Pipeline     map[string]interface{}   `json:"pipeline,omitempty"`
	LastRun      *LauncherRun             `json:"last_run,omitempty"`
	CreatedTime  string                   `json:"created_time"`
	UpdatedTime  string                   `json:"updated_time,omitempty"`
}

// LauncherRun is an execution of a launcher.
type LauncherRun struct {
	ID         string `json:"id"`
	Launcher   string `json:"launcher"`
	By         string `json:"by"`
	ByName     string `json:"by_name,omitempty"`
	Owner      string `json:"owner_id"`
	Type       string `json:"type"`
	TaskID     string `json:"task_id,omitempty"`
	PipelineID string `json:"pipeline_id,omitempty"`
	Time       string `json:"time"`
	Error      string `json:"error,omitempty"`
}

// launcherOpts escapes the name (any string) in the path.
func launcherOpts(org, name string) map[string]interface{} {
	return map[string]interface{}{":org": org, ":name": url.PathEscape(name)}
}

// LauncherList returns the launchers of the organization visible by the
// user.
func LauncherList(c HttpClient, org string) ([]LauncherView, error) {
	var ans []LauncherView
	err := orgCall(c, "launcher_show_all", orgOpts(org), nil, &ans)
	return ans, err
}

// LauncherShow returns a launcher.
func LauncherShow(c HttpClient, org, name string) (*LauncherView, error) {
	var ans LauncherView
	if err := orgCall(c, "launcher_show", launcherOpts(org, name), nil, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// LauncherCreate defines a launcher (spec: name, project, type
// task|pipeline with the task or the pipeline, description, visibility,
// entries).
func LauncherCreate(c HttpClient, org string, spec map[string]interface{}) (*LauncherView, error) {
	var ans LauncherView
	if err := orgCall(c, "launcher_create", orgOpts(org), spec, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// LauncherUpdate changes a launcher (spec "owner": transfer of the
// launcher, only the owner).
func LauncherUpdate(c HttpClient, org, name string, spec map[string]interface{}) (*LauncherView, error) {
	opts := launcherOpts(org, name)
	var ans LauncherView
	if err := orgCall(c, "launcher_update", opts, spec, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// LauncherDelete removes a launcher.
func LauncherDelete(c HttpClient, org, name string) error {
	return orgCall(c, "launcher_delete", launcherOpts(org, name), nil, nil)
}

// LauncherRunNow starts a launcher.
func LauncherRunNow(c HttpClient, org, name string) (*LauncherRun, error) {
	var ans LauncherRun
	if err := orgCall(c, "launcher_run", launcherOpts(org, name), nil, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// LauncherRuns returns the runs of a launcher, newest first.
func LauncherRuns(c HttpClient, org, name string, limit int) ([]LauncherRun, error) {
	opts := launcherOpts(org, name)
	if limit > 0 {
		opts["limit"] = strconv.Itoa(limit)
	}
	var ans []LauncherRun
	err := orgCall(c, "launcher_runs", opts, nil, &ans)
	return ans, err
}
