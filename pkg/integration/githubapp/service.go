/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package githubapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/uuid"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
)

// Errors (mapped to the HTTP status by the API).
var (
	ErrNotFound  = integration.ErrNotFound
	ErrForbidden = integration.ErrForbidden
	ErrConflict  = integration.ErrConflict
	ErrInvalid   = integration.ErrInvalid
)

var wrap = integration.Wrap

// Store is the database used by the service.
type Store = integration.Store

// Actor is the user that executes an operation.
type Actor = integration.Actor

// Service manages the GitHub Apps of the organizations.
type Service struct {
	Store Store
	Keys  *Keys
	// BuildURL returns the absolute URL of a path of the server
	// (web.application_url).
	BuildURL func(path string) string
}

// EnsureCollections creates the collections.
func (s *Service) EnsureCollections() error {
	if err := s.Store.EnsureCollection(AppsColl, [][]string{{"organization_id"}}); err != nil {
		return err
	}
	return s.Store.EnsureCollection(InstallationsColl, [][]string{{"app_id"}, {"organization_id"}, {"installation_id"}})
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// ProviderType is the name of the provider in the API.
const ProviderType = "github-app"

// Steps of the browser callbacks.
const (
	StepManifest = "manifest"
	StepSetup    = "setup"
)

// Paths of the endpoints of an app (relative to the server).
func WebhookPath(id string) string {
	return v1.Prefix + "/integrations/" + ProviderType + "/" + id + "/webhook"
}
func CallbackPath(id, step string) string {
	return v1.Prefix + "/integrations/" + ProviderType + "/" + id + "/callback/" + step
}
func SetupPath(id string) string            { return CallbackPath(id, StepSetup) }
func ManifestCallbackPath(id string) string { return CallbackPath(id, StepManifest) }

// AppDetails are the details of an app in the view of the integration
// (never the credentials).
type AppDetails struct {
	WebURL           string `json:"web_url"`
	APIURL           string `json:"api_url"`
	IdentityProvider string `json:"identity_provider"`
	AppID            int64  `json:"app_id,omitempty"`
	Slug             string `json:"slug,omitempty"`
	Owner            string `json:"owner,omitempty"`
	HTMLURL          string `json:"html_url,omitempty"`
	ClientID         string `json:"client_id,omitempty"`
	HasPrivateKey    bool   `json:"has_private_key"`
	HasClientSecret  bool   `json:"has_client_secret"`
	HasWebhookSecret bool   `json:"has_webhook_secret"`
}

// AppView is an app returned by the API.
type AppView = integration.View

func (s *Service) view(a *App, org *organization.Organization) AppView {
	n := 0
	if l, err := dbstore.Find[Installation](s.Store, InstallationsColl, dbcommon.Filter{"app_id": a.ID}, ""); err == nil {
		n = len(l)
	}
	return AppView{
		ID: a.ID, Provider: ProviderType, Organization: org.Name, Name: a.Name, Status: a.Status,
		URLs: map[string]string{
			// URLs to configure on GitHub (set automatically by the
			// manifest): setup URL and callback URL are the same.
			"webhook":  s.BuildURL(WebhookPath(a.ID)),
			"setup":    s.BuildURL(SetupPath(a.ID)),
			"callback": s.BuildURL(SetupPath(a.ID)),
		},
		Connections: n,
		Details: AppDetails{
			WebURL: a.WebBase(), APIURL: a.APIBase(), IdentityProvider: a.IdentityProvider,
			AppID: a.AppID, Slug: a.Slug, Owner: a.Owner, HTMLURL: a.HTMLURL, ClientID: a.ClientID,
			HasPrivateKey: a.PrivateKeyEnc != "", HasClientSecret: a.ClientSecretEnc != "",
			HasWebhookSecret: a.WebhookSecretEnc != "",
		},
		CreatedBy: a.CreatedBy, CreatedTime: a.CreatedTime, UpdatedTime: a.UpdatedTime,
	}
}

func (s *Service) orgManaged(a Actor, orgName string) (*organization.Organization, error) {
	return integration.OrgManaged(s.Store, a, orgName)
}

func (s *Service) userManages(uid, orgID string) bool {
	return integration.UserManages(s.Store, uid, orgID)
}

func (s *Service) loadApp(org *organization.Organization, id string) (*App, error) {
	a, err := dbstore.Get[App](s.Store, AppsColl, id)
	if err != nil {
		return nil, err
	}
	if a == nil || a.OrgID != org.ID {
		return nil, wrap(ErrNotFound, "GitHub App %s", id)
	}
	return a, nil
}

// LoadApp returns an app by id (webhooks and callbacks).
func (s *Service) LoadApp(id string) (*App, error) {
	a, err := dbstore.Get[App](s.Store, AppsColl, id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, wrap(ErrNotFound, "GitHub App %s", id)
	}
	return a, nil
}

func (s *Service) saveApp(a *App) error {
	a.UpdatedTime = now()
	return dbstore.Put(s.Store, AppsColl, a.ID, a)
}

// Client returns the GitHub client of an app with the decrypted
// credentials.
func (s *Service) Client(a *App) (*Client, error) {
	c := &Client{App: a}
	pemKey, err := s.Keys.Open(a.ID, "private_key", a.PrivateKeyEnc)
	if err != nil {
		return nil, err
	}
	if pemKey != "" {
		if c.Key, err = ParsePrivateKey(pemKey); err != nil {
			return nil, err
		}
	}
	if c.ClientSecret, err = s.Keys.Open(a.ID, "client_secret", a.ClientSecretEnc); err != nil {
		return nil, err
	}
	return c, nil
}

// WebhookSecret returns the decrypted webhook secret of an app.
func (s *Service) WebhookSecret(a *App) (string, error) {
	return s.Keys.Open(a.ID, "webhook_secret", a.WebhookSecretEnc)
}

func (s *Service) seal(a *App, field, value string, dst *string) error {
	if value == "" {
		return nil
	}
	v, err := s.Keys.Seal(a.ID, field, value)
	if err != nil {
		return err
	}
	*dst = v
	return nil
}

// ---------------------------------------------------------------------
// Apps
// ---------------------------------------------------------------------

// ListApps returns the apps of the organization.
func (s *Service) ListApps(a Actor, orgName string) ([]AppView, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	list, err := dbstore.Find[App](s.Store, AppsColl, dbcommon.Filter{"organization_id": org.ID}, "name")
	if err != nil {
		return nil, err
	}
	ans := make([]AppView, 0, len(list))
	for i := range list {
		ans = append(ans, s.view(&list[i], org))
	}
	return ans, nil
}

// ShowApp returns an app of the organization.
func (s *Service) ShowApp(a Actor, orgName, id string) (*AppView, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	app, err := s.loadApp(org, id)
	if err != nil {
		return nil, err
	}
	v := s.view(app, org)
	return &v, nil
}

// Endpoint are the GitHub URLs of an app (empty for github.com).
type Endpoint struct {
	WebURL           string `json:"web_url,omitempty"`
	APIURL           string `json:"api_url,omitempty"`
	IdentityProvider string `json:"identity_provider,omitempty"`
}

var slugRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)

