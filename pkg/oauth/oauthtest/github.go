/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package oauthtest contains a fake GitHub (OAuth App and API) for the
// tests.
package oauthtest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
)

// GitHub is a fake GitHub: the authorization endpoint is simulated by
// Authorize, the token endpoint checks client credentials, code and PKCE
// verifier, the API returns the user of the token.
type GitHub struct {
	*httptest.Server
	ClientID     string
	ClientSecret string
	UserID       int64
	Login        string

	mu sync.Mutex
	// code -> code_challenge
	codes map[string]string
}

func NewGitHub(clientID, clientSecret string, userID int64, login string) *GitHub {
	g := &GitHub{
		ClientID: clientID, ClientSecret: clientSecret,
		UserID: userID, Login: login,
		codes: map[string]string{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/login/oauth/access_token", g.token)
	mux.HandleFunc("/api/user", g.user)
	g.Server = httptest.NewServer(mux)
	return g
}

// URL of the web endpoints and of the API.
func (g *GitHub) WebURL() string { return g.Server.URL }
func (g *GitHub) APIURL() string { return g.Server.URL + "/api/" }

// Authorize simulates the consent of the user on the authorization URL:
// it returns code and state of the redirect.
func (g *GitHub) Authorize(authURL string) (code, state string, err error) {
	u, err := url.Parse(authURL)
	if err != nil {
		return "", "", err
	}
	q := u.Query()
	code = "code-" + q.Get("state")[:8]
	g.mu.Lock()
	g.codes[code] = q.Get("code_challenge")
	g.mu.Unlock()
	return code, q.Get("state"), nil
}

func (g *GitHub) token(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	fail := func(e string) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"error": e})
	}
	if r.Form.Get("client_id") != g.ClientID || r.Form.Get("client_secret") != g.ClientSecret {
		fail("incorrect_client_credentials")
		return
	}
	code := r.Form.Get("code")
	g.mu.Lock()
	challenge, ok := g.codes[code]
	delete(g.codes, code)
	g.mu.Unlock()
	if !ok {
		fail("bad_verification_code")
		return
	}
	sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
		fail("invalid_code_verifier")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"access_token": "token-" + code, "token_type": "bearer", "scope": "read:user",
	})
}

func (g *GitHub) user(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Get("Authorization")) < len("Bearer token-") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id": g.UserID, "login": g.Login, "avatar_url": "https://avatars.example/u",
	})
}
