/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package gitlab is the SCM provider (see pkg/integration) of GitLab
// (gitlab.com or self-managed): an integration is an instance (base URL)
// with an access token (personal, group or project access token) created
// by a manager of the organization (see pkg/integration/scmtoken for the
// common flow).
//
//   - Connections: the namespaces of the token (GET /api/v4/namespaces):
//     the id of the connection is the numeric id of the namespace (the
//     full path of the subgroups contains slashes).
//   - Repositories: GET /api/v4/groups/:id/projects (with the subgroups)
//     or /api/v4/users/:username/projects.
//   - Mapping: POST/DELETE /api/v4/projects/:id/hooks (push, tag push,
//     merge request events with the secret token of the integration).
//   - Events: verified with X-Gitlab-Token.
//   - Statuses: POST /api/v4/projects/:id/statuses/:sha.
//
// The token requires the scope api (webhooks and statuses need the
// Maintainer role on the projects).
package gitlab

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	scmtoken "github.com/MottainaiCI/mottainai-server/pkg/integration/scmtoken"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

const (
	// ProviderType is the name of the provider in the API.
	ProviderType = "gitlab"

	pageSize = 100
)

// Provider is the GitLab provider: it inherits the common functions of
// scmtoken.BaseProvider and implements the hooks of the GitLab API.
type Provider struct {
	*scmtoken.BaseProvider
}

var (
	_ scmtoken.Platform       = (*Provider)(nil)
	_ integration.SCMProvider = (*Provider)(nil)
)

// NewProvider returns the GitLab provider.
func NewProvider(store integration.Store, cfg *setting.Config) *Provider {
	p := &Provider{}
	p.BaseProvider = scmtoken.NewBaseProvider(p, store, cfg)
	return p
}

func (p *Provider) Type() string       { return ProviderType }
func (p *Provider) Label() string      { return "GitLab" }
func (p *Provider) APIPath() string    { return "/api/v4" }
func (p *Provider) DefaultURL() string { return forge.DefaultGitLabURL }

// DefaultCloneUsername: GitLab accepts every username with an access
// token as password.
func (p *Provider) DefaultCloneUsername(string) string { return "oauth2" }

func (p *Provider) SetAuth(r *http.Request, token string) {
	r.Header.Set("PRIVATE-TOKEN", token)
}

func (p *Provider) TokenSettingsURL(base string) string {
	return base + "/-/user_settings/personal_access_tokens"
}

func (p *Provider) CurrentUser(ctx context.Context, c *scmtoken.Client) (string, error) {
	var u struct {
		Username string `json:"username"`
	}
	if _, err := c.Do(ctx, http.MethodGet, "/user", nil, nil, &u); err != nil {
		return "", err
	}
	return u.Username, nil
}

type apiNamespace struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	FullPath string `json:"full_path"`
}

func (p *Provider) ListNamespaces(ctx context.Context, c *scmtoken.Client, login string) ([]scmtoken.Namespace, error) {
	l, err := scmtoken.List[apiNamespace](ctx, c, "/namespaces", nil, "per_page", pageSize)
	if err != nil {
		return nil, err
	}
	ans := make([]scmtoken.Namespace, 0, len(l))
	for _, n := range l {
		ans = append(ans, scmtoken.Namespace{ID: strconv.FormatInt(n.ID, 10), Name: n.FullPath, Kind: n.Kind})
	}
	return ans, nil
}

type apiProject struct {
	ID                int64  `json:"id"`
	PathWithNamespace string `json:"path_with_namespace"`
}

func (p *Provider) ListRepositories(ctx context.Context, c *scmtoken.Client, ns *scmtoken.Namespace, login string) ([]scmtoken.Repo, error) {
	path := "/groups/" + url.PathEscape(ns.ID) + "/projects"
	q := url.Values{"include_subgroups": {"true"}, "archived": {"false"}, "order_by": {"path"}, "sort": {"asc"}}
	if ns.Kind == "user" {
		path = "/users/" + url.PathEscape(ns.Name) + "/projects"
		q.Del("include_subgroups")
	}
	l, err := scmtoken.List[apiProject](ctx, c, path, q, "per_page", pageSize)
	if err != nil {
		return nil, err
	}
	ans := make([]scmtoken.Repo, 0, len(l))
	for _, r := range l {
		ans = append(ans, scmtoken.Repo{ID: strconv.FormatInt(r.ID, 10), FullName: r.PathWithNamespace})
	}
	return ans, nil
}

// projectRef is the reference of a project in the API paths: the id or
// the URL encoded full path.
func projectRef(repo *scmtoken.Repo) string {
	if repo.ID != "" {
		return repo.ID
	}
	return url.PathEscape(repo.FullName)
}

func (p *Provider) CreateHook(ctx context.Context, c *scmtoken.Client, repo *scmtoken.Repo, hookURL, secret string) (int64, error) {
	body := map[string]interface{}{
		"url":                     hookURL,
		"token":                   secret,
		"push_events":             true,
		"tag_push_events":         true,
		"merge_requests_events":   true,
		"enable_ssl_verification": true,
	}
	var ans struct {
		ID int64 `json:"id"`
	}
	if _, err := c.Do(ctx, http.MethodPost, "/projects/"+projectRef(repo)+"/hooks", nil, body, &ans); err != nil {
		return 0, err
	}
	return ans.ID, nil
}

func (p *Provider) DeleteHook(ctx context.Context, c *scmtoken.Client, repo *scmtoken.Repo, hookID int64) error {
	_, err := c.Do(ctx, http.MethodDelete, "/projects/"+projectRef(repo)+"/hooks/"+strconv.FormatInt(hookID, 10), nil, nil, nil)
	if scmtoken.IsStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

// VerifySignature compares X-Gitlab-Token with the secret (GitLab
// doesn't sign the payloads).
func (p *Provider) VerifySignature(secret string, h http.Header, body []byte) bool {
	token := h.Get("X-Gitlab-Token")
	return secret != "" && token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(secret)) == 1
}

func (p *Provider) ParseEvent(h http.Header, body []byte) (*scmtoken.WebhookEvent, error) {
	var ev struct {
		Project struct {
			ID                int64  `json:"id"`
			PathWithNamespace string `json:"path_with_namespace"`
		} `json:"project"`
	}
	if err := json.Unmarshal(body, &ev); err != nil || ev.Project.PathWithNamespace == "" {
		return nil, integration.Wrap(integration.ErrInvalid, "invalid payload")
	}
	return &scmtoken.WebhookEvent{Repo: ev.Project.PathWithNamespace, RepoID: strconv.FormatInt(ev.Project.ID, 10)}, nil
}

func (p *Provider) Parser() (forge.Forge, error) {
	return forge.NewGitLabForge(&forge.GitLabConfig{})
}

// Reporter returns the forge of the webhooks configured with the token:
// it sets the commit statuses (project id of the event).
func (p *Provider) Reporter(baseURL, token, statusContext string) (forge.Forge, error) {
	return forge.NewGitLabForge(&forge.GitLabConfig{URL: baseURL, Token: token, StatusContext: statusContext})
}
