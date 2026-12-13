/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package githubapp is the SCM provider (see pkg/integration) of the
// GitHub Apps: Mottainai acts as GitHub App of an organization.
//
// It's distinct from the GitHub OAuth provider of auth.providers, used
// only for the login and to link the GitHub identity to the users. A
// GitHub App belongs to a Mottainai organization (an organization could
// have more apps, e.g. github.com and a GitHub Enterprise): it has its
// own webhook, setup and callback URLs and its credentials (private
// key, client secret, webhook secret) are encrypted at rest with
// storage.encryption_key.
//
// The installations of the app are linked to the organization by a
// manager from the dashboard (setup URL of the app): the server checks
// with the OAuth code of the installation that the user can access the
// installation and stores the user that manages it. The repositories of
// the installation generate tasks only when they are mapped to a project
// of the organization; the results are reported as GitHub Check Runs
// with installation tokens.
package githubapp

import (
	"strings"

	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
)

const (
	// Collections
	AppsColl          = "GitHubApps"
	InstallationsColl = "GitHubAppInstallations"

	// DefaultWebURL and DefaultAPIURL are the URLs of github.com.
	DefaultWebURL = "https://github.com"
	DefaultAPIURL = "https://api.github.com/"

	// Status of an app.
	StatusPending = "pending" // manifest flow started
	StatusActive  = "active"
)

// App is a GitHub App of an organization.
type App struct {
	ID     string `json:"id"`
	OrgID  string `json:"organization_id"`
	Name   string `json:"name"`
	Status string `json:"status"`

	// Web and API URL of GitHub (github.com or GitHub Enterprise).
	WebURL string `json:"web_url"`
	APIURL string `json:"api_url"`
	// IdentityProvider is the name of the auth provider (OAuth) of the
	// same GitHub: the authors of the events are resolved with the
	// identities linked to it.
	IdentityProvider string `json:"identity_provider"`

	// Data of the app on GitHub.
	AppID   int64  `json:"app_id,omitempty"`
	Slug    string `json:"slug,omitempty"`
	Owner   string `json:"owner,omitempty"`
	HTMLURL string `json:"html_url,omitempty"`
	// ClientID is public.
	ClientID string `json:"client_id,omitempty"`

	// Encrypted credentials (base64 of the sealed values).
	ClientSecretEnc  string `json:"client_secret_enc,omitempty"`
	PrivateKeyEnc    string `json:"private_key_enc,omitempty"`
	WebhookSecretEnc string `json:"webhook_secret_enc,omitempty"`

	// User that created the app and the times.
	CreatedBy   string `json:"created_by"`
	CreatedTime string `json:"created_time"`
	UpdatedTime string `json:"updated_time,omitempty"`
}

// APIBase returns the API URL with the final slash.
func (a *App) APIBase() string {
	u := a.APIURL
	if u == "" {
		u = DefaultAPIURL
	}
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u
}

// WebBase returns the web URL without the final slash.
func (a *App) WebBase() string {
	u := a.WebURL
	if u == "" {
		u = DefaultWebURL
	}
	return strings.TrimSuffix(u, "/")
}

// RepoMapping maps a repository of an installation to a project.
type RepoMapping = integration.RepoMapping

// Installation is an installation of an app linked to the organization.
type Installation struct {
	// ID is <app id>-<installation id>.
	ID             string `json:"id"`
	AppID          string `json:"app_id"`
	OrgID          string `json:"organization_id"`
	InstallationID int64  `json:"installation_id"`

	// GitHub account (user or organization) of the installation.
	Account     string `json:"account"`
	AccountType string `json:"account_type"`
	// all or selected
	RepositorySelection string `json:"repository_selection,omitempty"`
	Suspended           bool   `json:"suspended,omitempty"`

	// LinkedBy is the Mottainai user that linked (and manages) the
	// installation, GitHubLogin its GitHub account. Verified is true
	// when the access of the user to the installation was verified
	// with the OAuth code of the installation.
	LinkedBy    string `json:"linked_by,omitempty"`
	GitHubLogin string `json:"github_login,omitempty"`
	Verified    bool   `json:"verified"`

	Repositories []RepoMapping `json:"repositories"`

	CreatedTime string `json:"created_time"`
	UpdatedTime string `json:"updated_time,omitempty"`
}

// Linked returns true if a manager linked the installation.
func (i *Installation) Linked() bool { return i.LinkedBy != "" }

// Mapping returns the mapping of a repository (nil if not mapped).
func (i *Installation) Mapping(fullName string) *RepoMapping {
	return integration.FindMapping(i.Repositories, fullName)
}

func installationDocID(appID string, installationID int64) string {
	return appID + "-" + itoa(installationID)
}
