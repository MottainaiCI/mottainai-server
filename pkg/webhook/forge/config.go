/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forge

import (
	"errors"
	"fmt"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

const DefaultStatusContext = "mottainai"

// GetStatusContext returns the context name used on the commit statuses.
func GetStatusContext(web *setting.WebConfig) string {
	if web.WebHookStatusContext != "" {
		return web.WebHookStatusContext
	}
	if web.AppName != "" {
		return web.AppName
	}
	return DefaultStatusContext
}

// NewRegistryFromConfig creates the registry with all the supported
// forges configured from the web section of the configuration.
// The returned registry always contains all the forges: if the
// configuration of a forge is invalid, the forge is registered with
// the commit status reporting disabled and the error is returned.
func NewRegistryFromConfig(config *setting.Config) (*Registry, error) {
	web := config.GetWeb()
	statusContext := GetStatusContext(web)
	ans := NewRegistry()
	errs := []error{}

	ghCfg := &GitHubConfig{
		Token:         web.WebHookGitHubTokenUser,
		StatusContext: statusContext,
	}
	gh, err := NewGitHubForge(ghCfg)
	if err != nil {
		errs = append(errs, fmt.Errorf("github: %w", err))
		ghCfg.Token = ""
		gh, _ = NewGitHubForge(ghCfg)
	}
	ans.Register(gh)

	glCfg := &GitLabConfig{
		URL:           web.WebHookGitLabURL,
		Token:         web.WebHookGitLabToken,
		StatusContext: statusContext,
	}
	gl, err := NewGitLabForge(glCfg)
	if err != nil {
		errs = append(errs, fmt.Errorf("gitlab: %w", err))
		glCfg.Token = ""
		gl, _ = NewGitLabForge(glCfg)
	}
	ans.Register(gl)

	for _, t := range []string{Gitea, Forgejo} {
		cfg := &GiteaConfig{StatusContext: statusContext}
		if t == Gitea {
			cfg.URL, cfg.Token = web.WebHookGiteaURL, web.WebHookGiteaToken
		} else {
			cfg.URL, cfg.Token = web.WebHookForgejoURL, web.WebHookForgejoToken
		}
		f, err := newGiteaForge(t, cfg)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t, err))
			f = &GiteaForge{forgeType: t, config: cfg}
		}
		ans.Register(f)
	}

	return ans, errors.Join(errs...)
}
