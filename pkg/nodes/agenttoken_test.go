/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodes

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAgentTokenGenerateParseVerify(t *testing.T) {
	tok, clear, err := GenerateAgentToken("org1", "builders")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(clear, AgentTokenPrefix) || !IsAgentToken(clear) {
		t.Fatalf("invalid token format %s", clear)
	}
	if tok.OrgID != "org1" || tok.Name != "builders" || tok.KeyHash == "" || tok.CreatedTime == "" {
		t.Fatalf("unexpected token %+v", tok)
	}
	if strings.Contains(tok.KeyHash, clear) {
		t.Fatal("the secret is stored in clear")
	}

	id, secret, err := ParseAgentToken(clear)
	if err != nil || id != tok.ID {
		t.Fatalf("parse failed: %s %v", id, err)
	}
	now := time.Now()
	if err := tok.Verify(secret, now); err != nil {
		t.Fatal(err)
	}
	if err := tok.Verify(secret+"x", now); !errors.Is(err, ErrInvalidAgentToken) {
		t.Fatalf("expected invalid, got %v", err)
	}

	// Two tokens never share id or secret.
	tok2, clear2, _ := GenerateAgentToken("org1", "builders")
	if tok2.ID == tok.ID || clear2 == clear {
		t.Fatal("duplicated token")
	}
	if err := tok2.Verify(secret, now); err == nil {
		t.Fatal("secret of another token accepted")
	}

	if pub := tok.Public(); pub.KeyHash != "" || tok.KeyHash == "" {
		t.Fatal("Public() must clear only the copy")
	}
	if m := tok.ToMap(); m["id"] != nil || m["key_hash"] == nil {
		t.Fatalf("unexpected map %+v", m)
	}
	back := NewAgentTokenFromMap(tok.ToMap())
	if back.KeyHash != tok.KeyHash || back.OrgID != tok.OrgID {
		t.Fatalf("unexpected decoded token %+v", back)
	}
}

func TestParseAgentTokenInvalid(t *testing.T) {
	for _, s := range []string{
		"", "token", "mta_", "mta_abc", "mta_abcd_", "mta__secret",
		"mta_zz_secret", "abc_0011_secret",
	} {
		if _, _, err := ParseAgentToken(s); err == nil {
			t.Fatalf("%q: expected error", s)
		}
	}
}

func TestAgentTokenRevokedExpired(t *testing.T) {
	tok, clear, _ := GenerateAgentToken("org1", "x")
	_, secret, _ := ParseAgentToken(clear)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	tok.ExpiresAt = now.Add(time.Hour).Format(time.RFC3339)
	if err := tok.Verify(secret, now); err != nil {
		t.Fatal(err)
	}
	if err := tok.Verify(secret, now.Add(2*time.Hour)); !errors.Is(err, ErrAgentTokenExpired) {
		t.Fatalf("expected expired, got %v", err)
	}
	tok.ExpiresAt = "garbage"
	if err := tok.Verify(secret, now); !errors.Is(err, ErrAgentTokenExpired) {
		t.Fatalf("expected expired, got %v", err)
	}

	tok.ExpiresAt = ""
	tok.Revoked = true
	if err := tok.Verify(secret, now); !errors.Is(err, ErrAgentTokenRevoked) {
		t.Fatalf("expected revoked, got %v", err)
	}
	// A wrong secret is always invalid, also when revoked.
	if err := tok.Verify("wrong", now); !errors.Is(err, ErrInvalidAgentToken) {
		t.Fatalf("expected invalid, got %v", err)
	}
	var nilTok *AgentToken
	if err := nilTok.Verify(secret, now); !errors.Is(err, ErrInvalidAgentToken) {
		t.Fatalf("expected invalid, got %v", err)
	}
}

func TestQueuesConfigValidate(t *testing.T) {
	var q *QueuesConfig
	if err := q.Validate(); err != nil {
		t.Fatal(err)
	}
	invalid := []*QueuesConfig{
		{},
		{Queues: map[string]int{" ": 1}},
		{Queues: map[string]int{"a": -1}},
		{Queues: map[string]int{"a": 1}, Concurrency: -1},
	}
	for i, c := range invalid {
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d: expected error", i)
		}
	}
	if err := (&QueuesConfig{Queues: map[string]int{"a": 0}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestNodeApplyQueuesPrecedence(t *testing.T) {
	n := &Node{
		AgentQueues:      map[string]int{"docker": 2},
		AgentConcurrency: 4,
	}

	n.ApplyQueues(nil)
	if n.QueuesSource != QueuesFromAgent || n.Queues["docker"] != 2 || n.Concurrency != 4 {
		t.Fatalf("agent config not applied: %+v", n)
	}
	// The effective queues are a copy.
	n.Queues["docker"] = 10
	if n.AgentQueues["docker"] != 2 {
		t.Fatal("effective queues share the agent map")
	}

	tok := &AgentToken{QueuesOverride: &QueuesConfig{Queues: map[string]int{"lxd": 1}, Concurrency: 2}}
	n.ApplyQueues(tok)
	if n.QueuesSource != QueuesFromToken || n.HasQueue("docker") || n.Queues["lxd"] != 1 || n.Concurrency != 2 {
		t.Fatalf("token override not applied: %+v", n)
	}

	n.QueuesOverride = &QueuesConfig{Queues: map[string]int{"kvm": 3}}
	n.ApplyQueues(tok)
	if n.QueuesSource != QueuesFromNode || !n.HasQueue("kvm") || n.HasQueue("lxd") {
		t.Fatalf("node override not applied: %+v", n)
	}
	// Without concurrency in the override the agent value is used.
	if n.Concurrency != 4 {
		t.Fatalf("expected the agent concurrency, got %d", n.Concurrency)
	}

	n.QueuesOverride = nil
	n.ApplyQueues(&AgentToken{})
	if n.QueuesSource != QueuesFromAgent || !n.HasQueue("docker") {
		t.Fatalf("agent config not restored: %+v", n)
	}
}

func TestNodeDocIDAndMap(t *testing.T) {
	if NodeDocID("t1", "n1") == NodeDocID("t2", "n1") || NodeDocID("t1", "n1") != NodeDocID("t1", "n1") {
		t.Fatal("unexpected node doc id")
	}
	n := Node{ID: "x", NodeID: "n1", TokenID: "t1", OrgID: "o1", Queues: map[string]int{"a": 1}}
	m := n.ToMap()
	if _, ok := m["ID"]; ok {
		t.Fatal("the id must not be stored")
	}
	m["id"] = "x"
	back := NewNodeFromMap(m)
	if back.ID != "x" || back.TokenID != "t1" || back.Queues["a"] != 1 {
		t.Fatalf("unexpected node %+v", back)
	}
}
