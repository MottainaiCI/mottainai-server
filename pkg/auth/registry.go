/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

// Registry contains the authentication providers configured and maps
// the identities verified by the providers to the local users.
type Registry struct {
	users     UserStore
	providers []Provider
	configs   map[string]setting.AuthProviderConfig
	byName    map[string]Provider
}

// NewRegistry creates an empty registry.
func NewRegistry(users UserStore) *Registry {
	return &Registry{
		users:   users,
		configs: map[string]setting.AuthProviderConfig{},
		byName:  map[string]Provider{},
	}
}

// Add registers a provider.
func (r *Registry) Add(cfg setting.AuthProviderConfig, p Provider) error {
	if _, ok := r.byName[cfg.Name]; ok {
		return fmt.Errorf("duplicated authentication provider %s", cfg.Name)
	}
	r.providers = append(r.providers, p)
	r.byName[cfg.Name] = p
	r.configs[cfg.Name] = cfg
	return nil
}

// NewProvider creates the provider of the configuration.
func NewProvider(cfg setting.AuthProviderConfig, users UserStore) (Provider, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	switch cfg.Type {
	case setting.AuthProviderLocal:
		return NewLocalProvider(cfg, users), nil
	case setting.AuthProviderLDAP:
		return NewLDAPProvider(cfg), nil
	default:
		return NewOAuthProvider(cfg)
	}
}

// NewRegistryFromConfig creates the providers of the configuration
// (auth.providers) and sets the registry as default (basic auth).
func NewRegistryFromConfig(config *setting.Config, db *database.Database) (*Registry, error) {
	r := NewRegistry(db.Driver)
	for _, cfg := range config.GetAuth().GetProviders() {
		p, err := NewProvider(cfg, db.Driver)
		if err != nil {
			return nil, err
		}
		if err := r.Add(cfg, p); err != nil {
			return nil, err
		}
	}
	SetDefault(r)
	return r, nil
}

// Providers returns the providers enabled.
func (r *Registry) Providers() []ProviderInfo {
	ans := make([]ProviderInfo, 0, len(r.providers))
	for _, p := range r.providers {
		ans = append(ans, p.Info())
	}
	return ans
}

// Provider returns a provider by name.
func (r *Registry) Provider(name string) (Provider, error) {
	p, ok := r.byName[name]
	if !ok {
		return nil, ErrUnknownProvider
	}
	return p, nil
}

// OAuth returns an OAuth provider by name.
func (r *Registry) OAuth(name string) (OAuthProvider, error) {
	p, err := r.Provider(name)
	if err != nil {
		return nil, err
	}
	o, ok := p.(OAuthProvider)
	if !ok {
		return nil, ErrUnknownProvider
	}
	return o, nil
}

// PasswordLogin verifies the credentials with the provider in input or,
// when empty, with the password providers in order. It returns the
// local user of the identity.
func (r *Registry) PasswordLogin(ctx context.Context, provider, username, password string) (*user.User, error) {
	var candidates []Provider
	if provider != "" {
		p, err := r.Provider(provider)
		if err != nil {
			return nil, err
		}
		candidates = []Provider{p}
	} else {
		candidates = r.providers
	}

	var lastErr error = ErrInvalidCredentials
	for _, p := range candidates {
		pp, ok := p.(PasswordProvider)
		if !ok || p.Info().LinkOnly {
			continue
		}
		id, err := pp.Authenticate(ctx, username, password)
		if err != nil {
			if !errors.Is(err, ErrInvalidCredentials) {
				// Provider not available: try the next one but keep
				// the error.
				lastErr = err
			}
			continue
		}
		return r.ResolveUser(id)
	}
	if !errors.Is(lastErr, ErrInvalidCredentials) {
		return nil, fmt.Errorf("%w (%s)", ErrInvalidCredentials, lastErr.Error())
	}
	return nil, lastErr
}

var usernameCleaner = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

