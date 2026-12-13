/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scmtoken

import (
	"context"
	"net/http"

	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// Namespace is a user, organization or group accessible by the token.
type Namespace struct {
	// ID is the id of the connection in the API (URL safe).
	ID   string
	Name string
	// Kind: user, organization, group.
	Kind string
}

// Repo is a repository accessible by the token.
type Repo struct {
	ID       string
	FullName string
}

// WebhookEvent are the fields of an event used to route it.
type WebhookEvent struct {
	Repo   string
	RepoID string
}

// Platform are the platform specific hooks implemented by the providers
// that embed BaseProvider. The names don't clash with the methods of
// BaseProvider (e.g. ListRepositories vs Repositories of SCMProvider).
type Platform interface {
	// Type and Label of the provider (e.g. gitea, Gitea).
	Type() string
	Label() string
	// APIPath is the path of the API relative to the base URL (e.g.
	// /api/v1).
	APIPath() string
	// DefaultURL is the URL used when the spec doesn't have one (empty:
	// the URL is mandatory).
	DefaultURL() string
	// DefaultCloneUsername is the username of the clone with the token
	// (login: user of the token).
	DefaultCloneUsername(login string) string
	// SetAuth sets the authentication of the API requests.
	SetAuth(r *http.Request, token string)
	// TokenSettingsURL is the page of the platform where the access of
	// the token is managed (Connect).
	TokenSettingsURL(base string) string

	// CurrentUser returns the login of the user of the token.
	CurrentUser(ctx context.Context, c *Client) (string, error)
	// ListNamespaces returns the namespaces accessible by the token.
	ListNamespaces(ctx context.Context, c *Client, login string) ([]Namespace, error)
	// ListRepositories returns the repositories of a namespace.
	ListRepositories(ctx context.Context, c *Client, ns *Namespace, login string) ([]Repo, error)
	// CreateHook creates the webhook of a repository.
	CreateHook(ctx context.Context, c *Client, repo *Repo, hookURL, secret string) (int64, error)
	// DeleteHook removes a webhook (a missing hook isn't an error).
	DeleteHook(ctx context.Context, c *Client, repo *Repo, hookID int64) error

	// VerifySignature checks the signature/token of an event.
	VerifySignature(secret string, h http.Header, body []byte) bool
	// ParseEvent returns the routing fields of an event.
	ParseEvent(h http.Header, body []byte) (*WebhookEvent, error)
	// Parser parses the events (same parser of the webhooks).
	Parser() (forge.Forge, error)
	// Reporter reports the commit statuses with the token.
	Reporter(baseURL, token, statusContext string) (forge.Forge, error)
}
