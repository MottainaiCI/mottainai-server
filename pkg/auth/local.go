/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"context"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// LocalProvider verifies the password stored in the database.
type LocalProvider struct {
	cfg   setting.AuthProviderConfig
	users UserStore
}

func NewLocalProvider(cfg setting.AuthProviderConfig, users UserStore) *LocalProvider {
	return &LocalProvider{cfg: cfg, users: users}
}

func (p *LocalProvider) Info() ProviderInfo {
	return ProviderInfo{Name: p.cfg.Name, Type: setting.AuthProviderLocal,
		Label: label(p.cfg, "Mottainai"), Kind: KindPassword}
}

// Authenticate verifies the password of the local user. The users
// created by the external providers don't have a password.
func (p *LocalProvider) Authenticate(ctx context.Context, username, password string) (*Identity, error) {
	if username == "" || password == "" {
		return nil, ErrInvalidCredentials
	}
	u, err := p.users.SignIn(username, password)
	if err != nil || u.ID == "" {
		return nil, ErrInvalidCredentials
	}
	return &Identity{Provider: p.cfg.Name, ID: u.ID, Username: u.Name, Email: u.Email}, nil
}

func label(cfg setting.AuthProviderConfig, def string) string {
	if cfg.Label != "" {
		return cfg.Label
	}
	return def
}
