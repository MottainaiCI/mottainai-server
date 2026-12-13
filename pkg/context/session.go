/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/http"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/gorilla/sessions"
)

// SessionCookieName is the name of the session cookie.
const SessionCookieName = "MottainaiSession"

// MinSessionKeyLength is the minimal length of web.session_key.
const MinSessionKeyLength = 32

// SessionStore stores the sessions in cookies signed (HMAC-SHA256) and
// encrypted (AES-256): the server is stateless and the sessions work
// with more instances sharing the same key.
type SessionStore struct {
	store *sessions.CookieStore
	// Generated is true when the key was generated at start.
	Generated bool
}

// NewSessionStore creates the store with the key of web.session_key (a
// random key when empty).
func NewSessionStore(web *setting.WebConfig) (*SessionStore, error) {
	key := []byte(web.SessionKey)
	generated := false
	if len(key) == 0 {
		key = make([]byte, 64)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		generated = true
	} else if len(key) < MinSessionKeyLength {
		return nil, errors.New("web.session_key must be at least 32 chars")
	}
	hashKey := sha256.Sum256(append([]byte("mottainai-session-hash|"), key...))
	blockKey := sha256.Sum256(append([]byte("mottainai-session-block|"), key...))

	store := sessions.NewCookieStore(hashKey[:], blockKey[:])
	maxAge := web.SessionMaxAge
	if maxAge <= 0 {
		maxAge = 60 * 60 * 24 * 14
	}
	sameSite, err := parseSameSite(web.SessionSameSite)
	if err != nil {
		return nil, err
	}
	store.Options = &sessions.Options{
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		// SameSite=None is accepted by the browsers only with Secure.
		Secure:   web.GetProtocol() == "https" || sameSite == http.SameSiteNoneMode,
		SameSite: sameSite,
	}
	store.MaxAge(maxAge)
	return &SessionStore{store: store, Generated: generated}, nil
}

func parseSameSite(s string) (http.SameSite, error) {
	switch s {
	case "", "lax", "Lax":
		return http.SameSiteLaxMode, nil
	case "strict", "Strict":
		return http.SameSiteStrictMode, nil
	case "none", "None":
		return http.SameSiteNoneMode, nil
	}
	return 0, errors.New("web.session_same_site must be lax, strict or none")
}

// Load returns the session of the request (a new one when missing or
// invalid).
func (s *SessionStore) Load(w http.ResponseWriter, r *http.Request) *Session {
	sess, err := s.store.Get(r, SessionCookieName)
	if err != nil || sess == nil {
		sess, _ = s.store.New(r, SessionCookieName)
	}
	return &Session{s: sess, w: w, r: r}
}

// Session is the session of a request. Every change is saved
// immediately (Set-Cookie header): it must be done before writing the
// body of the response.
type Session struct {
	s *sessions.Session
	w http.ResponseWriter
	r *http.Request
}

func (s *Session) Get(key string) interface{} {
	if s == nil || s.s == nil {
		return nil
	}
	return s.s.Values[key]
}

func (s *Session) GetString(key string) string {
	v, _ := s.Get(key).(string)
	return v
}

func (s *Session) Set(key string, value interface{}) error {
	if s == nil || s.s == nil {
		return errors.New("session not available")
	}
	s.s.Values[key] = value
	return s.s.Save(s.r, s.w)
}

func (s *Session) Delete(key string) error {
	if s == nil || s.s == nil {
		return nil
	}
	delete(s.s.Values, key)
	return s.s.Save(s.r, s.w)
}

// Destroy removes the session cookie.
func (s *Session) Destroy() error {
	if s == nil || s.s == nil {
		return nil
	}
	s.s.Values = map[interface{}]interface{}{}
	s.s.Options.MaxAge = -1
	return s.s.Save(s.r, s.w)
}
