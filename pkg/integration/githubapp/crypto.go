/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package githubapp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/hkdf"
)

var (
	// ErrNoMasterKey is returned when storage.encryption_key isn't set:
	// the credentials of the apps can't be stored.
	ErrNoMasterKey = errors.New("storage.encryption_key is required by the GitHub Apps")
	// ErrInvalidState is returned for an invalid or expired state.
	ErrInvalidState = errors.New("invalid or expired state")

	errSealed = errors.New("invalid encrypted value")
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Keys derives the keys of the GitHub Apps from the master key.
type Keys struct {
	master []byte
}

// NewKeys creates the keys (nil master: ErrNoMasterKey on use).
func NewKeys(master []byte) *Keys { return &Keys{master: master} }

func (k *Keys) derive(info string) ([]byte, error) {
	if len(k.master) == 0 {
		return nil, ErrNoMasterKey
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, k.master, nil, []byte(info)), key); err != nil {
		return nil, err
	}
	return key, nil
}

// Seal encrypts a credential of an app (AES-256-GCM): the app id and the
// field are bound to the key and to the additional data.
func (k *Keys) Seal(appID, field, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	info := "mottainai-githubapp-v1|" + appID + "|" + field
	key, err := k.derive(info)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := gcm.Seal(nonce, nonce, []byte(value), []byte(info))
	return base64.StdEncoding.EncodeToString(out), nil
}

// Open decrypts a value sealed by Seal.
func (k *Keys) Open(appID, field, sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	info := "mottainai-githubapp-v1|" + appID + "|" + field
	key, err := k.derive(info)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", errSealed
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errSealed
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], []byte(info))
	if err != nil {
		return "", errSealed
	}
	return string(plain), nil
}

// State is the signed state of the browser flows (manifest and
// installation): it binds the flow to the app, the organization and the
// user that started it.
type State struct {
	Kind    string `json:"k"`
	AppID   string `json:"a"`
	OrgID   string `json:"o"`
	UserID  string `json:"u"`
	Expires int64  `json:"e"`
	Nonce   string `json:"n"`
}

// StateTTL is the validity of a state.
const StateTTL = 30 * time.Minute

// SignState returns the state token (payload.signature, base64url).
func (k *Keys) SignState(s State) (string, error) {
	key, err := k.derive("mottainai-githubapp-state-v1")
	if err != nil {
		return "", err
	}
	if s.Expires == 0 {
		s.Expires = time.Now().Add(StateTTL).Unix()
	}
	if s.Nonce == "" {
		b := make([]byte, 12)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		s.Nonce = base64.RawURLEncoding.EncodeToString(b)
	}
	data, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(data)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// VerifyState checks the signature, the kind and the expiration.
func (k *Keys) VerifyState(token, kind string) (*State, error) {
	key, err := k.derive("mottainai-githubapp-state-v1")
	if err != nil {
		return nil, err
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, ErrInvalidState
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidState
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(parts[0]))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return nil, ErrInvalidState
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidState
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil || s.Kind != kind || time.Now().Unix() > s.Expires {
		return nil, ErrInvalidState
	}
	return &s, nil
}
