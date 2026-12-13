/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package integration defines the SCM providers: the integrations of
// the organizations with the source code platforms (e.g. GitHub Apps).
//
// An integration belongs to an organization and is managed by its
// managers. It has connections (e.g. the installations of a GitHub App)
// linked by a manager with a browser flow; the repositories of a
// connection are mapped explicitly to the projects of the organization.
// The events of the mapped repositories create tasks and pipelines
// (owner, clone credentials and status reporting are given by the
// provider) and the agents receive the clone credentials of the tasks
// through the source references (privkey integration:<provider>:...).
//
// The integrations are distinct from the OAuth providers of
// auth.providers (login and identities): a provider links the authors
// of the events to the users with the identities of an OAuth provider.
package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// Errors of the providers (mapped to the HTTP status by the API).
var (
	ErrNotFound  = orgmanager.ErrNotFound
	ErrForbidden = orgmanager.ErrForbidden
	ErrConflict  = orgmanager.ErrConflict
	ErrInvalid   = orgmanager.ErrInvalid

	// ErrInvalidSignature is returned for an event with an invalid
	// signature.
	ErrInvalidSignature = forge.ErrInvalidSignature
	// ErrIgnored is returned for an event that doesn't create tasks
	// (unsupported event, repository not mapped, suspended connection).
	ErrIgnored = errors.New("event ignored")
	// ErrUnknownProvider is returned for an unsupported provider.
	ErrUnknownProvider = errors.New("unknown integration provider")
)

// Wrap returns an error of the kind in input with the message.
func Wrap(kind error, format string, args ...interface{}) error {
	return fmt.Errorf("%w: %s", kind, fmt.Sprintf(format, args...))
}

// Actor is the user that executes an operation.
type Actor = orgmanager.Actor

// Store is the database used by the providers.
type Store interface {
	dbcommon.DocumentStore
	GetOrganizationByName(name string) (organization.Organization, error)
	GetOrganization(id string) (organization.Organization, error)
	GetProjectByName(orgID, name string) (project.Project, error)
	GetProject(id string) (project.Project, error)
	GetUser(id string) (user.User, error)
	GetUserByIdentity(provider, id string) (user.User, error)
}

