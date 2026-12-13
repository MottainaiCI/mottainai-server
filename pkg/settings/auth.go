/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"fmt"
	"regexp"
)

// Types of the authentication providers.
const (
	AuthProviderLocal   = "local"
	AuthProviderLDAP    = "ldap"
	AuthProviderGitHub  = "github"
	AuthProviderGitea   = "gitea"
	AuthProviderForgejo = "forgejo"
)

// AuthConfig defines how the users are authenticated. Every provider
// verifies the credentials (user/password or OAuth) and returns an
// identity that is mapped to a local user.
type AuthConfig struct {
	// Providers in order: the login with user/password without
	// provider tries the password providers (local, ldap) in order.
	// Without providers only the local authentication is enabled.
	Providers []AuthProviderConfig `mapstructure:"providers" json:"providers,omitempty" yaml:"providers,omitempty"`
}

// AuthProviderConfig is the configuration of a provider.
type AuthProviderConfig struct {
	// Unique name of the provider: it's the key of the identity linked
	// to the users (the GitHub webhooks use the identity "github").
	Name string `mapstructure:"name" json:"name" yaml:"name"`
	// local, ldap, github, gitea, forgejo
	Type string `mapstructure:"type" json:"type" yaml:"type"`
	// Label shown by the login page.
	Label    string `mapstructure:"label" json:"label,omitempty" yaml:"label,omitempty"`
	Disabled bool   `mapstructure:"disabled" json:"disabled,omitempty" yaml:"disabled,omitempty"`
	// The provider is used only to link the account to an existing user
	// (e.g. GitHub for the webhooks) and not for the login.
	LinkOnly bool `mapstructure:"link_only" json:"link_only,omitempty" yaml:"link_only,omitempty"`
	// Create the local user at the first login (ldap and OAuth).
	AutoCreate bool `mapstructure:"auto_create" json:"auto_create,omitempty" yaml:"auto_create,omitempty"`
	// At the first login link the identity to the local user with the
	// same email (only with providers that verify the emails).
	LinkByEmail bool `mapstructure:"link_by_email" json:"link_by_email,omitempty" yaml:"link_by_email,omitempty"`

	LDAP  LDAPConfig  `mapstructure:"ldap" json:"ldap,omitempty" yaml:"ldap,omitempty"`
	OAuth OAuthConfig `mapstructure:"oauth" json:"oauth,omitempty" yaml:"oauth,omitempty"`
}

// LDAPConfig is the configuration of the LDAP provider: the user is
// searched with the service account (bind_dn) and then the password is
// verified with a bind as the user.
type LDAPConfig struct {
	// ldap://host:389 or ldaps://host:636
	URL                string `mapstructure:"url" json:"url" yaml:"url"`
	StartTLS           bool   `mapstructure:"start_tls" json:"start_tls,omitempty" yaml:"start_tls,omitempty"`
	InsecureSkipVerify bool   `mapstructure:"insecure_skip_verify" json:"insecure_skip_verify,omitempty" yaml:"insecure_skip_verify,omitempty"`
	CACertFile         string `mapstructure:"ca_cert_file" json:"ca_cert_file,omitempty" yaml:"ca_cert_file,omitempty"`
	// Service account used to search the users (empty: anonymous).
	BindDN       string `mapstructure:"bind_dn" json:"bind_dn,omitempty" yaml:"bind_dn,omitempty"`
	BindPassword string `mapstructure:"bind_password" json:"bind_password,omitempty" yaml:"bind_password,omitempty"`
	BaseDN       string `mapstructure:"base_dn" json:"base_dn" yaml:"base_dn"`
	// Filter of the users: %s is replaced with the escaped username.
	// Default (uid=%s).
	UserFilter   string `mapstructure:"user_filter" json:"user_filter,omitempty" yaml:"user_filter,omitempty"`
	AttrUsername string `mapstructure:"attr_username" json:"attr_username,omitempty" yaml:"attr_username,omitempty"`
	AttrEmail    string `mapstructure:"attr_email" json:"attr_email,omitempty" yaml:"attr_email,omitempty"`
	AttrName     string `mapstructure:"attr_name" json:"attr_name,omitempty" yaml:"attr_name,omitempty"`
	TimeoutSec   int    `mapstructure:"timeout_sec" json:"timeout_sec,omitempty" yaml:"timeout_sec,omitempty"`
}

