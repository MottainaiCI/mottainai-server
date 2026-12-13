/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package oauth

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	oauthtest "github.com/MottainaiCI/mottainai-server/pkg/oauth/oauthtest"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func newTestClient(t *testing.T) (*Client, *oauthtest.GitHub) {
	t.Helper()
	fake := oauthtest.NewGitHub("cid", "csecret", 42, "octocat")
	t.Cleanup(fake.Close)
	cfg := setting.OAuthConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
		CallbackURL:  "https://dashboard.example/integrations/github/callback",
		URL:          fake.WebURL(),
		APIURL:       fake.APIURL(),
	}
	gh, err := NewClient(setting.AuthProviderGitHub, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return gh, fake
}

func TestGitHubFlow(t *testing.T) {
	gh, fake := newTestClient(t)
	now := time.Now()

	authURL, flow, err := gh.Begin(now)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(authURL)
	q := u.Query()
	if u.Path != "/login/oauth/authorize" || q.Get("client_id") != "cid" ||
		q.Get("state") != flow.State || q.Get("code_challenge_method") != "S256" ||
		q.Get("scope") != "read:user" || q.Get("redirect_uri") == "" {
		t.Fatalf("unexpected authorization URL %s", authURL)
	}
	// The verifier never leaves the server.
	if q.Get("code_challenge") == "" || q.Get("code_challenge") == flow.Verifier {
		t.Fatal("invalid PKCE challenge")
	}

	// The flow survives the session encoding.
	flow2, err := DecodeFlow(flow.Encode())
	if err != nil || *flow2 != *flow {
		t.Fatalf("flow not decoded: %v %+v", err, flow2)
	}

	code, state, _ := fake.Authorize(authURL)
	user, err := gh.Complete(context.Background(), flow2, code, state, now)
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "42" || user.Login != "octocat" {
		t.Fatalf("unexpected user %+v", user)
	}

	// The code is one-shot.
	if _, err := gh.Complete(context.Background(), flow2, code, state, now); err == nil {
		t.Fatal("a code can't be used twice")
	}
}

func TestGitHubFlowErrors(t *testing.T) {
	gh, fake := newTestClient(t)
	now := time.Now()
	authURL, flow, _ := gh.Begin(now)
	code, state, _ := fake.Authorize(authURL)

	cases := []struct {
		flow        *Flow
		code, state string
		now         time.Time
		exp         error
	}{
		{nil, code, state, now, ErrNoFlow},
		{flow, code, "other", now, ErrInvalidState},
		{flow, "", state, now, ErrMissingCode},
		{flow, code, state, now.Add(FlowTTL + time.Second), ErrFlowExpired},
	}
	for i, c := range cases {
		if _, err := gh.Complete(context.Background(), c.flow, c.code, c.state, c.now); !errors.Is(err, c.exp) {
			t.Errorf("case %d: expected %v, got %v", i, c.exp, err)
		}
	}

	// Wrong PKCE verifier (e.g. state stolen and replayed with another
	// session): the token exchange fails.
	other := *flow
	other.Verifier = "x" + flow.Verifier[1:]
	if _, err := gh.Complete(context.Background(), &other, code, state, now); err == nil {
		t.Fatal("expected error with a wrong verifier")
	}

	if _, err := DecodeFlow(""); !errors.Is(err, ErrNoFlow) {
		t.Fatal("expected ErrNoFlow")
	}
	if _, err := NewClient(setting.AuthProviderGitHub, setting.OAuthConfig{}); err == nil {
		t.Fatal("expected error without configuration")
	}
	if _, err := NewClient(setting.AuthProviderGitHub, setting.OAuthConfig{ClientID: "a", ClientSecret: "b"}); err == nil {
		t.Fatal("expected error without callback")
	}
	if _, err := NewClient(setting.AuthProviderGitea, setting.OAuthConfig{ClientID: "a", ClientSecret: "b",
		CallbackURL: "https://x"}); err == nil {
		t.Fatal("expected error without the url of gitea")
	}
}
