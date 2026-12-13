/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package oauth implements the OAuth flow of the authentication
// providers GitHub, Gitea and Forgejo.
//
// The flow is an Authorization Code flow with PKCE (S256):
//
//  1. Begin generates a random state and a PKCE verifier and returns the
//     authorization URL; the flow (state, verifier, expiry) is kept by the
//     caller in the session of the user (signed and encrypted cookie):
//     nothing is stored in the database;
//  2. the provider redirects the browser to the callback URL with code
//     and state; Complete checks the state of the flow (one-shot, constant
//     time compare, expiry), exchanges the code with the verifier and reads
//     the account of the user (<api>/user). The access token is discarded.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"golang.org/x/oauth2"
)

const (
	DefaultGitHubURL    = "https://github.com"
	DefaultGitHubAPIURL = "https://api.github.com/"

	// FlowTTL is the validity of an authorization flow.
	FlowTTL = 10 * time.Minute
)

var (
	ErrNoFlow       = errors.New("no OAuth authorization in progress")
	ErrFlowExpired  = errors.New("OAuth authorization expired")
	ErrInvalidState = errors.New("invalid OAuth state")
	ErrMissingCode  = errors.New("missing authorization code")
)

// Flow is an authorization in progress.
type Flow struct {
	State    string `json:"state"`
	Verifier string `json:"verifier"`
	// Unix time
	Expires int64 `json:"expires"`
	// The flow links the account to the signed in user (instead of a
	// login).
	Link bool `json:"link,omitempty"`
}

// Encode returns the flow as string (for the session).
func (f *Flow) Encode() string {
	data, _ := json.Marshal(f)
	return string(data)
}

// DecodeFlow parses a flow encoded by Encode.
func DecodeFlow(s string) (*Flow, error) {
	if s == "" {
		return nil, ErrNoFlow
	}
	f := &Flow{}
	if err := json.Unmarshal([]byte(s), f); err != nil || f.State == "" {
		return nil, ErrNoFlow
	}
	return f, nil
}

// Check validates code and state of the callback against the flow.
func (f *Flow) Check(code, state string, now time.Time) error {
	if f == nil || f.State == "" {
		return ErrNoFlow
	}
	if now.Unix() > f.Expires {
		return ErrFlowExpired
	}
	if subtle.ConstantTimeCompare([]byte(state), []byte(f.State)) != 1 {
		return ErrInvalidState
	}
	if code == "" {
		return ErrMissingCode
	}
	return nil
}

// Account is the account of the user on the provider.
type Account struct {
	ID        string `json:"id"`
	Login     string `json:"login"`
	Email     string `json:"email,omitempty"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// Client is the OAuth client of a provider.
type Client struct {
	config *oauth2.Config
	apiURL string
	// HTTPClient used for the token exchange and the API (tests).
	HTTPClient *http.Client
}

// NewClient creates the client of a provider (type github, gitea or
// forgejo).
func NewClient(providerType string, cfg setting.OAuthConfig) (*Client, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.CallbackURL == "" {
		return nil, errors.New("OAuth not configured: client_id, client_secret and callback_url are mandatory")
	}
	base := strings.TrimRight(cfg.URL, "/")
	api := cfg.APIURL
	scopes := cfg.Scopes

	switch providerType {
	case setting.AuthProviderGitHub:
		if base == "" {
			base = DefaultGitHubURL
		}
		if api == "" {
			api = DefaultGitHubAPIURL
		}
		if len(scopes) == 0 {
			scopes = []string{"read:user"}
		}
	case setting.AuthProviderGitea, setting.AuthProviderForgejo:
		if base == "" {
			return nil, errors.New("OAuth not configured: url is mandatory")
		}
		if api == "" {
			api = base + "/api/v1/"
		}
		if len(scopes) == 0 {
			scopes = []string{"read:user"}
		}
	default:
		return nil, fmt.Errorf("invalid OAuth provider type %s", providerType)
	}
	if !strings.HasSuffix(api, "/") {
		api += "/"
	}
	return &Client{
		config: &oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.CallbackURL,
			Scopes:       scopes,
			Endpoint: oauth2.Endpoint{
				AuthURL:   base + "/login/oauth/authorize",
				TokenURL:  base + "/login/oauth/access_token",
				AuthStyle: oauth2.AuthStyleInParams,
			},
		},
		apiURL: api,
	}, nil
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Begin starts an authorization: it returns the URL where the user must
// be redirected and the flow to keep in the session.
func (c *Client) Begin(now time.Time) (string, *Flow, error) {
	state, err := randomString(32)
	if err != nil {
		return "", nil, err
	}
	flow := &Flow{
		State:    state,
		Verifier: oauth2.GenerateVerifier(),
		Expires:  now.Add(FlowTTL).Unix(),
	}
	url := c.config.AuthCodeURL(state, oauth2.S256ChallengeOption(flow.Verifier))
	return url, flow, nil
}

// userResponse is the user of the GitHub and Gitea/Forgejo API.
type userResponse struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	FullName  string `json:"full_name"`
	AvatarURL string `json:"avatar_url"`
}

// Complete ends the authorization: it checks the flow, exchanges the
// code and returns the account.
func (c *Client) Complete(ctx context.Context, flow *Flow, code, state string, now time.Time) (*Account, error) {
	if err := flow.Check(code, state, now); err != nil {
		return nil, err
	}
	if c.HTTPClient != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, c.HTTPClient)
	}

	tok, err := c.config.Exchange(ctx, code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return nil, fmt.Errorf("token exchange failed: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL+"user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.config.Client(ctx, tok).Do(req)
	if err != nil {
		return nil, fmt.Errorf("user not available: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("user not available: status %s", resp.Status)
	}
	var u userResponse
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return nil, fmt.Errorf("invalid user: %w", err)
	}
	if u.ID == 0 {
		return nil, errors.New("user without id")
	}
	name := u.Name
	if name == "" {
		name = u.FullName
	}
	return &Account{
		ID:        strconv.FormatInt(u.ID, 10),
		Login:     u.Login,
		Email:     u.Email,
		Name:      name,
		AvatarURL: u.AvatarURL,
	}, nil
}
