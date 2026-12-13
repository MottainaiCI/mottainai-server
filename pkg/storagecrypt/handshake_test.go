/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storagecrypt

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

// handshake runs both sides and returns agent key and server secret.
func handshake(t *testing.T, taskID string) (*Key, []byte, *HandshakeResponse) {
	t.Helper()
	c, err := NewClientHandshake()
	if err != nil {
		t.Fatal(err)
	}
	req := c.Request()
	secret, pub, nonce, err := ServerHandshake(&req, taskID)
	if err != nil {
		t.Fatal(err)
	}
	resp := &HandshakeResponse{
		Status:    "ok",
		Scheme:    Scheme,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		Nonce:     base64.StdEncoding.EncodeToString(nonce),
		Ticket:    "ticket",
		DKA:       fastOpts,
	}
	k, err := c.Finish(resp, taskID)
	if err != nil {
		t.Fatal(err)
	}
	return k, secret, resp
}

func TestHandshakeKeyAgreement(t *testing.T) {
	k, secret, _ := handshake(t, "task1")
	if len(secret) != SessionKeyLength || !bytes.Equal(k.secret, secret) {
		t.Fatal("agent and server must derive the same key")
	}
	if k.Ticket() != "ticket" {
		t.Fatal("ticket not kept")
	}
	// Files encrypted by the server with its copy are decrypted by the agent.
	sk, _ := NewKey(secret, fastOpts)
	got, err := open(k, seal(t, sk, []byte("data"), 4))
	if err != nil || string(got) != "data" {
		t.Fatalf("decrypt: %v", err)
	}

	// New handshake -> new key.
	k2, _, _ := handshake(t, "task1")
	if bytes.Equal(k.secret, k2.secret) {
		t.Fatal("two handshakes must give different keys")
	}
}

func TestDeriveSessionKey(t *testing.T) {
	shared := bytes.Repeat([]byte{1}, 32)
	cn := bytes.Repeat([]byte{2}, HandshakeNonceSize)
	sn := bytes.Repeat([]byte{3}, HandshakeNonceSize)
	k1, _ := DeriveSessionKey(shared, cn, sn, "task1")
	if k2, _ := DeriveSessionKey(shared, cn, sn, "task1"); !bytes.Equal(k1, k2) {
		t.Fatal("same inputs must derive the same key")
	}
	if k2, _ := DeriveSessionKey(shared, cn, bytes.Repeat([]byte{4}, HandshakeNonceSize), "task1"); bytes.Equal(k1, k2) {
		t.Fatal("different server nonce must derive a different key")
	}
	if k2, _ := DeriveSessionKey(shared, bytes.Repeat([]byte{5}, HandshakeNonceSize), sn, "task1"); bytes.Equal(k1, k2) {
		t.Fatal("different client nonce must derive a different key")
	}
	if k2, _ := DeriveSessionKey(shared, cn, sn, "task2"); bytes.Equal(k1, k2) {
		t.Fatal("different task must derive a different key")
	}
}

func TestHandshakeErrors(t *testing.T) {
	c, _ := NewClientHandshake()
	req := c.Request()

	bad := req
	bad.PublicKey = base64.StdEncoding.EncodeToString([]byte("short"))
	if _, _, _, err := ServerHandshake(&bad, "task1"); err == nil {
		t.Fatal("invalid public key accepted")
	}
	bad = req
	bad.PublicKey = "%%%"
	if _, _, _, err := ServerHandshake(&bad, "task1"); err == nil {
		t.Fatal("invalid base64 accepted")
	}

	_, pub, nonce, _ := ServerHandshake(&req, "task1")
	resp := &HandshakeResponse{Scheme: "age-x25519", Ticket: "t", DKA: fastOpts,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		Nonce:     base64.StdEncoding.EncodeToString(nonce)}
	if _, err := c.Finish(resp, "task1"); err == nil {
		t.Fatal("unsupported scheme accepted")
	}
	// The private key is discarded after the first Finish.
	resp.Scheme = Scheme
	if _, err := c.Finish(resp, "task1"); err == nil {
		t.Fatal("second Finish accepted")
	}

	// The key derived for another task id doesn't match.
	c, _ = NewClientHandshake()
	req = c.Request()
	secret, pub, nonce, _ := ServerHandshake(&req, "task1")
	resp.PublicKey = base64.StdEncoding.EncodeToString(pub)
	resp.Nonce = base64.StdEncoding.EncodeToString(nonce)
	k, err := c.Finish(resp, "task2")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(k.secret, secret) {
		t.Fatal("task id must be bound to the key")
	}
}

func TestTicket(t *testing.T) {
	master, _ := GenerateKey(DefaultKeyLength)
	key, _ := GenerateKey(SessionKeyLength)
	now := time.Now()
	tk := &Ticket{TaskID: "task1", Key: key, Expires: now.Add(time.Hour).Unix()}
	sealed, err := SealTicket(master, fastOpts, tk)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(sealed), []byte(base64.StdEncoding.EncodeToString(key))) {
		t.Fatal("plain key in the ticket")
	}

	got, err := OpenTicket(master, fastOpts, sealed, "task1", now)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Key, key) || got.TaskID != "task1" {
		t.Fatal("ticket content mismatch")
	}

	if _, err := OpenTicket(master, fastOpts, sealed, "task2", now); !errors.Is(err, ErrTicketTask) {
		t.Fatalf("wrong task: %v", err)
	}
	if _, err := OpenTicket(master, fastOpts, sealed, "task1", now.Add(2*time.Hour)); !errors.Is(err, ErrTicketExpired) {
		t.Fatalf("expired: %v", err)
	}

	raw, _ := base64.StdEncoding.DecodeString(sealed)
	raw[len(raw)-3] ^= 0x01
	if _, err := OpenTicket(master, fastOpts, base64.StdEncoding.EncodeToString(raw), "task1", now); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("tampered: %v", err)
	}
	other, _ := GenerateKey(DefaultKeyLength)
	if _, err := OpenTicket(other, fastOpts, sealed, "task1", now); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("wrong master: %v", err)
	}
	for _, bad := range []string{"", "%%%", "AAAA"} {
		if _, err := OpenTicket(master, fastOpts, bad, "task1", now); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("garbage %q: %v", bad, err)
		}
	}
}
