/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storagecrypt

// Secrets delivery
//
// The secrets requested by a task are delivered to the agent with the
// session key negotiated by the handshake (see handshake.go). The
// payload (JSON list of SecretValue) is sealed with AES-256-GCM:
//
//	key  = HKDF-SHA256(ikm = session key, salt = random 16 bytes,
//	                   info = "mottainai-secrets-v1|" + task id)  (32 bytes)
//	data = version 0x01 (1) | salt (16) | nonce (12) | ciphertext+tag
//	aad  = "mottainai-secrets-v1|" + task id | version | salt
//
// The task id is bound to the key and to the additional data: a payload
// of another task can't be opened.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"

	"golang.org/x/crypto/hkdf"
)

const (
	// SecretsScheme is the scheme of the sealed secrets payload.
	SecretsScheme = "hkdf-sha256-aes256gcm-v1"

	secretsInfo            = "mottainai-secrets-v1|"
	secretsVersion    byte = 1
	secretsKeyLength       = 32
	secretsHeaderSize      = 1 + SaltSize + NonceSize
	// maxSecretsPayload is the max size of a sealed payload accepted.
	maxSecretsPayload = 4 * 1024 * 1024

	// MaskReplacement replaces the secret values in the task output.
	MaskReplacement = "***"
	// MaskMinLength is the minimal length of a value to mask: shorter
	// values would hide too much output.
	MaskMinLength = 4
	// maskMinLineLength is the minimal length of the single lines of a
	// multi-line value (e.g. a private key) masked separately.
	maskMinLineLength = 8
)

var ErrSecretsPayload = errors.New("storagecrypt: invalid secrets payload")

// SecretValue is a secret delivered to the agent.
type SecretValue struct {
	Name string `json:"name"`
	// Exactly one of Env/File for the secrets declared by the task.
	Env  string `json:"env,omitempty"`
	File string `json:"file,omitempty"`
	// GitAuth marks the credentials used to clone the task source
	// (the secret referenced by the task privkey field).
	GitAuth bool   `json:"git_auth,omitempty"`
	Value   []byte `json:"value"`
}

// SecretsResponse is the response of POST /api/tasks/:id/secrets.
type SecretsResponse struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Scheme string `json:"scheme,omitempty"`
	// Sealed payload (base64).
	Payload string `json:"payload,omitempty"`
	// Warnings for the task output (never values).
	Warnings []string `json:"warnings,omitempty"`
}

// WipeSecrets zeroes the values of the secrets.
func WipeSecrets(s []SecretValue) {
	for i := range s {
		wipe(s[i].Value)
		s[i].Value = nil
	}
}

func secretsAEAD(secret, salt []byte, taskID string) (cipher.AEAD, error) {
	if len(secret) == 0 {
		return nil, errors.New("storagecrypt: key wiped")
	}
	dk := make([]byte, secretsKeyLength)
	defer wipe(dk)
	if _, err := io.ReadFull(hkdf.New(sha256.New, secret, salt, []byte(secretsInfo+taskID)), dk); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(dk)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func secretsAAD(taskID string, header []byte) []byte {
	aad := make([]byte, 0, len(secretsInfo)+len(taskID)+len(header))
	aad = append(aad, secretsInfo...)
	aad = append(aad, taskID...)
	return append(aad, header[:1+SaltSize]...)
}

// SealSecrets seals the secrets of the task with a key derived from the
// session key.
func (k *Key) SealSecrets(taskID string, secrets []SecretValue) ([]byte, error) {
	if taskID == "" {
		return nil, errors.New("storagecrypt: missing task id")
	}
	if secrets == nil {
		secrets = []SecretValue{}
	}
	plain, err := json.Marshal(secrets)
	if err != nil {
		return nil, err
	}
	defer wipe(plain)

	header := make([]byte, secretsHeaderSize)
	header[0] = secretsVersion
	rnd, err := randomBytes(SaltSize + NonceSize)
	if err != nil {
		return nil, err
	}
	copy(header[1:], rnd)
	aead, err := secretsAEAD(k.secret, header[1:1+SaltSize], taskID)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(header)+len(plain)+aead.Overhead())
	out = append(out, header...)
	return aead.Seal(out, header[1+SaltSize:], plain, secretsAAD(taskID, header)), nil
}

// OpenSecrets opens the payload sealed by SealSecrets. The caller must
// wipe the values (WipeSecrets) when they aren't needed anymore.
func (k *Key) OpenSecrets(taskID string, data []byte) ([]SecretValue, error) {
	if len(data) < secretsHeaderSize+tagSize || len(data) > maxSecretsPayload ||
		data[0] != secretsVersion {
		return nil, ErrSecretsPayload
	}
	aead, err := secretsAEAD(k.secret, data[1:1+SaltSize], taskID)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, data[1+SaltSize:secretsHeaderSize], data[secretsHeaderSize:],
		secretsAAD(taskID, data[:secretsHeaderSize]))
	if err != nil {
		return nil, ErrAuth
	}
	defer wipe(plain)
	ans := []SecretValue{}
	if err := json.Unmarshal(plain, &ans); err != nil {
		WipeSecrets(ans)
		return nil, ErrSecretsPayload
	}
	return ans, nil
}

// Masker replaces the secret values in the output of the tasks.
type Masker struct {
	mu     sync.RWMutex
	values []string
}

// NewMasker returns a masker for the values. The values shorter than
// MaskMinLength are ignored. The single lines of the multi-line values
// are masked too (the output is often reported line by line).
func NewMasker(values ...[]byte) *Masker {
	m := &Masker{}
	seen := map[string]bool{}
	add := func(v string, min int) {
		if len(v) >= min && !seen[v] {
			seen[v] = true
			m.values = append(m.values, v)
		}
	}
	for _, v := range values {
		s := string(v)
		add(s, MaskMinLength)
		if strings.ContainsAny(s, "\r\n") {
			for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
				add(strings.TrimSpace(l), maskMinLineLength)
			}
		}
	}
	// Longest first: a value that contains another is masked entirely.
	sort.Slice(m.values, func(i, j int) bool { return len(m.values[i]) > len(m.values[j]) })
	return m
}

// Mask returns the string with every secret value replaced by
// MaskReplacement.
func (m *Masker) Mask(s string) string {
	if m == nil {
		return s
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, v := range m.values {
		if strings.Contains(s, v) {
			s = strings.ReplaceAll(s, v, MaskReplacement)
		}
	}
	return s
}

// Len returns the number of values masked.
func (m *Masker) Len() int {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.values)
}

// Wipe drops the values. Go strings can't be zeroed: the references
// are dropped so that the memory can be reclaimed.
func (m *Masker) Wipe() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.values = nil
	m.mu.Unlock()
}
