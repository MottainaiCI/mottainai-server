/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	oauthtest "github.com/MottainaiCI/mottainai-server/pkg/oauth/oauthtest"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// browser is an HTTP client with cookies (session) and the API token of
// the user. It doesn't follow the redirects.
type browser struct {
	t      *testing.T
	client *http.Client
	token  string
}

func newBrowser(t *testing.T, token string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, token: token, client: &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (b *browser) do(method, path string, body interface{}) (*http.Response, map[string]interface{}) {
	b.t.Helper()
	var r io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		r = strings.NewReader(string(data))
	}
	req, _ := http.NewRequest(method, helpers.Config.GetWeb().AppURL+path, r)
	req.Header.Set("Authorization", "token "+b.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]interface{}{}
	data, _ := io.ReadAll(resp.Body)
	json.Unmarshal(data, &out)
	return resp, out
}

// begin starts the OAuth flow of the provider github (link of the
// account to the signed in user when link is true).
func (b *browser) begin(link bool) string {
	b.t.Helper()
	p := "/api/v1/auth/oauth/github"
	if link {
		p += "?link=true"
	}
	resp, out := b.do("GET", p, nil)
	u, _ := out["url"].(string)
	if resp.StatusCode != 200 || u == "" {
		b.t.Fatalf("authorization not started: %d %v", resp.StatusCode, out)
	}
	return u
}

// callback sends code and state to the callback of the provider.
func (b *browser) callback(code, state string) (*http.Response, map[string]interface{}) {
	b.t.Helper()
	return b.do("GET", "/api/v1/auth/oauth/github/callback?"+url.Values{
		"code": {code}, "state": {state}, "format": {"json"}}.Encode(), nil)
}

func TestGitHubOAuthProvider(t *testing.T) {
	fake := oauthtest.NewGitHub("cid", "csecret", 4242, "octocat")
	defer fake.Close()

	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	helpers.BeforeStart = func(c *setting.Config) {
		c.GetAuth().Providers = []setting.AuthProviderConfig{
			{Name: "local", Type: setting.AuthProviderLocal},
			{Name: "github", Type: setting.AuthProviderGitHub, AutoCreate: true,
				OAuth: setting.OAuthConfig{
					ClientID:     "cid",
					ClientSecret: "csecret",
					CallbackURL:  "https://dashboard.example/oauth/github/callback",
					URL:          fake.WebURL(),
					APIURL:       fake.APIURL(),
				}},
		}
	}
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	db := helpers.DB

	aliceID, aliceTok := newUser(t, "alice")
	_, bobTok := newUser(t, "bob")
	alice := newBrowser(t, aliceTok)
	bob := newBrowser(t, bobTok)
	anon := newBrowser(t, "")

	// Providers
	resp, out := anon.do("GET", "/api/v1/auth/providers", nil)
	if resp.StatusCode != 200 || len(out["providers"].([]interface{})) != 2 {
		t.Fatalf("unexpected providers %d %v", resp.StatusCode, out)
	}

	// Callback without an authorization in progress.
	if resp, _ := alice.callback("x", "y"); resp.StatusCode != 400 {
		t.Fatalf("expected 400 without flow, got %d", resp.StatusCode)
	}

	// Wrong state: refused and the authorization is consumed.
	code, state, _ := fake.Authorize(alice.begin(true))
	if resp, _ := alice.callback(code, state+"x"); resp.StatusCode != 400 {
		t.Fatalf("expected 400 with a wrong state, got %d", resp.StatusCode)
	}
	if resp, _ := alice.callback(code, state); resp.StatusCode != 400 {
		t.Fatalf("the authorization must be one-shot, got %d", resp.StatusCode)
	}

	// The state of alice can't be completed by bob (another session).
	code, state, _ = fake.Authorize(alice.begin(true))
	if resp, _ := bob.callback(code, state); resp.StatusCode != 400 {
		t.Fatalf("bob completed the authorization of alice: %d", resp.StatusCode)
	}

	// The link requires a signed in user.
	if resp, _ := anon.do("GET", "/api/v1/auth/oauth/github?link=true", nil); resp.StatusCode != 403 {
		t.Fatalf("expected 403 for an anonymous link, got %d", resp.StatusCode)
	}

	// alice links her GitHub account.
	code, state, _ = fake.Authorize(alice.begin(true))
	resp, out = alice.callback(code, state)
	if resp.StatusCode != 200 || out["id"] != aliceID {
		t.Fatalf("link failed: %d %v", resp.StatusCode, out)
	}
	if u, err := db.Driver.GetUserByIdentity("github", "4242"); err != nil || u.ID != aliceID ||
		u.Identities["github"].Login != "octocat" {
		t.Fatalf("identity not linked: %+v %v", u, err)
	}

	// The account can't be linked to bob.
	code, state, _ = fake.Authorize(bob.begin(true))
	if resp, _ := bob.callback(code, state); resp.StatusCode != 409 {
		t.Fatalf("expected 409 for an account linked to another user, got %d", resp.StatusCode)
	}

	// Login with GitHub: the session is of alice.
	visitor := newBrowser(t, "")
	code, state, _ = fake.Authorize(visitor.begin(false))
	resp, out = visitor.callback(code, state)
	if resp.StatusCode != 200 || out["id"] != aliceID {
		t.Fatalf("login failed: %d %v", resp.StatusCode, out)
	}
	if resp, out := visitor.do("GET", "/api/v1/auth/user", nil); resp.StatusCode != 200 || out["name"] != "alice" {
		t.Fatalf("session not started: %d %v", resp.StatusCode, out)
	}

	// Login with an unknown account: the user is created (auto_create).
	fake.UserID, fake.Login = 5151, "newbie"
	newcomer := newBrowser(t, "")
	code, state, _ = fake.Authorize(newcomer.begin(false))
	resp, out = newcomer.callback(code, state)
	if resp.StatusCode != 200 || out["name"] != "newbie" || out["local_password"] != false {
		t.Fatalf("auto create failed: %d %v", resp.StatusCode, out)
	}

	// Browser callback: redirect to the root with the result.
	redirected := newBrowser(t, "")
	code, state, _ = fake.Authorize(redirected.begin(false))
	resp, _ = redirected.do("GET", "/api/v1/auth/oauth/github/callback?"+url.Values{
		"code": {code}, "state": {state}}.Encode(), nil)
	if resp.StatusCode != 302 || !strings.Contains(resp.Header.Get("Location"), "oauth=ok") {
		t.Fatalf("unexpected redirect %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	// alice unlinks the account.
	if resp, _ := alice.do("DELETE", "/api/v1/auth/oauth/github", nil); resp.StatusCode != 200 {
		t.Fatalf("unlink failed: %d", resp.StatusCode)
	}
	if u, _ := db.Driver.GetUser(aliceID); len(u.Identities) != 0 {
		t.Fatalf("identity not removed: %+v", u.Identities)
	}
}
