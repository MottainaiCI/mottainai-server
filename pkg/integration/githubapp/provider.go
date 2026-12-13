/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package githubapp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// Provider is the SCM provider of the GitHub Apps.
type Provider struct {
	*Service
}

var _ integration.SCMProvider = (*Provider)(nil)

// NewProvider creates the provider.
func NewProvider(store Store, cfg *setting.Config) *Provider {
	return &Provider{Service: NewService(store, cfg)}
}

func (p *Provider) Type() string  { return ProviderType }
func (p *Provider) Label() string { return "GitHub App" }

func (p *Provider) List(a Actor, org string) ([]integration.View, error) {
	return p.ListApps(a, org)
}

func (p *Provider) Show(a Actor, org, id string) (*integration.View, error) {
	return p.ShowApp(a, org, id)
}

// CreateSpec is the specification of a new app: mode manifest (default)
// creates the app on GitHub with the manifest flow, import stores the
// credentials of an app created on GitHub.
type CreateSpec struct {
	Mode string `json:"mode"`
	ImportSpec
	GitHubOrg string `json:"github_org,omitempty"`
	Public    bool   `json:"public,omitempty"`
}

func decode(raw json.RawMessage, v interface{}) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return integration.Wrap(integration.ErrInvalid, "invalid specification: %s", err.Error())
	}
	return nil
}

func (p *Provider) Create(ctx context.Context, a Actor, org string, raw json.RawMessage) (*integration.CreateResult, error) {
	var spec CreateSpec
	if err := decode(raw, &spec); err != nil {
		return nil, err
	}
	switch spec.Mode {
	case "", "manifest":
		start, err := p.StartManifest(a, org, ManifestSpec{Endpoint: spec.Endpoint, Name: spec.Name,
			GitHubOrg: spec.GitHubOrg, Public: spec.Public})
		if err != nil {
			return nil, err
		}
		v, err := p.ShowApp(a, org, start.ID)
		if err != nil {
			return nil, err
		}
		return &integration.CreateResult{Integration: v, Browser: &integration.BrowserStep{
			Method: http.MethodPost, URL: start.Action, Fields: map[string]string{"manifest": start.Manifest}}}, nil
	case "import":
		v, err := p.ImportApp(a, org, spec.ImportSpec)
		if err != nil {
			return nil, err
		}
		return &integration.CreateResult{Integration: v}, nil
	}
	return nil, integration.Wrap(integration.ErrInvalid, "invalid mode %q (manifest, import)", spec.Mode)
}

func (p *Provider) Update(ctx context.Context, a Actor, org, id string, raw json.RawMessage) (*integration.View, error) {
	var spec UpdateSpec
	if err := decode(raw, &spec); err != nil {
		return nil, err
	}
	return p.UpdateApp(a, org, id, spec)
}

func (p *Provider) Delete(a Actor, org, id string) error { return p.DeleteApp(a, org, id) }

func (p *Provider) Connect(a Actor, org, id string) (*integration.BrowserStep, error) {
	u, err := p.InstallURL(a, org, id)
	if err != nil {
		return nil, err
	}
	return &integration.BrowserStep{Method: http.MethodGet, URL: u}, nil
}

func (p *Provider) Callback(ctx context.Context, id, step string, params url.Values) (*integration.CallbackResult, error) {
	switch step {
	case StepManifest:
		app, err := p.CompleteManifest(ctx, id, params.Get("code"), params.Get("state"))
		if err != nil {
			return nil, err
		}
		return &integration.CallbackResult{Action: "created",
			Data: map[string]interface{}{"id": app.ID, "slug": app.Slug, "app_id": app.AppID}}, nil
	case StepSetup:
		iid, _ := strconv.ParseInt(params.Get("installation_id"), 10, 64)
		inst, err := p.CompleteSetup(ctx, id, iid, params.Get("code"), params.Get("state"))
		if err != nil {
			return nil, err
		}
		return &integration.CallbackResult{Action: "connected", Data: connection(inst)}, nil
	}
	return nil, integration.Wrap(integration.ErrNotFound, "callback %s", step)
}

// InstallationDetails are the details of an installation.
type InstallationDetails struct {
	AppID               string `json:"app_id"`
	InstallationID      int64  `json:"installation_id"`
	RepositorySelection string `json:"repository_selection,omitempty"`
}

func connection(i *Installation) integration.Connection {
	repos := i.Repositories
	if repos == nil {
		repos = []RepoMapping{}
	}
	return integration.Connection{
		ID: itoa(i.InstallationID), Account: i.Account, AccountType: i.AccountType, Suspended: i.Suspended,
		LinkedBy: i.LinkedBy, ExternalLogin: i.GitHubLogin, Verified: i.Verified, Repositories: repos,
		Details: InstallationDetails{AppID: i.AppID, InstallationID: i.InstallationID,
			RepositorySelection: i.RepositorySelection},
		CreatedTime: i.CreatedTime, UpdatedTime: i.UpdatedTime,
	}
}