func normalizeURL(u, field string) (string, error) {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" {
		return "", wrap(ErrInvalid, "invalid %s %q", field, u)
	}
	return strings.TrimSuffix(u, "/"), nil
}

// apply validates and sets the endpoint of the app.
func (e Endpoint) apply(a *App) error {
	a.WebURL, a.APIURL = DefaultWebURL, DefaultAPIURL
	if e.WebURL != "" {
		w, err := normalizeURL(e.WebURL, "web_url")
		if err != nil {
			return err
		}
		a.WebURL = w
		if w != DefaultWebURL {
			// GitHub Enterprise Server.
			a.APIURL = w + "/api/v3/"
		}
	}
	if e.APIURL != "" {
		api, err := normalizeURL(e.APIURL, "api_url")
		if err != nil {
			return err
		}
		a.APIURL = api + "/"
	}
	a.IdentityProvider = e.IdentityProvider
	if a.IdentityProvider == "" && a.WebURL == DefaultWebURL {
		a.IdentityProvider = "github"
	}
	return nil
}

// ImportSpec are the credentials of an existing app.
type ImportSpec struct {
	Endpoint
	Name          string `json:"name"`
	AppID         int64  `json:"app_id"`
	Slug          string `json:"slug"`
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	PrivateKey    string `json:"private_key"`
	WebhookSecret string `json:"webhook_secret"`
}

