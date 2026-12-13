/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storagecrypt

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	helpers_security "github.com/MottainaiCI/lxd-compose/pkg/helpers/security"
	"golang.org/x/crypto/hkdf"
)

const (
	// HeaderTicket is the header with the ticket sent by the agent on
	// the encrypted downloads.
	HeaderTicket = "X-Mottainai-Storage-Ticket"

	// SessionKeyLength is the length of the session key.
	SessionKeyLength = 64
	// HandshakeNonceSize is the size of client and server nonces.
	HandshakeNonceSize = 32

	hkdfInfo = "mottainai-storage-v1|"
)

var (
	ErrTicketInvalid = errors.New("storagecrypt: invalid ticket")
	ErrTicketExpired = errors.New("storagecrypt: ticket expired")
	ErrTicketTask    = errors.New("storagecrypt: ticket of another task")
	ErrTicketAgent   = errors.New("storagecrypt: ticket of another agent")
)

// HandshakeRequest is the body of POST /api/tasks/:id/storage_key.
type HandshakeRequest struct {
	// Ephemeral X25519 public key of the agent (base64).
	PublicKey string `json:"public_key"`
	// Random nonce of the agent (base64).
	Nonce string `json:"nonce,omitempty"`
	// Schemes supported by the agent.
	Schemes []string `json:"schemes,omitempty"`
}

// HandshakeResponse is the response of the handshake.
type HandshakeResponse struct {
	Status    string     `json:"status"`
	Error     string     `json:"error,omitempty"`
	Scheme    string     `json:"scheme,omitempty"`
	PublicKey string     `json:"public_key,omitempty"`
	Nonce     string     `json:"nonce,omitempty"`
	Ticket    string     `json:"ticket,omitempty"`
	Expires   int64      `json:"expires,omitempty"` // unix time
	DKA       DKAOptions `json:"dka"`
	ChunkSize int        `json:"chunk_size,omitempty"`
}

// DeriveSessionKey derives the session key from the ECDH shared secret.
func DeriveSessionKey(shared, clientNonce, serverNonce []byte, taskID string) ([]byte, error) {
	salt := make([]byte, 0, len(clientNonce)+len(serverNonce))
	salt = append(salt, clientNonce...)
	salt = append(salt, serverNonce...)
	key := make([]byte, SessionKeyLength)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, salt, []byte(hkdfInfo+taskID)), key); err != nil {
		return nil, err
	}
	return key, nil
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := io.ReadFull(rand.Reader, b)
	return b, err
}

// ClientHandshake is the agent side of the handshake.
type ClientHandshake struct {
	priv  *ecdh.PrivateKey
	nonce []byte
}

// NewClientHandshake generates the ephemeral key pair and the nonce.
func NewClientHandshake() (*ClientHandshake, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	nonce, err := randomBytes(HandshakeNonceSize)
	if err != nil {
		return nil, err
	}
	return &ClientHandshake{priv: priv, nonce: nonce}, nil
}

// Request returns the body to send to the server.
func (c *ClientHandshake) Request() HandshakeRequest {
	return HandshakeRequest{
		PublicKey: base64.StdEncoding.EncodeToString(c.priv.PublicKey().Bytes()),
		Nonce:     base64.StdEncoding.EncodeToString(c.nonce),
		Schemes:   []string{Scheme},
	}
}