func parseConn(conn string) (int64, error) {
	id, err := strconv.ParseInt(conn, 10, 64)
	if err != nil || id <= 0 {
		return 0, integration.Wrap(integration.ErrInvalid, "invalid installation id %q", conn)
	}
	return id, nil
}

func (p *Provider) Connections(a Actor, org, id string) ([]integration.Connection, error) {
	l, err := p.ListInstallations(a, org, id)
	if err != nil {
		return nil, err
	}
	ans := make([]integration.Connection, 0, len(l))
	for i := range l {
		ans = append(ans, connection(&l[i]))
	}
	return ans, nil
}

func (p *Provider) Repositories(ctx context.Context, a Actor, org, id, conn string) ([]integration.RepoView, error) {
	iid, err := parseConn(conn)
	if err != nil {
		return nil, err
	}
	return p.InstallationRepos(ctx, a, org, id, iid)
}

func (p *Provider) SetRepositories(a Actor, org, id, conn string, specs []integration.RepoSpec) (*integration.Connection, error) {
	iid, err := parseConn(conn)
	if err != nil {
		return nil, err
	}
	inst, err := p.Service.SetRepositories(a, org, id, iid, specs)
	if err != nil {
		return nil, err
	}
	c := connection(inst)
	return &c, nil
}

func (p *Provider) Disconnect(a Actor, org, id, conn string) error {
	iid, err := parseConn(conn)
	if err != nil {
		return err
	}
	return p.DeleteInstallation(a, org, id, iid)
}

// maxPayload is the max size of the payload of an event.
const maxPayload = 25 << 20

// appEvent contains the fields of the events used to route them.
type appEvent struct {
	Action       string `json:"action"`
	Installation struct {
		ID int64 `json:"id"`
	} `json:"installation"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	RepositoriesRemoved []struct {
		FullName string `json:"full_name"`
	} `json:"repositories_removed"`
}

// ValidSignature checks the X-Hub-Signature-256 of the payload.
func ValidSignature(secret string, body []byte, header string) bool {
	if secret == "" || !strings.HasPrefix(header, "sha256=") {
		return false
	}
	sig, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(sig, mac.Sum(nil))
}

// HandleEvent processes an event of the app (signed with its webhook
// secret): installation and installation_repositories update the
// installations; push and pull_request of a mapped repository return
// the event that creates the tasks (results as Check Runs).
func (p *Provider) HandleEvent(ctx context.Context, id string, r *http.Request, opts integration.EventOptions) (*integration.Event, error) {
	app, err := p.LoadApp(id)
	if err != nil || app.Status != StatusActive {
		return nil, integration.Wrap(integration.ErrNotFound, "GitHub App %s", id)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPayload+1))
	if err != nil || len(body) > maxPayload {
		return nil, integration.Wrap(integration.ErrInvalid, "invalid payload")
	}
	secret, err := p.WebhookSecret(app)
	if err != nil || !ValidSignature(secret, body, r.Header.Get("X-Hub-Signature-256")) {
		return nil, integration.ErrInvalidSignature
	}
	var ev appEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		return nil, integration.Wrap(integration.ErrInvalid, "invalid payload")
	}

	eventType := r.Header.Get("X-GitHub-Event")
	switch eventType {
	case "ping":
		return nil, nil
	case "installation", "installation_repositories":
		var removed []string
		for _, repo := range ev.RepositoriesRemoved {
			removed = append(removed, repo.FullName)
		}
		return nil, p.InstallationEvent(app, eventType, ev.Action, ev.Installation.ID, removed)
	case "push", "pull_request":
	default:
		return nil, integration.Wrap(integration.ErrIgnored, "event %s", eventType)
	}

	target, err := p.Resolve(app, ev.Installation.ID, ev.Repository.FullName)
	if err != nil {
		return nil, err
	}
	// Same events of the GitHub webhooks.
	parser, _ := forge.NewGitHubForge(&forge.GitHubConfig{})
	r.Body = io.NopCloser(bytes.NewReader(body))
	gitCtx, err := parser.Parse(r, &forge.ParseOptions{Secret: secret, PullRequests: opts.PullRequests})
	if err != nil {
		if errors.Is(err, forge.ErrEventIgnored) {
			return nil, integration.Wrap(integration.ErrIgnored, "%s", err.Error())
		}
		return nil, err
	}
	client, err := p.Client(app)
	if err != nil {
		return nil, err
	}
	iid := target.Installation.InstallationID
	return &integration.Event{
		Context:          gitCtx,
		Reporter:         NewChecksForge(client, iid, opts.StatusContext),
		Project:          target.Project,
		Filter:           target.Mapping.Filter,
		IdentityProvider: app.IdentityProvider,
		LinkedBy:         target.Installation.LinkedBy,
		CloneAuth: func(ctx context.Context) (string, string, error) {
			token, err := client.InstallationToken(ctx, iid)
			return "x-access-token", token, err
		},
		SourceRef: SourceRef(app.ID, iid, ev.Repository.FullName),
	}, nil
}
