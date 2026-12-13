/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package gitea is the SCM provider (see pkg/integration) of Gitea and
// Forgejo (same API and payloads): an integration is an instance (base
// URL) with an access token of a user/bot created by a manager of the
// organization (see pkg/integration/scmtoken for the common flow).
//
//   - Connections: the user of the token and its organizations
//     (GET /api/v1/user, /api/v1/user/orgs).
//   - Repositories: GET /api/v1/orgs/{org}/repos or /api/v1/user/repos
//     (repositories owned by the user).
//   - Mapping: POST/DELETE /api/v1/repos/{owner}/{repo}/hooks (type gitea
//     or forgejo, events push, create, pull_request, secret of the
//     integration).
//   - Events: signed with HMAC-SHA256 (X-Gitea-Signature or
//     X-Forgejo-Signature).
//   - Statuses: POST /api/v1/repos/{owner}/{repo}/statuses/{sha}.
//
// The token requires the scopes read:user, read:organization and
// write:repository (webhooks and statuses need the admin permission on
// the repositories).
package gitea

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	scmtoken "github.com/MottainaiCI/mottainai-server/pkg/integration/scmtoken"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

const (
	// Types of the providers in the API.
	GiteaType   = "gitea"
	ForgejoType = "forgejo"

	pageSize = 50
)

// Provider is the Gitea/Forgejo provider: it inherits the common
// functions of scmtoken.BaseProvider and implements the hooks of the
// Gitea API.
type Provider struct {
	*scmtoken.BaseProvider
	// forge.Gitea or forge.Forgejo.
	kind  string
	label string
}

var (
	_ scmtoken.Platform       = (*Provider)(nil)
	_ integration.SCMProvider = (*Provider)(nil)
)

func newProvider(kind, label string) *Provider { return &Provider{kind: kind, label: label} }

// NewProvider returns the Gitea provider.
func NewProvider(store integration.Store, cfg *setting.Config) *Provider {
	p := newProvider(forge.Gitea, "Gitea")
	p.BaseProvider = scmtoken.NewBaseProvider(p, store, cfg)
	return p
}

// NewForgejoProvider returns the Forgejo provider.
func NewForgejoProvider(store integration.Store, cfg *setting.Config) *Provider {
	p := newProvider(forge.Forgejo, "Forgejo")
	p.BaseProvider = scmtoken.NewBaseProvider(p, store, cfg)
	return p
}

func (p *Provider) Type() string  { return p.kind }
func (p *Provider) Label() string { return p.label }

func (p *Provider) APIPath() string { return "/api/v1" }

// DefaultURL: the URL of the instance is mandatory.
func (p *Provider) DefaultURL() string { return "" }

// DefaultCloneUsername: Gitea accepts the token as password of the user
// of the token.
func (p *Provider) DefaultCloneUsername(login string) string {
	if login == "" {
		return "oauth2"
	}
	return login
}

func (p *Provider) SetAuth(r *http.Request, token string) {
	r.Header.Set("Authorization", "token "+token)
}

func (p *Provider) TokenSettingsURL(base string) string {
	return base + "/user/settings/applications"
}

type apiUser struct {
	ID       int64  `json:"id"`
	Login    string `json:"login"`
	UserName string `json:"username"`
}

func (u *apiUser) name() string {
	if u.Login != "" {
		return u.Login
	}
	return u.UserName
}

func (p *Provider) CurrentUser(ctx context.Context, c *scmtoken.Client) (string, error) {
	var u apiUser
	if _, err := c.Do(ctx, http.MethodGet, "/user", nil, nil, &u); err != nil {
		return "", err
	}
	return u.name(), nil
}

type apiOrg struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	UserName string `json:"username"`
}

// Namespaces returns the user of the token and its organizations (the
// id of the connection is the name).
func (p *Provider) ListNamespaces(ctx context.Context, c *scmtoken.Client, login string) ([]scmtoken.Namespace, error) {
	ans := []scmtoken.Namespace{}
	if login != "" {
		ans = append(ans, scmtoken.Namespace{ID: login, Name: login, Kind: "user"})
	}
	orgs, err := scmtoken.List[apiOrg](ctx, c, "/user/orgs", nil, "limit", pageSize)
	if err != nil {
		return nil, err
	}
	for _, o := range orgs {
		name := o.UserName
		if name == "" {
			name = o.Name
		}
		ans = append(ans, scmtoken.Namespace{ID: name, Name: name, Kind: "organization"})
	}
	return ans, nil
}