// ResolveUser returns the local user of the identity:
//
//   - local provider: the user verified;
//   - user with the identity linked;
//   - with link_by_email, the user with the same email (the identity
//     is linked);
//   - with auto_create, a new user (the identity is linked).
func (r *Registry) ResolveUser(id *Identity) (*user.User, error) {
	cfg, ok := r.configs[id.Provider]
	if !ok {
		return nil, ErrUnknownProvider
	}
	if cfg.Type == setting.AuthProviderLocal {
		u, err := r.users.GetUser(id.ID)
		if err != nil || u.ID == "" {
			return nil, ErrInvalidCredentials
		}
		return &u, nil
	}

	if u, err := r.users.GetUserByIdentity(id.Provider, id.ID); err == nil && u.ID != "" {
		return &u, nil
	}
	if cfg.LinkOnly {
		return nil, ErrNotLinked
	}
	if cfg.LinkByEmail && id.Email != "" {
		if u, err := r.users.GetUserByEmail(id.Email); err == nil && u.ID != "" {
			if err := r.Link(&u, id); err != nil {
				return nil, err
			}
			return &u, nil
		}
	}
	if !cfg.AutoCreate {
		return nil, ErrNotLinked
	}

	name := usernameCleaner.ReplaceAllString(id.Username, "-")
	if name == "" {
		return nil, ErrNotLinked
	}
	if u, err := r.users.GetUserByName(name); err == nil && u.ID != "" {
		// The username is used by another account: the users choose
		// how to link it (login and link).
		return nil, fmt.Errorf("%w: the username %s is already used", ErrConflict, name)
	}
	u := &user.User{
		Name:    name,
		Email:   id.Email,
		Admin:   "no",
		Manager: "no",
	}
	u.AddIdentity(id.Provider, identityOf(id, cfg.Type))
	uid, err := r.users.InsertUser(u)
	if err != nil {
		return nil, err
	}
	u.ID = uid
	return u, nil
}

func identityOf(id *Identity, providerType string) *user.Identity {
	return &user.Identity{
		ID:        id.ID,
		Provider:  providerType,
		Login:     id.Username,
		AvatarURL: id.AvatarURL,
	}
}

// Link links the identity to the user. An identity is linked to only
// one user.
func (r *Registry) Link(u *user.User, id *Identity) error {
	cfg, ok := r.configs[id.Provider]
	if !ok || cfg.Type == setting.AuthProviderLocal {
		return ErrUnknownProvider
	}
	if other, err := r.users.GetUserByIdentity(id.Provider, id.ID); err == nil &&
		other.ID != "" && other.ID != u.ID {
		return ErrConflict
	}
	u.AddIdentity(id.Provider, identityOf(id, cfg.Type))
	return r.users.UpdateUser(u.ID, map[string]interface{}{"identities": u.IdentitiesToMap()})
}

// Unlink removes the identity of the provider from the user.
func (r *Registry) Unlink(u *user.User, provider string) error {
	if _, ok := r.configs[provider]; !ok {
		return ErrUnknownProvider
	}
	if _, ok := u.Identities[provider]; !ok {
		return nil
	}
	if u.Password == "" && len(u.Identities) <= 1 {
		return errors.New("the last identity of an user without password can't be removed")
	}
	u.RemoveIdentity(provider)
	return r.users.UpdateUser(u.ID, map[string]interface{}{"identities": u.IdentitiesToMap()})
}

// HasLocalProvider returns true if the local authentication is enabled.
func (r *Registry) HasLocalProvider() bool {
	for _, c := range r.configs {
		if c.Type == setting.AuthProviderLocal {
			return true
		}
	}
	return false
}

var (
	defaultRegistry *Registry
	defaultMutex    sync.Mutex
)

// SetDefault sets the registry used by the basic authentication.
func SetDefault(r *Registry) {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	defaultRegistry = r
}

// Default returns the registry set by SetDefault.
func Default() *Registry {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	return defaultRegistry
}