// Finish derives the session key from the server response. The
// private key is discarded: Finish can be called only once.
func (c *ClientHandshake) Finish(resp *HandshakeResponse, taskID string) (*Key, error) {
	if c.priv == nil {
		return nil, errors.New("storagecrypt: handshake already completed")
	}
	priv := c.priv
	c.priv = nil
	if resp.Scheme != Scheme {
		return nil, fmt.Errorf("unsupported encryption scheme %q", resp.Scheme)
	}
	if resp.Ticket == "" {
		return nil, errors.New("storagecrypt: no ticket received")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(resp.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("invalid server public key: %w", err)
	}
	pub, err := ecdh.X25519().NewPublicKey(pubBytes)
	if err != nil {
		return nil, fmt.Errorf("invalid server public key: %w", err)
	}
	serverNonce, err := base64.StdEncoding.DecodeString(resp.Nonce)
	if err != nil || len(serverNonce) != HandshakeNonceSize {
		return nil, errors.New("invalid server nonce")
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return nil, err
	}
	defer wipe(shared)
	secret, err := DeriveSessionKey(shared, c.nonce, serverNonce, taskID)
	if err != nil {
		return nil, err
	}
	defer wipe(secret)
	k, err := NewKey(secret, resp.DKA)
	if err != nil {
		return nil, err
	}
	k.ticket = resp.Ticket
	return k, nil
}

// ServerHandshake is the server side: it generates the ephemeral key
// pair and nonce, derives the session key and returns it with the
// server public key and nonce. The server private key is discarded.
func ServerHandshake(req *HandshakeRequest, taskID string) (secret, serverPub, serverNonce []byte, err error) {
	clientPubBytes, err := base64.StdEncoding.DecodeString(req.PublicKey)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("invalid public key: %w", err)
	}
	clientPub, err := ecdh.X25519().NewPublicKey(clientPubBytes)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("invalid public key: %w", err)
	}
	var clientNonce []byte
	if req.Nonce != "" {
		clientNonce, err = base64.StdEncoding.DecodeString(req.Nonce)
		if err != nil || len(clientNonce) > 1024 {
			return nil, nil, nil, errors.New("invalid nonce")
		}
	}
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	shared, err := priv.ECDH(clientPub)
	if err != nil {
		return nil, nil, nil, err
	}
	defer wipe(shared)
	serverNonce, err = randomBytes(HandshakeNonceSize)
	if err != nil {
		return nil, nil, nil, err
	}
	secret, err = DeriveSessionKey(shared, clientNonce, serverNonce, taskID)
	if err != nil {
		return nil, nil, nil, err
	}
	return secret, priv.PublicKey().Bytes(), serverNonce, nil
}

// Ticket contains the session key of a task. It's sealed with the
// server master key and kept by the agent. It's bound to the node and
// to the organization of the agent that ran the handshake.
type Ticket struct {
	TaskID  string `json:"task_id"`
	NodeID  string `json:"node_id,omitempty"`
	OrgID   string `json:"org_id,omitempty"`
	Key     []byte `json:"key"`
	Expires int64  `json:"expires"` // unix time
}

// Wipe zeroes the key.
func (t *Ticket) Wipe() { wipe(t.Key) }

// CheckAgent verifies that the ticket has been issued to the agent
// node of the organization. A ticket without node or organization is
// never valid for an agent.
func (t *Ticket) CheckAgent(nodeID, orgID string) error {
	if t.NodeID == "" || t.OrgID == "" || t.NodeID != nodeID || t.OrgID != orgID {
		return ErrTicketAgent
	}
	return nil
}

// SealTicket seals the ticket with the master key (lxd-compose
// helpers: Argon2id + AES-256-GCM) and returns it base64 encoded.
func SealTicket(master []byte, opts DKAOptions, t *Ticket) (string, error) {
	data, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	defer wipe(data)
	enc, err := helpers_security.Encrypt(data, master, opts.DKAOpts())
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(enc), nil
}

// OpenTicket opens a ticket and checks the task and the expiry.
func OpenTicket(master []byte, opts DKAOptions, ticket, taskID string, now time.Time) (*Ticket, error) {
	enc, err := base64.StdEncoding.DecodeString(ticket)
	if err != nil || len(enc) == 0 || len(enc) > 4096 {
		return nil, ErrTicketInvalid
	}
	data, err := helpers_security.Decrypt(enc, master, opts.DKAOpts())
	if err != nil {
		return nil, ErrTicketInvalid
	}
	defer wipe(data)
	t := &Ticket{}
	if err := json.Unmarshal(data, t); err != nil || len(t.Key) < MinKeyLength {
		t.Wipe()
		return nil, ErrTicketInvalid
	}
	if t.TaskID != taskID {
		t.Wipe()
		return nil, ErrTicketTask
	}
	if now.Unix() >= t.Expires {
		t.Wipe()
		return nil, ErrTicketExpired
	}
	return t, nil
}
