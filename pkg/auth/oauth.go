/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"context"
	"time"

	oauth "github.com/MottainaiCI/mottainai-server/pkg/oauth"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// OAuthClientProvider is the provider of GitHub, Gitea and Forgejo.
type OAuthClientProvider struct {
	cfg    setting.AuthProviderConfig
	Client *oauth.Client
}

func NewOAuthProvider(cfg setting.AuthProviderConfig) (*OAuthClientProvider, error) {
	c, err := oauth.NewClient(cfg.Type, cfg.OAuth)
	if err != nil {
		return nil, err
	}
	return &OAuthClientProvider{cfg: cfg, Client: c}, nil
}

func (p *OAuthClientProvider) Info() ProviderInfo {
	def := map[string]string{
		setting.AuthProviderGitHub:  "GitHub",
		setting.AuthProviderGitea:   "Gitea",
		setting.AuthProviderForgejo: "Forgejo",
	}[p.cfg.Type]
	return ProviderInfo{Name: p.cfg.Name, Type: p.cfg.Type, Label: label(p.cfg, def),
		Kind: KindOAuth, LinkOnly: p.cfg.LinkOnly}
}

func (p *OAuthClientProvider) Begin(now time.Time) (string, *oauth.Flow, error) {
	return p.Client.Begin(now)
}

func (p *OAuthClientProvider) Complete(ctx context.Context, flow *oauth.Flow, code, state string, now time.Time) (*Identity, error) {
	a, err := p.Client.Complete(ctx, flow, code, state, now)
	if err != nil {
		return nil, err
	}
	return &Identity{
		Provider:  p.cfg.Name,
		ID:        a.ID,
		Username:  a.Login,
		Email:     a.Email,
		Name:      a.Name,
		AvatarURL: a.AvatarURL,
	}, nil
}
