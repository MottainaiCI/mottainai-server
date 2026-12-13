/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"context"
	"errors"
	"time"

	oauth "github.com/MottainaiCI/mottainai-server/pkg/oauth"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

var (
	// ErrInvalidCredentials is returned for wrong user or password
	// (the cause isn't exposed to the clients).
	ErrInvalidCredentials = errors.New("wrong username or password")
	// ErrUnknownProvider is returned for a provider not configured.
	ErrUnknownProvider = errors.New("authentication provider not available")
	// ErrNotLinked is returned when the identity isn't linked to a
	// local user and the provider doesn't create the users.
	ErrNotLinked = errors.New("the account isn't linked to a Mottainai user")
	// ErrConflict is returned when the identity is linked to another
	// user.
	ErrConflict = errors.New("the account is already linked to another user")
)

// Identity is the account verified by a provider.
type Identity struct {
	// Name of the provider (key of the identity of the user).
	Provider string `json:"provider"`
	// Id of the account on the provider (DN for LDAP, numeric id for
	// OAuth). For the local provider it's the id of the user.
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email,omitempty"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// ProviderInfo is the public description of a provider.
type ProviderInfo struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Label string `json:"label"`
	// password (user/password form) or oauth (redirect).
	Kind string `json:"kind"`
	// The provider links the account to the users without login.
	LinkOnly bool `json:"link_only,omitempty"`
}

const (
	KindPassword = "password"
	KindOAuth    = "oauth"
)

// Provider is an authentication provider.
type Provider interface {
	Info() ProviderInfo
}

// PasswordProvider verifies user and password (local database, LDAP).
type PasswordProvider interface {
	Provider
	Authenticate(ctx context.Context, username, password string) (*Identity, error)
}

// OAuthProvider authenticates the user with an OAuth flow (GitHub,
// Gitea, Forgejo).
type OAuthProvider interface {
	Provider
	// Begin returns the URL of the provider and the flow to keep in the
	// session.
	Begin(now time.Time) (string, *oauth.Flow, error)
	// Complete verifies code and state and returns the identity.
	Complete(ctx context.Context, flow *oauth.Flow, code, state string, now time.Time) (*Identity, error)
}

// UserStore is the subset of the database driver used by the providers.
type UserStore interface {
	SignIn(name, password string) (user.User, error)
	GetUser(id string) (user.User, error)
	GetUserByName(name string) (user.User, error)
	GetUserByEmail(email string) (user.User, error)
	GetUserByIdentity(identityType, id string) (user.User, error)
	InsertUser(u *user.User) (string, error)
	UpdateUser(id string, t map[string]interface{}) error
}