func newAppID() (string, error) {
	u, err := uuid.NewV4()
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// ImportApp stores an app created manually on GitHub. The response
// contains the URLs to configure on the app (webhook and setup/callback).
func (s *Service) ImportApp(a Actor, orgName string, spec ImportSpec) (*AppView, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	if spec.AppID <= 0 || !slugRegex.MatchString(spec.Slug) {
		return nil, wrap(ErrInvalid, "app_id and slug (the name in the URL of the app) are mandatory")
	}
	if spec.PrivateKey == "" || spec.WebhookSecret == "" {
		return nil, wrap(ErrInvalid, "private_key and webhook_secret are mandatory")
	}
	if _, err := ParsePrivateKey(spec.PrivateKey); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	id, err := newAppID()
	if err != nil {
		return nil, err
	}
	app := &App{ID: id, OrgID: org.ID, Name: spec.Name, Status: StatusActive,
		AppID: spec.AppID, Slug: spec.Slug, ClientID: spec.ClientID,
		CreatedBy: a.ID, CreatedTime: now()}
	if app.Name == "" {
		app.Name = spec.Slug
	}
	if err := spec.Endpoint.apply(app); err != nil {
		return nil, err
	}
	app.HTMLURL = app.WebBase() + "/apps/" + app.Slug
	for _, f := range []struct {
		name, value string
		dst         *string
	}{
		{"private_key", spec.PrivateKey, &app.PrivateKeyEnc},
		{"client_secret", spec.ClientSecret, &app.ClientSecretEnc},
		{"webhook_secret", spec.WebhookSecret, &app.WebhookSecretEnc},
	} {
		if err := s.seal(app, f.name, f.value, f.dst); err != nil {
			return nil, err
		}
	}
	if err := s.saveApp(app); err != nil {
		return nil, err
	}
	v := s.view(app, org)
	return &v, nil
}

// UpdateSpec changes an app (nil/empty fields aren't changed): the
// credentials could be rotated.
type UpdateSpec struct {
	Name             *string `json:"name,omitempty"`
	IdentityProvider *string `json:"identity_provider,omitempty"`
	ClientID         *string `json:"client_id,omitempty"`
	ClientSecret     string  `json:"client_secret,omitempty"`
	PrivateKey       string  `json:"private_key,omitempty"`
	WebhookSecret    string  `json:"webhook_secret,omitempty"`
}

// UpdateApp changes the name, the identity provider or the credentials.
func (s *Service) UpdateApp(a Actor, orgName, id string, spec UpdateSpec) (*AppView, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	app, err := s.loadApp(org, id)
	if err != nil {
		return nil, err
	}
	if spec.Name != nil && *spec.Name != "" {
		app.Name = *spec.Name
	}
	if spec.IdentityProvider != nil {
		app.IdentityProvider = *spec.IdentityProvider
	}
	if spec.ClientID != nil {
		app.ClientID = *spec.ClientID
	}
	if spec.PrivateKey != "" {
		if _, err := ParsePrivateKey(spec.PrivateKey); err != nil {
			return nil, wrap(ErrInvalid, "%s", err.Error())
		}
	}
	for _, f := range []struct {
		name, value string
		dst         *string
	}{
		{"private_key", spec.PrivateKey, &app.PrivateKeyEnc},
		{"client_secret", spec.ClientSecret, &app.ClientSecretEnc},
		{"webhook_secret", spec.WebhookSecret, &app.WebhookSecretEnc},
	} {
		if err := s.seal(app, f.name, f.value, f.dst); err != nil {
			return nil, err
		}
	}
	if err := s.saveApp(app); err != nil {
		return nil, err
	}
	v := s.view(app, org)
	return &v, nil
}

// DeleteApp removes the app and its installations from Mottainai (the
// app on GitHub isn't removed).
func (s *Service) DeleteApp(a Actor, orgName, id string) error {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return err
	}
	app, err := s.loadApp(org, id)
	if err != nil {
		return err
	}
	list, err := dbstore.Find[Installation](s.Store, InstallationsColl, dbcommon.Filter{"app_id": app.ID}, "")
	if err != nil {
		return err
	}
	for _, i := range list {
		ForgetTokens(app.ID, i.InstallationID)
		if err := s.Store.DeleteDocument(InstallationsColl, i.ID); err != nil {
			return err
		}
	}
	return s.Store.DeleteDocument(AppsColl, app.ID)
}

