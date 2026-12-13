/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
)

// The types are redefined from pkg/integration to avoid an import cycle.

// Integration is an integration (SCM provider) of an organization.
type Integration struct {
	ID           string                 `json:"id"`
	Provider     string                 `json:"provider"`
	Organization string                 `json:"organization"`
	Name         string                 `json:"name"`
	Status       string                 `json:"status"`
	URLs         map[string]string      `json:"urls,omitempty"`
	Connections  int                    `json:"connections"`
	Details      map[string]interface{} `json:"details,omitempty"`
	CreatedBy    string                 `json:"created_by"`
	CreatedTime  string                 `json:"created_time"`
}

// BrowserStep is a step of a browser flow.
type BrowserStep struct {
	Method string            `json:"method"`
	URL    string            `json:"url"`
	Fields map[string]string `json:"fields,omitempty"`
}

// IntegrationCreated is the result of the creation of an integration.
type IntegrationCreated struct {
	Integration *Integration `json:"integration"`
	Browser     *BrowserStep `json:"browser,omitempty"`
}

// IntegrationProvider describes a provider.
type IntegrationProvider struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

// IntegrationRepo is a repository of a connection and its project.
type IntegrationRepo struct {
	Repo      string `json:"repo"`
	Project   string `json:"project,omitempty"`
	Filter    string `json:"filter,omitempty"`
	Mapped    bool   `json:"mapped,omitempty"`
	Available bool   `json:"available,omitempty"`
}

// IntegrationConnection is a connection (e.g. installation of a GitHub
// App) linked to the organization.
type IntegrationConnection struct {
	ID            string `json:"id"`
	Account       string `json:"account"`
	AccountType   string `json:"account_type,omitempty"`
	Suspended     bool   `json:"suspended,omitempty"`
	LinkedBy      string `json:"linked_by,omitempty"`
	ExternalLogin string `json:"external_login,omitempty"`
	Verified      bool   `json:"verified"`
	Repositories  []struct {
		Repo      string `json:"repo"`
		ProjectID string `json:"project_id"`
		Filter    string `json:"filter,omitempty"`
	} `json:"repositories"`
}

func integrationOpts(org, provider, id string) map[string]interface{} {
	return map[string]interface{}{":org": org, ":provider": provider, ":id": id}
}

func connOpts(org, provider, id, conn string) map[string]interface{} {
	o := integrationOpts(org, provider, id)
	o[":conn"] = conn
	return o
}

// IntegrationProviders returns the SCM providers of the server.
func IntegrationProviders(c HttpClient) ([]IntegrationProvider, error) {
	var ans []IntegrationProvider
	err := routeCall(c, v1.Schema.GetIntegrationRoute("providers"), nil, nil, &ans)
	return ans, err
}

// IntegrationList returns the integrations of the organization.
func IntegrationList(c HttpClient, org string) ([]Integration, error) {
	var ans []Integration
	err := orgCall(c, "integration_show_all", orgOpts(org), nil, &ans)
	return ans, err
}

// IntegrationShow returns an integration.
func IntegrationShow(c HttpClient, org, provider, id string) (*Integration, error) {
	var ans Integration
	if err := orgCall(c, "integration_show", integrationOpts(org, provider, id), nil, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// IntegrationCreate creates an integration with the specification of
// the provider.
func IntegrationCreate(c HttpClient, org, provider string, spec map[string]interface{}) (*IntegrationCreated, error) {
	var ans IntegrationCreated
	if err := orgCall(c, "integration_create", map[string]interface{}{":org": org, ":provider": provider},
		spec, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// IntegrationUpdate changes an integration.
func IntegrationUpdate(c HttpClient, org, provider, id string, spec map[string]interface{}) (*Integration, error) {
	var ans Integration
	if err := orgCall(c, "integration_update", integrationOpts(org, provider, id),
		spec, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// IntegrationDelete removes an integration.
func IntegrationDelete(c HttpClient, org, provider, id string) error {
	return orgCall(c, "integration_delete", integrationOpts(org, provider, id), nil, nil)
}

// IntegrationConnect returns the browser step to link a connection.
func IntegrationConnect(c HttpClient, org, provider, id string) (*BrowserStep, error) {
	var ans BrowserStep
	if err := orgCall(c, "integration_connect", integrationOpts(org, provider, id), nil, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// IntegrationConnections returns the connections of an integration.
func IntegrationConnections(c HttpClient, org, provider, id string) ([]IntegrationConnection, error) {
	var ans []IntegrationConnection
	err := orgCall(c, "integration_connections", integrationOpts(org, provider, id), nil, &ans)
	return ans, err
}

// IntegrationRepos returns the repositories of a connection.
func IntegrationRepos(c HttpClient, org, provider, id, conn string) ([]IntegrationRepo, error) {
	var ans []IntegrationRepo
	err := orgCall(c, "integration_repos", connOpts(org, provider, id, conn), nil, &ans)
	return ans, err
}

// IntegrationSetRepos replaces the mapping of the repositories.
func IntegrationSetRepos(c HttpClient, org, provider, id, conn string, repos []IntegrationRepo) error {
	return orgCall(c, "integration_repos_set", connOpts(org, provider, id, conn),
		map[string]interface{}{"repositories": repos}, nil)
}

// IntegrationDisconnect unlinks a connection.
func IntegrationDisconnect(c HttpClient, org, provider, id, conn string) error {
	return orgCall(c, "integration_disconnect", connOpts(org, provider, id, conn), nil, nil)
}
