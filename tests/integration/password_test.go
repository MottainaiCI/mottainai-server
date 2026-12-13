/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"net/http"
	"strings"
	"testing"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"
)

// TestChangePassword checks the change of the password of a simple user.
func TestChangePassword(t *testing.T) {
	t.Cleanup(func() {
		if err := helpers.CleanDB(); err != nil {
			t.Error(err)
		}
	})
	if err := helpers.StartServer(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	base := helpers.Config.GetWeb().AppURL
	// newUser creates the user carl with password "pass".
	_, carlTok := newUser(t, "carl")
	carl := client.NewTokenClient(base, carlTok, helpers.Config)

	put := func(tok, body string) int {
		req, _ := http.NewRequest(http.MethodPut, base+"/api/v1/auth/password", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	auth := "token " + carlTok
	for body, exp := range map[string]int{
		`{"current_password":"wrong","password":"newpassword1"}`:                                http.StatusForbidden,
		`{"current_password":"pass","password":"short"}`:                                        http.StatusUnprocessableEntity,
		`{"current_password":"pass","password":"newpassword1","password_confirm":"other12345"}`: http.StatusBadRequest,
		`{"password":"newpassword1"}`:                                                           http.StatusUnprocessableEntity,
	} {
		if code := put(auth, body); code != exp {
			t.Errorf("%s: expected %d got %d", body, exp, code)
		}
	}
	if code := put("", `{"current_password":"pass","password":"newpassword1"}`); code != http.StatusForbidden {
		t.Errorf("anonymous: expected 403 got %d", code)
	}
	agentAuth := "Agent " + helpers.AgentToken
	if code := put(agentAuth, `{"current_password":"pass","password":"newpassword1"}`); code != http.StatusForbidden &&
		code != http.StatusUnauthorized {
		t.Errorf("agent: expected refused, got %d", code)
	}

	// Change with the client (simple user, not superadmin).
	if err := client.ChangePassword(carl, "pass", "newpassword1"); err != nil {
		t.Fatal(err)
	}
	basic := func(pass string) int {
		req, _ := http.NewRequest(http.MethodGet, base+"/api/v1/auth/user", nil)
		req.SetBasicAuth("carl", pass)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := basic("newpassword1"); code != 200 {
		t.Fatalf("new password refused: %d", code)
	}
	if code := basic("pass"); code == 200 {
		t.Fatal("the old password must not work")
	}
	if err := client.ChangePassword(carl, "pass", "another12345"); err == nil {
		t.Fatal("the old password must not change the password")
	}
}