type apiRepo struct {
	ID       int64   `json:"id"`
	FullName string  `json:"full_name"`
	Owner    apiUser `json:"owner"`
}

func (p *Provider) ListRepositories(ctx context.Context, c *scmtoken.Client, ns *scmtoken.Namespace, login string) ([]scmtoken.Repo, error) {
	path := "/orgs/" + url.PathEscape(ns.ID) + "/repos"
	if ns.Kind == "user" {
		path = "/user/repos"
	}
	l, err := scmtoken.List[apiRepo](ctx, c, path, nil, "limit", pageSize)
	if err != nil {
		return nil, err
	}
	ans := []scmtoken.Repo{}
	for _, r := range l {
		// /user/repos contains also the repositories of the
		// organizations and of the collaborations.
		if ns.Kind == "user" && !strings.EqualFold(r.Owner.name(), ns.ID) {
			continue
		}
		ans = append(ans, scmtoken.Repo{ID: strconv.FormatInt(r.ID, 10), FullName: r.FullName})
	}
	return ans, nil
}

func repoPath(fullName string) string {
	parts := strings.SplitN(fullName, "/", 2)
	if len(parts) != 2 {
		return "/repos/" + url.PathEscape(fullName)
	}
	return "/repos/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1])
}

// hookEvents are the events of the webhooks (the parser processes push,
// create of tags and the pull requests).
var hookEvents = []string{"push", "create", "pull_request", "pull_request_sync"}

func (p *Provider) CreateHook(ctx context.Context, c *scmtoken.Client, repo *scmtoken.Repo, hookURL, secret string) (int64, error) {
	body := map[string]interface{}{
		"type":   p.kind,
		"active": true,
		"events": hookEvents,
		"config": map[string]string{
			"url":          hookURL,
			"content_type": "json",
			"secret":       secret,
		},
		"branch_filter": "*",
	}
	var ans struct {
		ID int64 `json:"id"`
	}
	if _, err := c.Do(ctx, http.MethodPost, repoPath(repo.FullName)+"/hooks", nil, body, &ans); err != nil {
		return 0, err
	}
	return ans.ID, nil
}

func (p *Provider) DeleteHook(ctx context.Context, c *scmtoken.Client, repo *scmtoken.Repo, hookID int64) error {
	_, err := c.Do(ctx, http.MethodDelete, repoPath(repo.FullName)+"/hooks/"+strconv.FormatInt(hookID, 10), nil, nil, nil)
	if scmtoken.IsStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

// ValidSignature checks the HMAC-SHA256 (hex) of the payload.
func ValidSignature(secret string, body []byte, sig string) bool {
	if secret == "" || sig == "" {
		return false
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(sig, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(raw, mac.Sum(nil))
}

// VerifySignature accepts the Forgejo and the Gitea headers (Forgejo
// sends both, newer releases could drop the Gitea one).
func (p *Provider) VerifySignature(secret string, h http.Header, body []byte) bool {
	sig := h.Get("X-Forgejo-Signature")
	if sig == "" {
		sig = h.Get("X-Gitea-Signature")
	}
	return ValidSignature(secret, body, sig)
}

func (p *Provider) ParseEvent(h http.Header, body []byte) (*scmtoken.WebhookEvent, error) {
	var ev struct {
		Repository struct {
			ID       int64  `json:"id"`
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(body, &ev); err != nil || ev.Repository.FullName == "" {
		return nil, integration.Wrap(integration.ErrInvalid, "invalid payload")
	}
	return &scmtoken.WebhookEvent{Repo: ev.Repository.FullName, RepoID: strconv.FormatInt(ev.Repository.ID, 10)}, nil
}

func (p *Provider) Parser() (forge.Forge, error) {
	if p.kind == forge.Forgejo {
		return forge.NewForgejoForge(&forge.GiteaConfig{})
	}
	return forge.NewGiteaForge(&forge.GiteaConfig{})
}

// Reporter returns the forge of the webhooks configured with the token:
// it sets the commit statuses.
func (p *Provider) Reporter(baseURL, token, statusContext string) (forge.Forge, error) {
	cfg := &forge.GiteaConfig{URL: baseURL, Token: token, StatusContext: statusContext}
	if p.kind == forge.Forgejo {
		return forge.NewForgejoForge(cfg)
	}
	return forge.NewGiteaForge(cfg)
}
