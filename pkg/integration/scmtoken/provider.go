/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scmtoken

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/uuid"
	logrus "github.com/sirupsen/logrus"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	githubapp "github.com/MottainaiCI/mottainai-server/pkg/integration/githubapp"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// Errors (mapped to the HTTP status by the API).
var (
	ErrNotFound  = integration.ErrNotFound
	ErrForbidden = integration.ErrForbidden
	ErrInvalid   = integration.ErrInvalid

	// ErrNoMasterKey is returned when storage.encryption_key isn't set:
	// the tokens can't be stored.
	ErrNoMasterKey = errors.New("storage.encryption_key is required by the SCM integrations")
	// ErrNotMapped is returned when the repository of an event isn't
	// mapped to a project (the event is ignored).
	ErrNotMapped = fmt.Errorf("%w: repository not mapped to a project", integration.ErrIgnored)
)

var wrap = integration.Wrap

// Actor is the user that executes an operation.
type Actor = integration.Actor

// APITimeout is the timeout of the API calls of the operations without
// a context of the request.
var APITimeout = 2 * time.Minute

// maxPayload is the max size of the payload of an event.
const maxPayload = 25 << 20

var nsRegex = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,255}$`)

// BaseProvider is the base of the token based SCM providers: the
// providers (gitea, forgejo, gitlab) embed it and inherit the common
// functions (integration.SCMProvider: integrations, credentials,
// connections, mapping of the repositories and webhooks, events, source
// credentials), implementing only the platform specific hooks
// (Platform). Go has no virtual methods: the embedding provider passes
// itself as Platform to NewBaseProvider.
type BaseProvider struct {
	// Platform is the provider that embeds the base.
	Platform Platform
	Store    integration.Store
	// Keys encrypt the credentials (same scheme of the GitHub Apps, the
	// values are bound to <provider>:<integration id> and to the field).
	Keys *githubapp.Keys
	// BuildURL returns the absolute URL of a path of the server
	// (web.application_url).
	BuildURL func(path string) string
}

var _ integration.SCMProvider = (*BaseProvider)(nil)

// NewBaseProvider creates the base of the provider p (the provider
// that embeds it) with the master key of the configuration
// (storage.encryption_key).
func NewBaseProvider(p Platform, store integration.Store, cfg *setting.Config) *BaseProvider {
	var master []byte
	if k := cfg.GetStorage().EncryptionKey; k != "" {
		master, _ = storagecrypt.ParseKey(k)
	}
	return NewBaseProviderWith(p, store, githubapp.NewKeys(master), cfg.GetWeb().BuildAbsURL)
}

// NewBaseProviderWith creates the base with explicit keys and URL builder
// (tests).
func NewBaseProviderWith(p Platform, store integration.Store, keys *githubapp.Keys, buildURL func(string) string) *BaseProvider {
	return &BaseProvider{Platform: p, Store: store, Keys: keys, BuildURL: buildURL}
}

func (p *BaseProvider) Type() string  { return p.Platform.Type() }
func (p *BaseProvider) Label() string { return p.Platform.Label() }

func (p *BaseProvider) log() *logrus.Entry {
	return logrus.WithFields(logrus.Fields{"component": "integration", "provider": p.Type()})
}

// EnsureCollections creates the collections (shared by the providers).
func (p *BaseProvider) EnsureCollections() error {
	if err := p.Store.EnsureCollection(IntegrationsColl, [][]string{{"organization_id"}, {"provider"}}); err != nil {
		return err
	}
	return p.Store.EnsureCollection(ConnectionsColl, [][]string{{"integration_id"}, {"organization_id"}})
}

// WebhookPath returns the path of the webhook of an integration.
func WebhookPath(provider, id string) string {
	return v1.Prefix + "/integrations/" + provider + "/" + id + "/webhook"
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// ---------------------------------------------------------------------
// Credentials
// ---------------------------------------------------------------------

func (p *BaseProvider) keyID(i *Integration) string { return p.Type() + ":" + i.ID }

func (p *BaseProvider) seal(i *Integration, field, value string, dst *string) error {
	if value == "" {
		return nil
	}
	v, err := p.Keys.Seal(p.keyID(i), field, value)
	if errors.Is(err, githubapp.ErrNoMasterKey) {
		return ErrNoMasterKey
	}
	if err != nil {
		return err
	}
	*dst = v
	return nil
}

func (p *BaseProvider) open(i *Integration, field, sealed string) (string, error) {
	v, err := p.Keys.Open(p.keyID(i), field, sealed)
	if errors.Is(err, githubapp.ErrNoMasterKey) {
		return "", ErrNoMasterKey
	}
	return v, err
}

// newClient returns the API client of a base URL and a token.
func (p *BaseProvider) newClient(base, token string) *Client {
	return &Client{APIBase: base + p.Platform.APIPath(), Token: token, Auth: p.Platform.SetAuth}
}

// Client returns the API client of an integration (decrypted token).
func (p *BaseProvider) Client(i *Integration) (*Client, error) {
	token, err := p.open(i, "token", i.TokenEnc)
	if err != nil {
		return nil, err
	}
	return p.newClient(i.URL, token), nil
}

// WebhookSecret returns the decrypted webhook secret.
func (p *BaseProvider) WebhookSecret(i *Integration) (string, error) {
	return p.open(i, "webhook_secret", i.WebhookSecretEnc)
}

// CloneCredentials returns the username and the token of the clone
// (clone token if configured, otherwise the token of the API).
func (p *BaseProvider) CloneCredentials(i *Integration) (string, string, error) {
	token, err := p.open(i, "clone_token", i.CloneTokenEnc)
	if err != nil {
		return "", "", err
	}
	if token == "" {
		if token, err = p.open(i, "token", i.TokenEnc); err != nil {
			return "", "", err
		}
	}
	user := i.CloneUsername
	if user == "" {
		user = p.Platform.DefaultCloneUsername(i.Login)
	}
	return user, token, nil
}

func randomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ---------------------------------------------------------------------
// Integrations
// ---------------------------------------------------------------------

// IntegrationDetails are the details of an integration in the view
// (never the credentials).
type IntegrationDetails struct {
	URL              string `json:"url"`
	IdentityProvider string `json:"identity_provider,omitempty"`
	Login            string `json:"login,omitempty"`
	CloneUsername    string `json:"clone_username,omitempty"`
	HasToken         bool   `json:"has_token"`
	HasCloneToken    bool   `json:"has_clone_token"`
	HasWebhookSecret bool   `json:"has_webhook_secret"`
}

func (p *BaseProvider) view(i *Integration, org *organization.Organization) integration.View {
	n := 0
	if l, err := dbstore.Find[Connection](p.Store, ConnectionsColl, dbcommon.Filter{"integration_id": i.ID}, ""); err == nil {
		n = len(l)
	}
	return integration.View{
		ID: i.ID, Provider: p.Type(), Organization: org.Name, Name: i.Name, Status: i.Status,
		URLs: map[string]string{
			// Configured automatically on the mapped repositories.
			"webhook":        p.BuildURL(WebhookPath(p.Type(), i.ID)),
			"token_settings": p.Platform.TokenSettingsURL(i.URL),
		},
		Connections: n,
		Details: IntegrationDetails{URL: i.URL, IdentityProvider: i.IdentityProvider, Login: i.Login,
			CloneUsername: i.CloneUsername, HasToken: i.TokenEnc != "", HasCloneToken: i.CloneTokenEnc != "",
			HasWebhookSecret: i.WebhookSecretEnc != ""},
		CreatedBy: i.CreatedBy, CreatedTime: i.CreatedTime, UpdatedTime: i.UpdatedTime,
	}
}

func (p *BaseProvider) orgManaged(a Actor, orgName string) (*organization.Organization, error) {
	return integration.OrgManaged(p.Store, a, orgName)
}

// Load returns an integration of the provider by id (webhooks).
func (p *BaseProvider) Load(id string) (*Integration, error) {
	i, err := dbstore.Get[Integration](p.Store, IntegrationsColl, id)
	if err != nil {
		return nil, err
	}
	if i == nil || i.Provider != p.Type() {
		return nil, wrap(ErrNotFound, "%s integration %s", p.Label(), id)
	}
	return i, nil
}

func (p *BaseProvider) load(org *organization.Organization, id string) (*Integration, error) {
	i, err := p.Load(id)
	if err != nil {
		return nil, err
	}
	if i.OrgID != org.ID {
		return nil, wrap(ErrNotFound, "%s integration %s", p.Label(), id)
	}
	return i, nil
}

func (p *BaseProvider) managed(a Actor, orgName, id string) (*organization.Organization, *Integration, error) {
	org, err := p.orgManaged(a, orgName)
	if err != nil {
		return nil, nil, err
	}
	i, err := p.load(org, id)
	if err != nil {
		return nil, nil, err
	}
	return org, i, nil
}

func (p *BaseProvider) save(i *Integration) error {
	i.UpdatedTime = now()
	return dbstore.Put(p.Store, IntegrationsColl, i.ID, i)
}

func (p *BaseProvider) List(a Actor, orgName string) ([]integration.View, error) {
	org, err := p.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	l, err := dbstore.Find[Integration](p.Store, IntegrationsColl,
		dbcommon.Filter{"organization_id": org.ID, "provider": p.Type()}, "name")
	if err != nil {
		return nil, err
	}
	ans := make([]integration.View, 0, len(l))
	for k := range l {
		ans = append(ans, p.view(&l[k], org))
	}
	return ans, nil
}

func (p *BaseProvider) Show(a Actor, orgName, id string) (*integration.View, error) {
	org, i, err := p.managed(a, orgName, id)
	if err != nil {
		return nil, err
	}
	v := p.view(i, org)
	return &v, nil
}

// CreateSpec is the specification of a new integration.
type CreateSpec struct {
	Name string `json:"name"`
	// Base URL of the instance (e.g. https://codeberg.org).
	URL string `json:"url"`
	// Token of the API: it must permit to list the repositories, to
	// manage their webhooks and to set the commit statuses.
	Token string `json:"token"`
	// Optional read only token (and its username) delivered to the
	// agents for the clone: by default the token of the API.
	CloneToken       string `json:"clone_token,omitempty"`
	CloneUsername    string `json:"clone_username,omitempty"`
	IdentityProvider string `json:"identity_provider,omitempty"`
}

// UpdateSpec changes an integration (nil/empty fields aren't changed):
// the tokens could be rotated.
type UpdateSpec struct {
	Name             *string `json:"name,omitempty"`
	IdentityProvider *string `json:"identity_provider,omitempty"`
	CloneUsername    *string `json:"clone_username,omitempty"`
	Token            string  `json:"token,omitempty"`
	CloneToken       string  `json:"clone_token,omitempty"`
}

func decode(raw json.RawMessage, v interface{}) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return wrap(ErrInvalid, "invalid specification: %s", err.Error())
	}
	return nil
}

// NormalizeURL validates the base URL of an instance.
func NormalizeURL(u string) (string, error) {
	pu, err := url.Parse(strings.TrimSpace(u))
	if err != nil || (pu.Scheme != "https" && pu.Scheme != "http") || pu.Host == "" ||
		pu.RawQuery != "" || pu.Fragment != "" || pu.User != nil {
		return "", wrap(ErrInvalid, "invalid url %q", u)
	}
	return strings.TrimSuffix(pu.String(), "/"), nil
}

// verifyToken returns the login of the user of the token.
func (p *BaseProvider) verifyToken(ctx context.Context, base, token string) (string, error) {
	login, err := p.Platform.CurrentUser(ctx, p.newClient(base, token))
	if err != nil {
		return "", wrap(ErrInvalid, "token not valid for %s: %s", base, err.Error())
	}
	return login, nil
}

func (p *BaseProvider) Create(ctx context.Context, a Actor, orgName string, raw json.RawMessage) (*integration.CreateResult, error) {
	var spec CreateSpec
	if err := decode(raw, &spec); err != nil {
		return nil, err
	}
	// The tokens read from files could have a final newline.
	spec.Token, spec.CloneToken = strings.TrimSpace(spec.Token), strings.TrimSpace(spec.CloneToken)
	org, err := p.orgManaged(a, orgName)
	if err != nil {
		return nil, err
	}
	if spec.URL == "" {
		spec.URL = p.Platform.DefaultURL()
	}
	base, err := NormalizeURL(spec.URL)
	if err != nil {
		return nil, err
	}
	if spec.Token == "" {
		return nil, wrap(ErrInvalid, "the token is mandatory")
	}
	login, err := p.verifyToken(ctx, base, spec.Token)
	if err != nil {
		return nil, err
	}
	u, err := uuid.NewV4()
	if err != nil {
		return nil, err
	}
	i := &Integration{ID: u.String(), OrgID: org.ID, Provider: p.Type(), Name: strings.TrimSpace(spec.Name),
		Status: StatusActive, URL: base, IdentityProvider: spec.IdentityProvider, Login: login,
		CloneUsername: spec.CloneUsername, CreatedBy: a.ID, CreatedTime: now()}
	if i.Name == "" {
		pu, _ := url.Parse(base)
		i.Name = pu.Host
	}
	secret, err := randomSecret()
	if err != nil {
		return nil, err
	}
	for _, f := range []struct {
		name, value string
		dst         *string
	}{
		{"token", spec.Token, &i.TokenEnc},
		{"clone_token", spec.CloneToken, &i.CloneTokenEnc},
		{"webhook_secret", secret, &i.WebhookSecretEnc},
	} {
		if err := p.seal(i, f.name, f.value, f.dst); err != nil {
			return nil, err
		}
	}
	if err := p.save(i); err != nil {
		return nil, err
	}
	v := p.view(i, org)
	return &integration.CreateResult{Integration: &v}, nil
}

func (p *BaseProvider) Update(ctx context.Context, a Actor, orgName, id string, raw json.RawMessage) (*integration.View, error) {
	var spec UpdateSpec
	if err := decode(raw, &spec); err != nil {
		return nil, err
	}
	spec.Token, spec.CloneToken = strings.TrimSpace(spec.Token), strings.TrimSpace(spec.CloneToken)
	org, i, err := p.managed(a, orgName, id)
	if err != nil {
		return nil, err
	}
	if spec.Name != nil && strings.TrimSpace(*spec.Name) != "" {
		i.Name = strings.TrimSpace(*spec.Name)
	}
	if spec.IdentityProvider != nil {
		i.IdentityProvider = *spec.IdentityProvider
	}
	if spec.CloneUsername != nil {
		i.CloneUsername = *spec.CloneUsername
	}
	if spec.Token != "" {
		login, err := p.verifyToken(ctx, i.URL, spec.Token)
		if err != nil {
			return nil, err
		}
		i.Login = login
		if err := p.seal(i, "token", spec.Token, &i.TokenEnc); err != nil {
			return nil, err
		}
	}
	if err := p.seal(i, "clone_token", spec.CloneToken, &i.CloneTokenEnc); err != nil {
		return nil, err
	}
	if err := p.save(i); err != nil {
		return nil, err
	}
	v := p.view(i, org)
	return &v, nil
}

// Delete removes the integration, its connections and the webhooks
// created on the mapped repositories (best effort: the integration is
// removed even if the platform isn't reachable).
func (p *BaseProvider) Delete(a Actor, orgName, id string) error {
	_, i, err := p.managed(a, orgName, id)
	if err != nil {
		return err
	}
	conns, err := p.connections(i)
	if err != nil {
		return err
	}
	c, cerr := p.Client(i)
	ctx, cancel := context.WithTimeout(context.Background(), APITimeout)
	defer cancel()
	for k := range conns {
		if cerr == nil {
			p.removeHooks(ctx, c, conns[k].Hooks)
		}
		if err := p.Store.DeleteDocument(ConnectionsColl, conns[k].ID); err != nil {
			return err
		}
	}
	return p.Store.DeleteDocument(IntegrationsColl, i.ID)
}

// Connect returns the page of the platform where the access of the token
// is managed: the namespaces accessible by the token are the
// connections (there isn't an installation flow).
func (p *BaseProvider) Connect(a Actor, orgName, id string) (*integration.BrowserStep, error) {
	_, i, err := p.managed(a, orgName, id)
	if err != nil {
		return nil, err
	}
	return &integration.BrowserStep{Method: http.MethodGet, URL: p.Platform.TokenSettingsURL(i.URL)}, nil
}

// Callback isn't used: the token based providers don't have browser
// flows.
func (p *BaseProvider) Callback(ctx context.Context, id, step string, params url.Values) (*integration.CallbackResult, error) {
	return nil, wrap(ErrNotFound, "callback %s (%s has no browser flow)", step, p.Label())
}

// ---------------------------------------------------------------------
// Connections
// ---------------------------------------------------------------------

// ConnectionDetails are the details of a connection.
type ConnectionDetails struct {
	IntegrationID string `json:"integration_id"`
	Namespace     string `json:"namespace"`
	// Available is false when the token can't access the namespace.
	Available bool `json:"available"`
	Webhooks  int  `json:"webhooks"`
}

func (p *BaseProvider) connections(i *Integration) ([]Connection, error) {
	return dbstore.Find[Connection](p.Store, ConnectionsColl, dbcommon.Filter{"integration_id": i.ID}, "account")
}

func (p *BaseProvider) loadConnection(i *Integration, ns string) (*Connection, error) {
	return dbstore.Get[Connection](p.Store, ConnectionsColl, connectionDocID(i.ID, ns))
}

func connectionView(i *Integration, c *Connection, available bool) integration.Connection {
	repos := c.Repositories
	if repos == nil {
		repos = []RepoMapping{}
	}
	return integration.Connection{
		ID: c.Namespace, Account: c.Account, AccountType: c.AccountType,
		LinkedBy: c.LinkedBy, ExternalLogin: i.Login, Verified: available, Repositories: repos,
		Details:     ConnectionDetails{IntegrationID: i.ID, Namespace: c.Namespace, Available: available, Webhooks: len(c.Hooks)},
		CreatedTime: c.CreatedTime, UpdatedTime: c.UpdatedTime,
	}
}

func (p *BaseProvider) namespace(ctx context.Context, c *Client, i *Integration, conn string) (*Namespace, error) {
	l, err := p.Platform.ListNamespaces(ctx, c, i.Login)
	if err != nil {
		return nil, err
	}
	for k := range l {
		if strings.EqualFold(l[k].ID, conn) {
			return &l[k], nil
		}
	}
	return nil, wrap(ErrNotFound, "namespace %s not accessible by the token of %s", conn, i.Name)
}

// Connections returns the namespaces accessible by the token and the
// namespaces with mapped repositories.
func (p *BaseProvider) Connections(a Actor, orgName, id string) ([]integration.Connection, error) {
	_, i, err := p.managed(a, orgName, id)
	if err != nil {
		return nil, err
	}
	stored, err := p.connections(i)
	if err != nil {
		return nil, err
	}
	c, err := p.Client(i)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), APITimeout)
	defer cancel()
	nss, err := p.Platform.ListNamespaces(ctx, c, i.Login)
	if err != nil {
		return nil, fmt.Errorf("namespaces of %s: %w", i.URL, err)
	}
	ans := []integration.Connection{}
	seen := map[string]bool{}
	for _, ns := range nss {
		conn := &Connection{Namespace: ns.ID, Account: ns.Name, AccountType: ns.Kind}
		for k := range stored {
			if strings.EqualFold(stored[k].Namespace, ns.ID) {
				conn = &stored[k]
			}
		}
		seen[strings.ToLower(ns.ID)] = true
		ans = append(ans, connectionView(i, conn, true))
	}
	for k := range stored {
		if !seen[strings.ToLower(stored[k].Namespace)] {
			ans = append(ans, connectionView(i, &stored[k], false))
		}
	}
	return ans, nil
}

func (p *BaseProvider) projectName(id string) string {
	pr, err := p.Store.GetProject(id)
	if err != nil || pr.ID == "" {
		return ""
	}
	return pr.Name
}

func validConn(conn string) error {
	if !nsRegex.MatchString(conn) {
		return wrap(ErrInvalid, "invalid connection %q", conn)
	}
	return nil
}

// Repositories returns the repositories of a namespace (from the API)
// with their mapping.
func (p *BaseProvider) Repositories(ctx context.Context, a Actor, orgName, id, conn string) ([]integration.RepoView, error) {
	if err := validConn(conn); err != nil {
		return nil, err
	}
	_, i, err := p.managed(a, orgName, id)
	if err != nil {
		return nil, err
	}
	c, err := p.Client(i)
	if err != nil {
		return nil, err
	}
	ns, err := p.namespace(ctx, c, i, conn)
	if err != nil {
		return nil, err
	}
	repos, err := p.Platform.ListRepositories(ctx, c, ns, i.Login)
	if err != nil {
		return nil, err
	}
	stored, err := p.loadConnection(i, ns.ID)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		stored = &Connection{}
	}
	seen := map[string]bool{}
	ans := []integration.RepoView{}
	for _, r := range repos {
		v := integration.RepoView{Repo: r.FullName, Available: true}
		if m := stored.Mapping(r.FullName); m != nil {
			v.Mapped, v.Filter, v.Project = true, m.Filter, p.projectName(m.ProjectID)
		}
		seen[strings.ToLower(r.FullName)] = true
		ans = append(ans, v)
	}
	for _, m := range stored.Repositories {
		if !seen[strings.ToLower(m.Repo)] {
			ans = append(ans, integration.RepoView{Repo: m.Repo, Project: p.projectName(m.ProjectID), Filter: m.Filter, Mapped: true})
		}
	}
	sort.Slice(ans, func(x, y int) bool { return ans[x].Repo < ans[y].Repo })
	return ans, nil
}

// removeHooks deletes the webhooks (best effort: errors are logged).
func (p *BaseProvider) removeHooks(ctx context.Context, c *Client, hooks []Hook) {
	for _, h := range hooks {
		if err := p.Platform.DeleteHook(ctx, c, &Repo{ID: h.RepoID, FullName: h.Repo}, h.HookID); err != nil {
			p.log().WithFields(logrus.Fields{"repo": h.Repo, "hook": h.HookID, "error": err.Error()}).
				Warn("Webhook not removed")
		}
	}
}

// SetRepositories replaces the mapping of the repositories of a
// namespace: the webhooks of the new repositories are created and the
// webhooks of the repositories not mapped anymore are removed.
func (p *BaseProvider) SetRepositories(a Actor, orgName, id, conn string, specs []integration.RepoSpec) (*integration.Connection, error) {
	if err := validConn(conn); err != nil {
		return nil, err
	}
	org, i, err := p.managed(a, orgName, id)
	if err != nil {
		return nil, err
	}
	mappings, err := integration.ResolveRepoSpecs(p.Store, org, specs)
	if err != nil {
		return nil, err
	}
	c, err := p.Client(i)
	if err != nil {
		return nil, err
	}
	secret, err := p.WebhookSecret(i)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), APITimeout)
	defer cancel()
	ns, err := p.namespace(ctx, c, i, conn)
	if err != nil {
		return nil, err
	}
	repos, err := p.Platform.ListRepositories(ctx, c, ns, i.Login)
	if err != nil {
		return nil, err
	}
	byName := map[string]*Repo{}
	for k := range repos {
		byName[strings.ToLower(repos[k].FullName)] = &repos[k]
	}

	cn, err := p.loadConnection(i, ns.ID)
	if err != nil {
		return nil, err
	}
	if cn == nil {
		cn = &Connection{ID: connectionDocID(i.ID, ns.ID), IntegrationID: i.ID, OrgID: i.OrgID,
			Provider: p.Type(), Namespace: ns.ID, CreatedTime: now()}
	}
	cn.Account, cn.AccountType = ns.Name, ns.Kind

	hookURL := p.BuildURL(WebhookPath(p.Type(), i.ID))
	hooks, created := []Hook{}, []Hook{}
	for k := range mappings {
		m := &mappings[k]
		if h := cn.Hook(m.Repo); h != nil {
			// Already mapped: the webhook is kept.
			m.Repo = h.Repo
			hooks = append(hooks, *h)
			continue
		}
		r, ok := byName[strings.ToLower(m.Repo)]
		if !ok {
			p.removeHooks(ctx, c, created)
			return nil, wrap(ErrInvalid, "repository %s not accessible in %s", m.Repo, ns.Name)
		}
		hid, err := p.Platform.CreateHook(ctx, c, r, hookURL, secret)
		if err != nil {
			p.removeHooks(ctx, c, created)
			return nil, fmt.Errorf("webhook of %s: %w", r.FullName, err)
		}
		m.Repo = r.FullName
		h := Hook{Repo: r.FullName, RepoID: r.ID, HookID: hid}
		hooks, created = append(hooks, h), append(created, h)
	}
	var removed []Hook
	for _, h := range cn.Hooks {
		if integration.FindMapping(mappings, h.Repo) == nil {
			removed = append(removed, h)
		}
	}
	p.removeHooks(ctx, c, removed)

	cn.Repositories, cn.Hooks, cn.LinkedBy, cn.UpdatedTime = mappings, hooks, a.ID, now()
	if len(mappings) == 0 {
		// Nothing to remember: the namespace is still listed.
		if err := p.Store.DeleteDocument(ConnectionsColl, cn.ID); err != nil {
			return nil, err
		}
	} else if err := dbstore.Put(p.Store, ConnectionsColl, cn.ID, cn); err != nil {
		p.removeHooks(ctx, c, created)
		return nil, err
	}
	v := connectionView(i, cn, true)
	return &v, nil
}

// Disconnect removes the mappings and the webhooks of a namespace.
func (p *BaseProvider) Disconnect(a Actor, orgName, id, conn string) error {
	if err := validConn(conn); err != nil {
		return err
	}
	_, i, err := p.managed(a, orgName, id)
	if err != nil {
		return err
	}
	cn, err := p.loadConnection(i, conn)
	if err != nil {
		return err
	}
	if cn == nil {
		return wrap(ErrNotFound, "connection %s", conn)
	}
	if c, err := p.Client(i); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), APITimeout)
		defer cancel()
		p.removeHooks(ctx, c, cn.Hooks)
	}
	return p.Store.DeleteDocument(ConnectionsColl, cn.ID)
}

// ---------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------

// Target is the destination of an event of a repository.
type Target struct {
	Connection *Connection
	Mapping    *RepoMapping
	Project    *project.Project
}

// Resolve returns the connection and the project of a repository (by id
// of the platform, then by name).
func (p *BaseProvider) Resolve(i *Integration, repo, repoID string) (*Target, error) {
	conns, err := p.connections(i)
	if err != nil {
		return nil, err
	}
	for k := range conns {
		cn := &conns[k]
		name := repo
		if h := cn.HookByRepoID(repoID); h != nil {
			name = h.Repo
		}
		m := cn.Mapping(name)
		if m == nil {
			continue
		}
		pr, err := p.Store.GetProject(m.ProjectID)
		if err != nil || pr.ID == "" {
			return nil, fmt.Errorf("%w: project of %s not found", ErrNotMapped, repo)
		}
		return &Target{Connection: cn, Mapping: m, Project: &pr}, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrNotMapped, repo)
}

// SourceRef returns the privkey of the tasks of a repository:
// integration:<provider>:<integration>:<repo>. The agents receive the
// clone credentials of the integration (never stored in the task).
func (p *BaseProvider) SourceRef(i *Integration, repo string) string {
	return integration.SourceRef(p.Type(), i.ID+":"+repo)
}

// HandleEvent verifies an event (webhook secret of the integration) and
// returns the event of a mapped repository (results as commit statuses).
func (p *BaseProvider) HandleEvent(ctx context.Context, id string, r *http.Request, opts integration.EventOptions) (*integration.Event, error) {
	i, err := p.Load(id)
	if err != nil || i.Status != StatusActive {
		return nil, wrap(ErrNotFound, "%s integration %s", p.Label(), id)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPayload+1))
	if err != nil || len(body) > maxPayload {
		return nil, wrap(ErrInvalid, "invalid payload")
	}
	secret, err := p.WebhookSecret(i)
	if err != nil || secret == "" || !p.Platform.VerifySignature(secret, r.Header, body) {
		return nil, integration.ErrInvalidSignature
	}
	ev, err := p.Platform.ParseEvent(r.Header, body)
	if err != nil {
		return nil, err
	}
	target, err := p.Resolve(i, ev.Repo, ev.RepoID)
	if err != nil {
		return nil, err
	}

	// Same parsing of the webhooks of the forge.
	parser, err := p.Platform.Parser()
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	gitCtx, err := parser.Parse(r, &forge.ParseOptions{Secret: secret, PullRequests: opts.PullRequests})
	if err != nil {
		if errors.Is(err, forge.ErrEventIgnored) {
			return nil, wrap(integration.ErrIgnored, "%s", err.Error())
		}
		if errors.Is(err, forge.ErrInvalidSignature) {
			return nil, integration.ErrInvalidSignature
		}
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	c, err := p.Client(i)
	if err != nil {
		return nil, err
	}
	reporter, err := p.Platform.Reporter(i.URL, c.Token, opts.StatusContext)
	if err != nil {
		return nil, err
	}
	return &integration.Event{
		Context:          gitCtx,
		Reporter:         reporter,
		Project:          target.Project,
		Filter:           target.Mapping.Filter,
		IdentityProvider: i.IdentityProvider,
		LinkedBy:         target.Connection.LinkedBy,
		CloneAuth: func(context.Context) (string, string, error) {
			return p.CloneCredentials(i)
		},
		SourceRef: p.SourceRef(i, target.Mapping.Repo),
	}, nil
}

// SourceCredentials returns the credentials (auth:<user>:<token>) of a
// source reference (<integration>:<repo>) for a task of the project:
// the repository must be mapped to the project of the task by a
// connection of an integration of the organization.
func (p *BaseProvider) SourceCredentials(ctx context.Context, ref, orgID, projectID string) ([]byte, error) {
	parts := strings.SplitN(ref, ":", 2)
	if len(parts) != 2 {
		return nil, wrap(ErrInvalid, "invalid %s source reference", p.Label())
	}
	i, err := p.Load(parts[0])
	if err != nil || i.OrgID != orgID {
		return nil, wrap(ErrNotFound, "%s integration of the source not found in the organization of the task", p.Label())
	}
	t, err := p.Resolve(i, parts[1], "")
	if err != nil || t.Project.ID != projectID {
		return nil, wrap(ErrForbidden, "the repository %s isn't mapped to the project of the task", parts[1])
	}
	user, token, err := p.CloneCredentials(i)
	if err != nil {
		return nil, err
	}
	return []byte("auth:" + user + ":" + token), nil
}