// View is an integration returned by the API.
type View struct {
	ID           string `json:"id"`
	Provider     string `json:"provider"`
	Organization string `json:"organization"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	// URLs of the server to configure on the platform (e.g. webhook,
	// setup, callback).
	URLs map[string]string `json:"urls,omitempty"`
	// Connections linked to the integration.
	Connections int `json:"connections"`
	// Details specific of the provider (never the credentials).
	Details interface{} `json:"details,omitempty"`

	CreatedBy   string `json:"created_by"`
	CreatedTime string `json:"created_time"`
	UpdatedTime string `json:"updated_time,omitempty"`
}

// BrowserStep is a step of a browser flow: the dashboard redirects to
// URL (GET) or submits a form with Fields (POST).
type BrowserStep struct {
	Method string            `json:"method"`
	URL    string            `json:"url"`
	Fields map[string]string `json:"fields,omitempty"`
}

// CreateResult is the result of the creation of an integration: with a
// browser flow (e.g. GitHub App manifest) the integration is pending
// until the callback.
type CreateResult struct {
	Integration *View        `json:"integration"`
	Browser     *BrowserStep `json:"browser,omitempty"`
}

// CallbackResult is the result of a browser callback.
type CallbackResult struct {
	// Action completed: created, connected.
	Action string      `json:"action"`
	Data   interface{} `json:"data,omitempty"`
}

// RepoMapping maps a repository of a connection to a project.
type RepoMapping struct {
	// Full name of the repository (owner/name).
	Repo      string `json:"repo"`
	ProjectID string `json:"project_id"`
	// Optional filter of the refs (regex, like the webhooks).
	Filter string `json:"filter,omitempty"`
}

// FindMapping returns the mapping of a repository (nil if not mapped).
func FindMapping(l []RepoMapping, repo string) *RepoMapping {
	for i := range l {
		if strings.EqualFold(l[i].Repo, repo) {
			return &l[i]
		}
	}
	return nil
}

// RepoSpec is the mapping of a repository to a project (name).
type RepoSpec struct {
	Repo    string `json:"repo"`
	Project string `json:"project"`
	Filter  string `json:"filter,omitempty"`
}

// RepoView is a repository of a connection with its mapping.
type RepoView struct {
	Repo    string `json:"repo"`
	Project string `json:"project,omitempty"`
	Filter  string `json:"filter,omitempty"`
	Mapped  bool   `json:"mapped"`
	// Available is false for a mapping of a repository that the
	// connection can't access anymore.
	Available bool `json:"available"`
}

// Connection is a connection of an integration (e.g. installation of a
// GitHub App) linked to the organization by a manager.
type Connection struct {
	ID          string `json:"id"`
	Account     string `json:"account"`
	AccountType string `json:"account_type,omitempty"`
	Suspended   bool   `json:"suspended,omitempty"`
	// LinkedBy is the user that linked (and manages) the connection,
	// ExternalLogin his account on the platform. Verified is true when
	// the access of the account to the connection was verified.
	LinkedBy      string        `json:"linked_by,omitempty"`
	ExternalLogin string        `json:"external_login,omitempty"`
	Verified      bool          `json:"verified"`
	Repositories  []RepoMapping `json:"repositories"`
	Details       interface{}   `json:"details,omitempty"`
	CreatedTime   string        `json:"created_time"`
	UpdatedTime   string        `json:"updated_time,omitempty"`
}

// EventOptions are the options of the processing of the events.
type EventOptions struct {
	// Process pull/merge requests.
	PullRequests bool
	// Name of the status/check reported.
	StatusContext string
}

// Event is an event of a mapped repository that creates tasks.
type Event struct {
	Context  *forge.GitContext
	Reporter forge.Forge
	Project  *project.Project
	// Filter of the refs of the mapping.
	Filter string
	// IdentityProvider is the auth provider of the identities of the
	// authors (empty: the authors aren't resolved), LinkedBy the manager
	// of the connection (default owner).
	IdentityProvider string
	LinkedBy         string
	// CloneAuth returns the credentials (basic auth) of the clone of the
	// server.
	CloneAuth func(ctx context.Context) (username, password string, err error)
	// SourceRef is the privkey of the tasks (credentials of the agents).
	SourceRef string
}

// SCMProvider is an integration with a source code platform.
type SCMProvider interface {
	// Type is the name of the provider in the API (e.g. github-app).
	Type() string
	// Label is the name shown by the dashboard.
	Label() string
	// EnsureCollections creates the collections of the provider.
	EnsureCollections() error

	// Integrations of an organization (managers).
	List(a Actor, org string) ([]View, error)
	Show(a Actor, org, id string) (*View, error)
	// Create receives the specification of the provider (JSON).
	Create(ctx context.Context, a Actor, org string, spec json.RawMessage) (*CreateResult, error)
	Update(ctx context.Context, a Actor, org, id string, spec json.RawMessage) (*View, error)
	Delete(a Actor, org, id string) error

	// Connect returns the browser step to link a connection.
	Connect(a Actor, org, id string) (*BrowserStep, error)
	// Callback completes a browser flow (step of the provider, e.g.
	// manifest or setup) validated by the signed state.
	Callback(ctx context.Context, id, step string, params url.Values) (*CallbackResult, error)
	Connections(a Actor, org, id string) ([]Connection, error)
	Repositories(ctx context.Context, a Actor, org, id, conn string) ([]RepoView, error)
	SetRepositories(a Actor, org, id, conn string, specs []RepoSpec) (*Connection, error)
	Disconnect(a Actor, org, id, conn string) error

	// HandleEvent verifies and processes an event of the platform. It
	// returns nil when the event is processed by the provider (e.g.
	// installation events) and ErrIgnored when it doesn't create tasks.
	HandleEvent(ctx context.Context, id string, r *http.Request, opts EventOptions) (*Event, error)
	// SourceCredentials returns the clone credentials of a source
	// reference (without the prefix integration:<provider>:) for a task
	// of the project.
	SourceCredentials(ctx context.Context, ref, orgID, projectID string) ([]byte, error)
}

// Registry contains the providers.
type Registry struct {
	providers map[string]SCMProvider
}

// NewRegistry creates the registry with the providers in input.
func NewRegistry(providers ...SCMProvider) *Registry {
	r := &Registry{providers: map[string]SCMProvider{}}
	for _, p := range providers {
		r.providers[p.Type()] = p
	}
	return r
}

// Get returns a provider.
func (r *Registry) Get(t string) (SCMProvider, error) {
	p, ok := r.providers[t]
	if !ok {
		return nil, Wrap(ErrNotFound, "%s: %s", ErrUnknownProvider.Error(), t)
	}
	return p, nil
}

// ProviderInfo describes a provider.
type ProviderInfo struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

// Providers returns the providers sorted by type.
func (r *Registry) Providers() []ProviderInfo {
	ans := make([]ProviderInfo, 0, len(r.providers))
	for _, p := range r.providers {
		ans = append(ans, ProviderInfo{Type: p.Type(), Label: p.Label()})
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Type < ans[j].Type })
	return ans
}

// EnsureCollections creates the collections of all the providers.
func (r *Registry) EnsureCollections() error {
	for _, p := range r.providers {
		if err := p.EnsureCollections(); err != nil {
			return fmt.Errorf("%s: %w", p.Type(), err)
		}
	}
	return nil
}

// List returns the integrations of all the providers.
func (r *Registry) List(a Actor, org string) ([]View, error) {
	ans := []View{}
	for _, info := range r.Providers() {
		l, err := r.providers[info.Type].List(a, org)
		if err != nil {
			return nil, err
		}
		ans = append(ans, l...)
	}
	return ans, nil
}

// SourceRefPrefix is the prefix of the privkey of the tasks of the
// integrations: integration:<provider>:<reference of the provider>.
const SourceRefPrefix = "integration:"

// SourceRef returns the privkey of a reference of a provider.
func SourceRef(provider, ref string) string { return SourceRefPrefix + provider + ":" + ref }

// IsSourceRef returns true if the privkey is a reference of an
// integration.
func IsSourceRef(ref string) bool { return strings.HasPrefix(ref, SourceRefPrefix) }

// SourceCredentials resolves a source reference with its provider.
func (r *Registry) SourceCredentials(ctx context.Context, ref, orgID, projectID string) ([]byte, error) {
	parts := strings.SplitN(strings.TrimPrefix(ref, SourceRefPrefix), ":", 2)
	if len(parts) != 2 {
		return nil, Wrap(ErrInvalid, "invalid source reference")
	}
	p, err := r.Get(parts[0])
	if err != nil {
		return nil, err
	}
	return p.SourceCredentials(ctx, parts[1], orgID, projectID)
}

// ResolveOwner returns the Mottainai user of an event: the author when
// his identity (identity provider of the event) is linked and he is
// associated to the project (or manager of the organization), otherwise
// the manager that linked the connection. With internalOnly the events
// of the other authors are rejected. author is true when the owner is
// the author.
func ResolveOwner(s Store, ev *Event, authorID string, internalOnly bool) (owner *user.User, author bool, err error) {
	if ev.IdentityProvider != "" && authorID != "" {
		u, err := s.GetUserByIdentity(ev.IdentityProvider, authorID)
		if err == nil && u.ID != "" {
			org, _ := s.GetOrganization(ev.Project.OrgID)
			if ev.Project.IsAssociated(u.ID) || org.IsManager(u.ID) {
				return &u, true, nil
			}
		}
	}
	if internalOnly {
		return nil, false, Wrap(ErrForbidden, "the author %s isn't a member of the project", authorID)
	}
	u, err := s.GetUser(ev.LinkedBy)
	if err != nil || u.ID == "" {
		return nil, false, Wrap(ErrNotFound, "manager %s of the connection", ev.LinkedBy)
	}
	return &u, false, nil
}

// OrgManaged returns the organization if the actor is a manager of it
// (or a superadmin).
func OrgManaged(s Store, a Actor, orgName string) (*organization.Organization, error) {
	org, err := s.GetOrganizationByName(orgName)
	if err != nil || org.ID == "" {
		return nil, Wrap(ErrNotFound, "organization %s", orgName)
	}
	if !a.CanManageOrgScope(org.ID) {
		return nil, ErrForbidden
	}
	if !a.SysAdmin && !org.IsManager(a.ID) {
		if org.IsMember(a.ID) {
			return nil, ErrForbidden
		}
		return nil, Wrap(ErrNotFound, "organization %s", orgName)
	}
	return &org, nil
}

// UserManages returns true if the user is a manager of the organization
// (or a superadmin): used by the browser callbacks.
func UserManages(s Store, uid, orgID string) bool {
	u, err := s.GetUser(uid)
	if err != nil || u.ID == "" {
		return false
	}
	if u.IsAdmin() {
		return true
	}
	org, err := s.GetOrganization(orgID)
	return err == nil && org.IsManager(uid)
}

// ResolveRepoSpecs validates the mappings and resolves the projects of
// the organization.
func ResolveRepoSpecs(s Store, org *organization.Organization, specs []RepoSpec) ([]RepoMapping, error) {
	seen := map[string]bool{}
	ans := []RepoMapping{}
	for _, r := range specs {
		if !repoRegex.MatchString(r.Repo) {
			return nil, Wrap(ErrInvalid, "invalid repository %q (owner/name)", r.Repo)
		}
		if seen[strings.ToLower(r.Repo)] {
			return nil, Wrap(ErrInvalid, "repository %s mapped twice", r.Repo)
		}
		seen[strings.ToLower(r.Repo)] = true
		p, err := s.GetProjectByName(org.ID, r.Project)
		if err != nil || p.ID == "" {
			return nil, Wrap(ErrInvalid, "project %s not found in the organization %s", r.Project, org.Name)
		}
		if r.Filter != "" {
			if _, err := regexpCompile(r.Filter); err != nil {
				return nil, Wrap(ErrInvalid, "invalid filter of %s: %s", r.Repo, err.Error())
			}
		}
		ans = append(ans, RepoMapping{Repo: r.Repo, ProjectID: p.ID, Filter: r.Filter})
	}
	return ans, nil
}
