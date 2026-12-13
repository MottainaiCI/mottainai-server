/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestDashboardOtherSite checks a dashboard served by another site: CORS
// with credentials, session cookie SameSite=None and the protection of
// the session from the other origins.
func TestDashboardOtherSite(t *testing.T) {
	const dashboard = "https://dashboard.other-site.net"
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	helpers.BeforeStart = func(c *setting.Config) {
		c.GetWeb().AccessControlAllowOrigin = dashboard
		c.GetWeb().SessionSameSite = "none"
	}
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	base := helpers.Config.GetWeb().AppURL

	// Preflight of the dashboard.
	req, _ := http.NewRequest(http.MethodOptions, base+"/api/v1/auth/logout", nil)
	req.Header.Set("Origin", dashboard)
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "content-type")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent ||
		resp.Header.Get("Access-Control-Allow-Origin") != dashboard ||
		resp.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("unexpected preflight %d %v", resp.StatusCode, resp.Header)
	}

	// Login from the dashboard: the session cookie is SameSite=None; Secure.
	newUser(t, "carl")
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	post := func(path, origin string, form url.Values) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	resp = post("/api/v1/auth/login", dashboard,
		url.Values{"username": {"carl"}, "password": {"pass"}})
	if resp.StatusCode != 200 || resp.Header.Get("Access-Control-Allow-Origin") != dashboard {
		t.Fatalf("login failed: %d %v", resp.StatusCode, resp.Header)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "MottainaiSession" {
			session = c
		}
	}
	if session == nil || session.SameSite != http.SameSiteNoneMode || !session.Secure || !session.HttpOnly {
		t.Fatalf("unexpected session cookie %+v", session)
	}
	// The test server is http: the jar doesn't send Secure cookies.
	session.Secure = false
	u, _ := url.Parse(base)
	jar.SetCookies(u, []*http.Cookie{session})

	// The session authenticates the reads...
	req, _ = http.NewRequest(http.MethodGet, base+"/api/v1/auth/user", nil)
	req.Header.Set("Origin", dashboard)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("session not accepted: %d", resp.StatusCode)
	}
	// ...but not the changes from another origin (CSRF).
	if resp := post("/api/v1/auth/logout", "https://evil.example", nil); resp.StatusCode != 403 {
		t.Fatalf("expected 403 from another origin, got %d", resp.StatusCode)
	}
	if resp := post("/api/v1/auth/logout", dashboard, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("logout from the dashboard failed: %d", resp.StatusCode)
	}
}
