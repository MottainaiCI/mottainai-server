/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"log"

	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// SetupWebHook creates the registry of the git forges (GitHub, GitLab,
// Gitea, Forgejo) used by the webhook handlers to parse the events
// and to report the commit statuses.
func SetupWebHook(m *Mottainai) {
	if m.Forges != nil {
		return
	}
	registry, err := forge.NewRegistryFromConfig(m.Config)
	if err != nil {
		log.Printf("Webhook forges configuration error (commit status disabled): %s",
			err.Error())
	}
	m.Forges = registry
}