// ---------------------------------------------------------------------
// Manifest flow
// ---------------------------------------------------------------------

// ManifestSpec starts the creation of an app with the manifest flow.
type ManifestSpec struct {
	Endpoint
	// Name of the app on GitHub (unique on GitHub).
	Name string `json:"name"`
	// GitHub organization that owns the app (empty: the user account).
	GitHubOrg string `json:"github_org,omitempty"`
	// Public apps could be installed by every account.
	Public bool `json:"public,omitempty"`
}

// ManifestStart is the data of the form that the dashboard POSTs to
// GitHub (action with the field "manifest").
type ManifestStart struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Manifest string `json:"manifest"`
	State    string `json:"state"`
}

// Manifest returns the manifest of the app with the URLs of the server.
func (s *Service) Manifest(app *App, public bool) (string, error) {
	m := map[string]interface{}{
		"name": app.Name,
		"url":  s.BuildURL("/"),
		"hook_attributes": map[string]interface{}{
			"url":    s.BuildURL(WebhookPath(app.ID)),
			"active": true,
		},
		"redirect_url":             s.BuildURL(ManifestCallbackPath(app.ID)),
		"callback_urls":            []string{s.BuildURL(SetupPath(app.ID))},
		"setup_url":                s.BuildURL(SetupPath(app.ID)),
		"setup_on_update":          true,
		"request_oauth_on_install": true,
		"public":                   public,
		"default_permissions": map[string]string{
			"contents":      "read",
			"metadata":      "read",
			"checks":        "write",
			"statuses":      "write",
			"pull_requests": "read",
		},
		"default_events": []string{"push", "pull_request"},
	}
	data, err := json.Marshal(m)
	return string(data), err
}

// StartManifest creates the app in pending status and returns the form
// to POST to GitHub. GitHub creates the app and redirects the browser to
// the manifest callback of the server.
func (s *Service) StartManifest(a Actor, orgName string, spec ManifestSpec) (*ManifestStart, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(spec.Name) == "" {
		return nil, wrap(ErrInvalid, "the name of the app is mandatory")
	}
	if spec.GitHubOrg != "" && !slugRegex.MatchString(strings.ToLower(spec.GitHubOrg)) {
		return nil, wrap(ErrInvalid, "invalid github_org %q", spec.GitHubOrg)
	}
	id, err := newAppID()
	if err != nil {
		return nil, err
	}
	app := &App{ID: id, OrgID: org.ID, Name: spec.Name, Status: StatusPending,
		CreatedBy: a.ID, CreatedTime: now()}
	if err := spec.Endpoint.apply(app); err != nil {
		return nil, err
	}
	manifest, err := s.Manifest(app, spec.Public)
	if err != nil {
		return nil, err
	}
	state, err := s.Keys.SignState(State{Kind: "manifest", AppID: app.ID, OrgID: org.ID, UserID: a.ID})
	if err != nil {
		return nil, err
	}
	if err := s.saveApp(app); err != nil {
		return nil, err
	}
	action := app.WebBase() + "/settings/apps/new"
	if spec.GitHubOrg != "" {
		action = app.WebBase() + "/organizations/" + url.PathEscape(spec.GitHubOrg) + "/settings/apps/new"
	}
	return &ManifestStart{ID: app.ID, Action: action + "?state=" + url.QueryEscape(state),
		Manifest: manifest, State: state}, nil
}

