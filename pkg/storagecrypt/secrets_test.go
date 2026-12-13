/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storagecrypt

import (
	"bytes"
	"errors"
	"testing"
)

func testSecrets() []SecretValue {
	return []SecretValue{
		{Name: "token", Env: "API_TOKEN", Value: []byte("s3cr3t-value")},
		{Name: "key", File: "ssh/id_ed25519", Value: []byte("-----BEGIN KEY-----\nAAAABBBBCCCC\n-----END KEY-----\n")},
		{Name: "git", GitAuth: true, Value: []byte("auth:user:pass")},
	}
}

func TestSealOpenSecrets(t *testing.T) {
	server := newTestKey(t, fastOpts)
	agent, err := NewKey(server.secret, fastOpts)
	if err != nil {
		t.Fatal(err)
	}
	in := testSecrets()
	sealed, err := server.SealSecrets("task1", in)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range in {
		if bytes.Contains(sealed, s.Value) {
			t.Fatal("value in clear in the sealed payload")
		}
	}
	out, err := agent.OpenSecrets("task1", sealed)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(in) {
		t.Fatalf("unexpected secrets %d", len(out))
	}
	for i := range in {
		if out[i].Name != in[i].Name || out[i].Env != in[i].Env || out[i].File != in[i].File ||
			out[i].GitAuth != in[i].GitAuth || !bytes.Equal(out[i].Value, in[i].Value) {
			t.Fatalf("secret %d mismatch: %+v", i, out[i])
		}
	}
	WipeSecrets(out)
	for _, s := range out {
		if s.Value != nil {
			t.Fatal("value not wiped")
		}
	}

	// Two seals of the same payload differ (random salt/nonce).
	sealed2, _ := server.SealSecrets("task1", in)
	if bytes.Equal(sealed, sealed2) {
		t.Fatal("sealed payloads must differ")
	}

	// Empty list.
	empty, err := server.SealSecrets("task1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := agent.OpenSecrets("task1", empty); err != nil || len(out) != 0 {
		t.Fatalf("unexpected empty open: %v %v", out, err)
	}
}

func TestOpenSecretsErrors(t *testing.T) {
	server := newTestKey(t, fastOpts)
	sealed, err := server.SealSecrets("task1", testSecrets())
	if err != nil {
		t.Fatal(err)
	}

	// Wrong task id.
	if _, err := server.OpenSecrets("task2", sealed); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error for another task: %v", err)
	}
	// Wrong key (another handshake).
	other := newTestKey(t, fastOpts)
	if _, err := other.OpenSecrets("task1", sealed); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error with another key: %v", err)
	}
	// Tampered: every position of header and ciphertext.
	for _, pos := range []int{1, 1 + SaltSize, secretsHeaderSize, len(sealed) - 1} {
		bad := append([]byte(nil), sealed...)
		bad[pos] ^= 0x01
		if _, err := server.OpenSecrets("task1", bad); err == nil {
			t.Fatalf("tampered payload at %d accepted", pos)
		}
	}
	// Bad version / truncated.
	bad := append([]byte(nil), sealed...)
	bad[0] = 9
	if _, err := server.OpenSecrets("task1", bad); !errors.Is(err, ErrSecretsPayload) {
		t.Fatalf("expected payload error: %v", err)
	}
	if _, err := server.OpenSecrets("task1", sealed[:10]); !errors.Is(err, ErrSecretsPayload) {
		t.Fatalf("expected payload error: %v", err)
	}
	if _, err := server.OpenSecrets("task1", sealed[:len(sealed)-1]); err == nil {
		t.Fatal("truncated payload accepted")
	}
	// Wiped key.
	server.Wipe()
	if _, err := server.SealSecrets("task1", testSecrets()); err == nil {
		t.Fatal("wiped key used")
	}
	if _, err := server.SealSecrets("", testSecrets()); err == nil {
		t.Fatal("missing task id accepted")
	}
}

func TestMasker(t *testing.T) {
	m := NewMasker([]byte("abc"), []byte("s3cr3t"), []byte("s3cr3t-long"),
		[]byte("-----BEGIN KEY-----\nAAAABBBBCCCC\nxy\n"))
	cases := map[string]string{
		"token=s3cr3t done":           "token=*** done",
		"long s3cr3t-long":            "long ***",
		"abc is too short":            "abc is too short",
		"line AAAABBBBCCCC only":      "line *** only",
		"xy short line not masked":    "xy short line not masked",
		"s3cr3ts3cr3t":                "******",
		"no secrets here":             "no secrets here",
		"-----BEGIN KEY----- printed": "*** printed",
	}
	for in, exp := range cases {
		if got := m.Mask(in); got != exp {
			t.Errorf("Mask(%q) = %q, expected %q", in, got, exp)
		}
	}
	var nilMasker *Masker
	if nilMasker.Mask("s3cr3t") != "s3cr3t" || nilMasker.Len() != 0 {
		t.Fatal("nil masker must be a no-op")
	}
	m.Wipe()
	if m.Mask("s3cr3t") != "s3cr3t" || m.Len() != 0 {
		t.Fatal("wiped masker must be a no-op")
	}
}

func TestTicketCheckAgent(t *testing.T) {
	tk := &Ticket{TaskID: "t", NodeID: "n1", OrgID: "o1"}
	if err := tk.CheckAgent("n1", "o1"); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"n2", "o1"}, {"n1", "o2"}, {"", ""}} {
		if err := tk.CheckAgent(c[0], c[1]); !errors.Is(err, ErrTicketAgent) {
			t.Fatalf("expected agent error for %v", c)
		}
	}
	if err := (&Ticket{TaskID: "t"}).CheckAgent("", ""); !errors.Is(err, ErrTicketAgent) {
		t.Fatal("unbound ticket accepted")
	}
}
