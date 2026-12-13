/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package providers creates the registry with all the SCM providers.
// A new integration implements integration.SCMProvider and is added
// here.
package providers

import (
	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	gitea "github.com/MottainaiCI/mottainai-server/pkg/integration/gitea"
	githubapp "github.com/MottainaiCI/mottainai-server/pkg/integration/githubapp"
	gitlab "github.com/MottainaiCI/mottainai-server/pkg/integration/gitlab"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// NewRegistry returns the registry of the providers.
func NewRegistry(store integration.Store, cfg *setting.Config) *integration.Registry {
	return integration.NewRegistry(
		githubapp.NewProvider(store, cfg),
		// Token based providers (see pkg/integration/scmtoken).
		gitea.NewProvider(store, cfg),
		gitea.NewForgejoProvider(store, cfg),
		gitlab.NewProvider(store, cfg),
	)
}