// OAuthConfig is the configuration of the OAuth providers (GitHub,
// Gitea, Forgejo). The flow is an Authorization Code flow with PKCE.
type OAuthConfig struct {
	ClientID     string `mapstructure:"client_id" json:"client_id" yaml:"client_id"`
	ClientSecret string `mapstructure:"client_secret" json:"client_secret,omitempty" yaml:"client_secret,omitempty"`
	// Callback registered on the provider: the server route
	// <app>/api/v1/auth/oauth/<name>/callback or a page of the
	// dashboard that forwards code and state to it.
	CallbackURL string `mapstructure:"callback_url" json:"callback_url" yaml:"callback_url"`
	// Web URL of the provider (default https://github.com for GitHub;
	// mandatory for Gitea/Forgejo, e.g. https://codeberg.org).
	URL string `mapstructure:"url" json:"url,omitempty" yaml:"url,omitempty"`
	// API URL (default https://api.github.com/ for GitHub, <url>/api/v1/
	// for Gitea/Forgejo).
	APIURL string   `mapstructure:"api_url" json:"api_url,omitempty" yaml:"api_url,omitempty"`
	Scopes []string `mapstructure:"scopes" json:"scopes,omitempty" yaml:"scopes,omitempty"`
}

var providerNameRegex = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// Validate checks the configuration of the provider.
func (p *AuthProviderConfig) Validate() error {
	if !providerNameRegex.MatchString(p.Name) {
		return fmt.Errorf("invalid name %q of the authentication provider", p.Name)
	}
	switch p.Type {
	case AuthProviderLocal:
	case AuthProviderLDAP:
		if p.LDAP.URL == "" || p.LDAP.BaseDN == "" {
			return fmt.Errorf("auth provider %s: ldap.url and ldap.base_dn are mandatory", p.Name)
		}
	case AuthProviderGitHub, AuthProviderGitea, AuthProviderForgejo:
		if p.OAuth.ClientID == "" || p.OAuth.ClientSecret == "" || p.OAuth.CallbackURL == "" {
			return fmt.Errorf("auth provider %s: oauth.client_id, oauth.client_secret and oauth.callback_url are mandatory", p.Name)
		}
		if p.Type != AuthProviderGitHub && p.OAuth.URL == "" {
			return fmt.Errorf("auth provider %s: oauth.url is mandatory", p.Name)
		}
	default:
		return fmt.Errorf("auth provider %s: invalid type %q (local, ldap, github, gitea, forgejo)", p.Name, p.Type)
	}
	return nil
}

// GetProviders returns the providers enabled (local when none is
// configured).
func (a *AuthConfig) GetProviders() []AuthProviderConfig {
	ans := []AuthProviderConfig{}
	for _, p := range a.Providers {
		if !p.Disabled {
			ans = append(ans, p)
		}
	}
	if len(a.Providers) == 0 {
		ans = append(ans, AuthProviderConfig{Name: AuthProviderLocal, Type: AuthProviderLocal})
	}
	return ans
}

func (c *Config) GetAuth() *AuthConfig { return &c.Auth }

// redacted returns a copy without the secrets.
func (a AuthConfig) redacted() AuthConfig {
	ans := AuthConfig{Providers: make([]AuthProviderConfig, len(a.Providers))}
	for i, p := range a.Providers {
		if p.LDAP.BindPassword != "" {
			p.LDAP.BindPassword = redactedSecret
		}
		if p.OAuth.ClientSecret != "" {
			p.OAuth.ClientSecret = redactedSecret
		}
		ans.Providers[i] = p
	}
	return ans
}