// CompleteManifest converts the code of the manifest flow in the
// credentials of the app.
func (s *Service) CompleteManifest(ctx context.Context, id, code, stateToken string) (*App, error) {
	st, err := s.Keys.VerifyState(stateToken, "manifest")
	if err != nil {
		return nil, err
	}
	if st.AppID != id {
		return nil, ErrInvalidState
	}
	app, err := s.LoadApp(id)
	if err != nil {
		return nil, err
	}
	if app.OrgID != st.OrgID || !s.userManages(st.UserID, app.OrgID) {
		return nil, ErrForbidden
	}
	if app.Status != StatusPending {
		return nil, wrap(ErrConflict, "the app %s is already created", app.ID)
	}
	if code == "" {
		return nil, wrap(ErrInvalid, "missing code")
	}
	cfg, err := ConvertManifest(ctx, app.APIBase(), code)
	if err != nil {
		return nil, fmt.Errorf("manifest conversion: %w", err)
	}
	app.AppID, app.Slug, app.ClientID = cfg.GetID(), cfg.GetSlug(), cfg.GetClientID()
	app.Owner, app.HTMLURL = cfg.GetOwner().GetLogin(), cfg.GetHTMLURL()
	if cfg.GetName() != "" {
		app.Name = cfg.GetName()
	}
	for _, f := range []struct {
		name, value string
		dst         *string
	}{
		{"private_key", cfg.GetPEM(), &app.PrivateKeyEnc},
		{"client_secret", cfg.GetClientSecret(), &app.ClientSecretEnc},
		{"webhook_secret", cfg.GetWebhookSecret(), &app.WebhookSecretEnc},
	} {
		if err := s.seal(app, f.name, f.value, f.dst); err != nil {
			return nil, err
		}
	}
	app.Status = StatusActive
	if err := s.saveApp(app); err != nil {
		return nil, err
	}
	return app, nil
}

// ---------------------------------------------------------------------
// Installations
// ---------------------------------------------------------------------

// InstallURL returns the URL of GitHub to install the app: GitHub
// redirects the browser to the setup URL of the server with the state.
func (s *Service) InstallURL(a Actor, orgName, id string) (string, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return "", err
	}
	app, err := s.loadApp(org, id)
	if err != nil {
		return "", err
	}
	if app.Status != StatusActive || app.Slug == "" {
		return "", wrap(ErrConflict, "the app %s isn't active", app.ID)
	}
	state, err := s.Keys.SignState(State{Kind: "install", AppID: app.ID, OrgID: org.ID, UserID: a.ID})
	if err != nil {
		return "", err
	}
	return app.WebBase() + "/apps/" + url.PathEscape(app.Slug) + "/installations/new?state=" + url.QueryEscape(state), nil
}

func (s *Service) loadInstallation(app *App, installationID int64) (*Installation, error) {
	return dbstore.Get[Installation](s.Store, InstallationsColl, installationDocID(app.ID, installationID))
}

func (s *Service) saveInstallation(i *Installation) error {
	i.UpdatedTime = now()
	return dbstore.Put(s.Store, InstallationsColl, i.ID, i)
}

