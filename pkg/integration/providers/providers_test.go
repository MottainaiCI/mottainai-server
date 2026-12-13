/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package providers

import (
	"strings"
	"testing"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	teststore "github.com/MottainaiCI/mottainai-server/pkg/integration/internal/teststore"
	scmtoken "github.com/MottainaiCI/mottainai-server/pkg/integration/scmtoken"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func TestRegistry(t *testing.T) {
	r := NewRegistry(teststore.New(), setting.NewConfig(nil))
	want := map[string]string{"github-app": "GitHub App", "gitea": "Gitea", "forgejo": "Forgejo", "gitlab": "GitLab"}
	l := r.Providers()
	if len(l) != len(want) {
		t.Fatalf("providers: %+v", l)
	}
	for _, info := range l {
		if want[info.Type] != info.Label {
			t.Errorf("provider %s: label %q", info.Type, info.Label)
		}
	}
	if err := r.EnsureCollections(); err != nil {
		t.Fatal(err)
	}
	// The webhook URLs of the token based providers match the route.
	route := v1.Schema.GetIntegrationRoute("webhook").GetPath()
	for _, p := range []string{"gitea", "forgejo", "gitlab"} {
		if _, err := r.Get(p); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(route, ":provider", p, 1)
		if got := scmtoken.WebhookPath(p, ":id"); got != want {
			t.Errorf("%s: route %s, URL %s", p, want, got)
		}
	}
}
