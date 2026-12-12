/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package token

import (
	"errors"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

func TestParseExpires(t *testing.T) {
	for in, exp := range map[string]string{
		"":                     "",
		"90d":                  "2027-03-07T10:00:00Z",
		"720h":                 "2027-01-06T10:00:00Z",
		"2027-01-01T00:00:00Z": "2027-01-01T00:00:00Z",
	} {
		got, err := ParseExpires(in, now)
		if err != nil || got != exp {
			t.Errorf("%q: got %q %v expected %q", in, got, err, exp)
		}
	}
	for _, in := range []string{"x", "0d", "-1h", "2020-01-01T00:00:00Z", "10"} {
		if _, err := ParseExpires(in, now); !errors.Is(err, ErrInvalidExpiration) {
			t.Errorf("%q: expected ErrInvalidExpiration, got %v", in, err)
		}
	}
}

func TestPolicy(t *testing.T) {
	cases := []struct {
		policy    Policy
		requested string
		exp       string
		fail      bool
	}{
		// No limits
		{Policy{}, "", "", false},
		{Policy{}, "never", "", false},
		{Policy{}, "30d", "2027-01-06T10:00:00Z", false},
		// Default validity
		{Policy{DefaultTTL: "30d"}, "", "2027-01-06T10:00:00Z", false},
		{Policy{DefaultTTL: "30d"}, "never", "", false},
		// Max validity: default = max, never and longer refused
		{Policy{MaxTTL: "90d"}, "", "2027-03-07T10:00:00Z", false},
		{Policy{MaxTTL: "90d"}, "30d", "2027-01-06T10:00:00Z", false},
		{Policy{MaxTTL: "90d"}, "91d", "", true},
		{Policy{MaxTTL: "90d"}, "never", "", true},
		{Policy{DefaultTTL: "7d", MaxTTL: "90d"}, "", "2026-12-14T10:00:00Z", false},
	}
	for i, c := range cases {
		got, err := c.policy.Expiration(c.requested, now)
		if c.fail {
			if !errors.Is(err, ErrInvalidExpiration) {
				t.Errorf("case %d: expected error, got %q %v", i, got, err)
			}
			continue
		}
		if err != nil || got != c.exp {
			t.Errorf("case %d: got %q %v expected %q", i, got, err, c.exp)
		}
	}
	if err := (Policy{MaxTTL: "x"}).Validate(); err == nil {
		t.Error("expected error with an invalid max ttl")
	}
}

func TestTokenValidity(t *testing.T) {
	tk := Token{ID: "1", Key: "abcdef123456", ExpiresAt: "2026-12-07T09:59:59Z"}
	if !tk.IsExpired(now) {
		t.Fatal("token must be expired")
	}
	p := tk.Public(now)
	if p.Key != "" || p.KeyHint != "...3456" || !p.Expired {
		t.Fatalf("unexpected public token %+v", p)
	}
	tk.ExpiresAt = ""
	if tk.IsExpired(now) {
		t.Fatal("token without expiration must be valid")
	}
	// The computed fields aren't stored.
	m := tk.ToMap()
	if _, ok := m["-"]; ok {
		t.Fatal("computed fields must not be stored")
	}
	if m["key"] != "abcdef123456" {
		t.Fatal("the key must be stored")
	}
}