// CompleteSetup links an installation to the organization of the app
// (setup/callback URL of the app). With the OAuth code (request user
// authorization during installation) the access of the GitHub user to
// the installation is verified.
func (s *Service) CompleteSetup(ctx context.Context, id string, installationID int64, code, stateToken string) (*Installation, error) {
	if stateToken == "" {
		return nil, wrap(ErrInvalid, "start the installation from Mottainai (install URL of the app) to link it to the organization")
	}
	st, err := s.Keys.VerifyState(stateToken, "install")
	if err != nil {
		return nil, err
	}
	if st.AppID != id {
		return nil, ErrInvalidState
	}
	app, err := s.LoadApp(id)
	if err != nil {
		return nil, err
	}
	if app.OrgID != st.OrgID || !s.userManages(st.UserID, app.OrgID) {
		return nil, ErrForbidden
	}
	if installationID <= 0 {
		return nil, wrap(ErrInvalid, "missing installation_id")
	}
	c, err := s.Client(app)
	if err != nil {
		return nil, err
	}
	// The installation must belong to the app (app token).
	gi, err := c.GetInstallation(ctx, installationID)
	if err != nil {
		return nil, wrap(ErrNotFound, "installation %d of the app %s: %s", installationID, app.Slug, err.Error())
	}

	login, verified := "", false
	if code != "" && c.ClientSecret != "" {
		token, err := c.ExchangeCode(ctx, code)
		if err != nil {
			return nil, err
		}
		l, _, ok, err := c.UserAccess(ctx, token, installationID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, wrap(ErrForbidden, "the GitHub user %s can't access the installation %d", l, installationID)
		}
		login, verified = l, true
	}

	inst, err := s.loadInstallation(app, installationID)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		inst = &Installation{ID: installationDocID(app.ID, installationID), AppID: app.ID,
			InstallationID: installationID, Repositories: []RepoMapping{}, CreatedTime: now()}
	}
	inst.OrgID = app.OrgID
	inst.Account = gi.GetAccount().GetLogin()
	inst.AccountType = gi.GetAccount().GetType()
	inst.RepositorySelection = gi.GetRepositorySelection()
	inst.Suspended = gi.SuspendedAt != nil
	inst.LinkedBy, inst.GitHubLogin, inst.Verified = st.UserID, login, verified
	if err := s.saveInstallation(inst); err != nil {
		return nil, err
	}
	return inst, nil
}

// ListInstallations returns the installations of an app.
func (s *Service) ListInstallations(a Actor, orgName, id string) ([]Installation, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	app, err := s.loadApp(org, id)
	if err != nil {
		return nil, err
	}
	return dbstore.Find[Installation](s.Store, InstallationsColl, dbcommon.Filter{"app_id": app.ID}, "account")
}

func (s *Service) orgInstallation(a Actor, orgName, id string, installationID int64) (*organization.Organization, *App, *Installation, error) {
	org, err := s.orgManaged(a, orgName)
	if err != nil {
		return nil, nil, nil, err
	}
	app, err := s.loadApp(org, id)
	if err != nil {
		return nil, nil, nil, err
	}
	inst, err := s.loadInstallation(app, installationID)
	if err != nil {
		return nil, nil, nil, err
	}
	if inst == nil {
		return nil, nil, nil, wrap(ErrNotFound, "installation %d", installationID)
	}
	return org, app, inst, nil
}

// RepoView is a repository of an installation with its mapping.
type RepoView = integration.RepoView

