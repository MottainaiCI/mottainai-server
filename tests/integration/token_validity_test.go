/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/http"
	"strings"
	"testing"
	"time"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestTokenValidity checks the validity of the API tokens (policy of the
// server, expiration, renew) and the renew of the agent tokens.
func TestTokenValidity(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	helpers.BeforeStart = func(c *setting.Config) {
		c.GetWeb().TokenMaxTTL = "90d"
		c.GetWeb().TokenDefaultTTL = "30d"
	}
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	db := helpers.DB
	_, aliceTok := newUser(t, "alice")
	alice := client.NewTokenClient(helpers.Config.GetWeb().AppURL, aliceTok, helpers.Config)

	// Default validity (30d) and limits of the server (90d).
	res, err := client.TokenCreateWithOptions(alice, client.TokenOptions{Name: "ci"})
	if err != nil || res.Data == "" || res.ID == "" {
		t.Fatalf("token not created: %+v %v", res, err)
	}
	key, id := res.Data, res.ID
	if _, err := client.TokenCreateWithOptions(alice, client.TokenOptions{Expires: "never"}); err == nil {
		t.Fatal("a token without expiration must be refused with token_max_ttl")
	}
	if r, err := client.TokenCreateWithOptions(alice, client.TokenOptions{Expires: "120d"}); err == nil && r.Status == "ok" {
		t.Fatal("a token beyond token_max_ttl must be refused")
	}

	list, err := client.TokenList(alice)
	if err != nil {
		t.Fatal(err)
	}
	var created bool
	for _, tk := range list {
		if tk.Key != "" {
			t.Fatal("the list must not return the keys")
		}
		if tk.ID == id {
			created = true
			exp, _ := time.Parse(time.RFC3339, tk.ExpiresAt)
			if tk.Name != "ci" || tk.Expired || tk.KeyHint != "..."+key[len(key)-4:] ||
				exp.Sub(time.Now()) < 29*24*time.Hour || exp.Sub(time.Now()) > 31*24*time.Hour {
				t.Fatalf("unexpected token %+v", tk)
			}
		}
	}
	if !created {
		t.Fatal("token not listed")
	}

	call := func(tok string) int {
		req, _ := http.NewRequest(http.MethodGet, helpers.Config.GetWeb().AppURL+"/api/v1/auth/user", nil)
		req.Header.Set("Authorization", "token "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := call(key); code != 200 {
		t.Fatalf("valid token refused: %d", code)
	}
	if tk, _ := db.Driver.GetToken(id); tk.LastUsed == "" {
		t.Fatal("last usage not updated")
	}

	// Expired token: refused with 401.
	db.Driver.UpdateToken(id, map[string]interface{}{"expires_at": "2020-01-01T00:00:00Z"})
	if code := call(key); code != http.StatusUnauthorized {
		t.Fatalf("expired token: expected 401, got %d", code)
	}
	if code := call("unknown-token"); code != http.StatusUnauthorized {
		t.Fatalf("unknown token: expected 401, got %d", code)
	}

	// Renew (also of an expired token) within the limits.
	if _, err := client.TokenRenew(alice, id, "200d"); err == nil {
		t.Fatal("renew beyond token_max_ttl must be refused")
	}
	tk, err := client.TokenRenew(alice, id, "60d")
	if err != nil || tk.Expired || tk.ExpiresAt == "" || tk.Key != "" {
		t.Fatalf("renew failed: %+v %v", tk, err)
	}
	if code := call(key); code != 200 {
		t.Fatalf("renewed token refused: %d", code)
	}

	// Another user can't renew the token.
	_, bobTok := newUser(t, "bob")
	bob := client.NewTokenClient(helpers.Config.GetWeb().AppURL, bobTok, helpers.Config)
	if _, err := client.TokenRenew(bob, id, "10d"); err == nil {
		t.Fatal("bob must not renew the token of alice")
	}

	// Agent token: expiration changed by the manager of the organization.
	admin, _ := helpers.NewClient()
	at, err := client.AgentTokenCreate(admin, "org-test", client.AgentTokenSpec{Name: "renew", Expires: "1d"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := client.AgentTokenSetExpiration(admin, "org-test", at.ID, "2099-01-01T00:00:00Z")
	if err != nil || r.ExpiresAt != "2099-01-01T00:00:00Z" {
		t.Fatalf("agent token renew failed: %+v %v", r, err)
	}
	r, err = client.AgentTokenSetExpiration(admin, "org-test", at.ID, "never")
	if err != nil || r.ExpiresAt != "" {
		t.Fatalf("agent token without expiration: %+v %v", r, err)
	}
	if _, err := client.AgentTokenSetExpiration(admin, "org-test", at.ID, "bad"); err == nil ||
		!strings.Contains(err.Error(), "invalid") {
		t.Fatalf("expected invalid expiration error, got %v", err)
	}
}
