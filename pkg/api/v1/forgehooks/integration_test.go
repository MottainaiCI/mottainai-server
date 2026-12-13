/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forgehooks

import (
	"strings"
	"testing"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	githubapp "github.com/MottainaiCI/mottainai-server/pkg/integration/githubapp"
)

func TestIntegrationRoutes(t *testing.T) {
	// The URLs of the GitHub App manifest match the generic routes.
	r := v1.Schema.GetIntegrationRoute
	webhook := strings.Replace(r("webhook").GetPath(), ":provider", githubapp.ProviderType, 1)
	if githubapp.WebhookPath(":id") != webhook {
		t.Errorf("webhook: route %s, URL %s", webhook, githubapp.WebhookPath(":id"))
	}
	callback := strings.Replace(r("callback").GetPath(), ":provider", githubapp.ProviderType, 1)
	for _, step := range []string{githubapp.StepSetup, githubapp.StepManifest} {
		if want := strings.Replace(callback, ":step", step, 1); githubapp.CallbackPath(":id", step) != want {
			t.Errorf("%s: route %s, URL %s", step, want, githubapp.CallbackPath(":id", step))
		}
	}
}