// InstallationRepos returns the repositories accessible by the
// installation (from GitHub) and their mapping.
func (s *Service) InstallationRepos(ctx context.Context, a Actor, orgName, id string, installationID int64) ([]RepoView, error) {
	_, app, inst, err := s.orgInstallation(a, orgName, id, installationID)
	if err != nil {
		return nil, err
	}
	c, err := s.Client(app)
	if err != nil {
		return nil, err
	}
	repos, err := c.InstallationRepos(ctx, installationID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ans []RepoView
	for _, r := range repos {
		v := RepoView{Repo: r, Available: true}
		if m := inst.Mapping(r); m != nil {
			v.Mapped, v.Filter = true, m.Filter
			v.Project = s.projectName(m.ProjectID)
		}
		seen[strings.ToLower(r)] = true
		ans = append(ans, v)
	}
	for _, m := range inst.Repositories {
		if !seen[strings.ToLower(m.Repo)] {
			ans = append(ans, RepoView{Repo: m.Repo, Project: s.projectName(m.ProjectID), Filter: m.Filter, Mapped: true})
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Repo < ans[j].Repo })
	return ans, nil
}

func (s *Service) projectName(id string) string {
	p, err := s.Store.GetProject(id)
	if err != nil || p.ID == "" {
		return ""
	}
	return p.Name
}

// RepoSpec is the mapping of a repository to a project (name).
type RepoSpec = integration.RepoSpec

// SetRepositories replaces the mapping of the repositories of the
// installation: only the mapped repositories generate tasks.
func (s *Service) SetRepositories(a Actor, orgName, id string, installationID int64, specs []RepoSpec) (*Installation, error) {
	org, _, inst, err := s.orgInstallation(a, orgName, id, installationID)
	if err != nil {
		return nil, err
	}
	mappings, err := integration.ResolveRepoSpecs(s.Store, org, specs)
	if err != nil {
		return nil, err
	}
	inst.Repositories = mappings
	if err := s.saveInstallation(inst); err != nil {
		return nil, err
	}
	return inst, nil
}

// DeleteInstallation unlinks the installation from Mottainai (the app
// stays installed on GitHub).
func (s *Service) DeleteInstallation(a Actor, orgName, id string, installationID int64) error {
	_, app, inst, err := s.orgInstallation(a, orgName, id, installationID)
	if err != nil {
		return err
	}
	ForgetTokens(app.ID, installationID)
	return s.Store.DeleteDocument(InstallationsColl, inst.ID)
}

// ---------------------------------------------------------------------
// Events of the app
// ---------------------------------------------------------------------

// InstallationEvent processes the events installation and
// installation_repositories: deleted removes the installation, suspend
// and unsuspend change its status, the repositories removed lose their
// mapping. The new installations are linked only by the setup flow.
func (s *Service) InstallationEvent(app *App, event, action string, installationID int64, removedRepos []string) error {
	inst, err := s.loadInstallation(app, installationID)
	if err != nil || inst == nil {
		return err
	}
	switch {
	case event == "installation" && action == "deleted":
		ForgetTokens(app.ID, installationID)
		return s.Store.DeleteDocument(InstallationsColl, inst.ID)
	case event == "installation" && action == "suspend":
		inst.Suspended = true
	case event == "installation" && action == "unsuspend":
		inst.Suspended = false
	case event == "installation_repositories" && action == "removed":
		removed := map[string]bool{}
		for _, r := range removedRepos {
			removed[strings.ToLower(r)] = true
		}
		kept := []RepoMapping{}
		for _, m := range inst.Repositories {
			if !removed[strings.ToLower(m.Repo)] {
				kept = append(kept, m)
			}
		}
		inst.Repositories = kept
	default:
		return nil
	}
	return s.saveInstallation(inst)
}

// Target is the destination of an event of a repository.
type Target struct {
	App          *App
	Installation *Installation
	Mapping      *RepoMapping
	Project      *project.Project
}

// ErrNotMapped is returned when the repository of an event isn't mapped
// to a project (the event is ignored).
var ErrNotMapped = fmt.Errorf("%w: repository not mapped to a project", integration.ErrIgnored)

// Resolve returns the installation and the project of an event.
func (s *Service) Resolve(app *App, installationID int64, repo string) (*Target, error) {
	inst, err := s.loadInstallation(app, installationID)
	if err != nil {
		return nil, err
	}
	if inst == nil || !inst.Linked() {
		return nil, fmt.Errorf("%w: installation %d not linked", ErrNotMapped, installationID)
	}
	if inst.Suspended {
		return nil, fmt.Errorf("%w: installation %d suspended", ErrNotMapped, installationID)
	}
	m := inst.Mapping(repo)
	if m == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotMapped, repo)
	}
	p, err := s.Store.GetProject(m.ProjectID)
	if err != nil || p.ID == "" {
		return nil, fmt.Errorf("%w: project of %s not found", ErrNotMapped, repo)
	}
	return &Target{App: app, Installation: inst, Mapping: m, Project: &p}, nil
}

// NewService creates the service with the master key of the
// configuration (storage.encryption_key).
func NewService(store Store, cfg *setting.Config) *Service {
	var master []byte
	if k := cfg.GetStorage().EncryptionKey; k != "" {
		master, _ = storagecrypt.ParseKey(k)
	}
	web := cfg.GetWeb()
	return &Service{Store: store, Keys: NewKeys(master), BuildURL: web.BuildAbsURL}
}
