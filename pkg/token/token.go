/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package token

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/sethvargo/go-password/password"

	"reflect"
)

// Token is an API token of an user.
type Token struct {
	ID string `json:"id" form:"id"`
	// Key is the secret of the token: it's returned only on creation.
	Key string `json:"key,omitempty" form:"key"`

	UserId string `json:"user_id" form:"user_id"`

	// Scope of the token: when OrgID is set the token acts only on the
	// resources of the organization; with ProjectID only on the
	// resources of the project. A scoped token never has the
	// superadmin profile.
	OrgID     string `json:"organization_id,omitempty" form:"organization_id"`
	ProjectID string `json:"project_id,omitempty" form:"project_id"`
	// read (only GET/HEAD/OPTIONS requests) or read-write (default).
	Access string `json:"access,omitempty" form:"access"`

	Name        string `json:"name,omitempty" form:"name"`
	Description string `json:"description,omitempty" form:"description"`
	// RFC3339 dates. ExpiresAt empty: no expiration.
	CreatedTime string `json:"created_time,omitempty" form:"created_time"`
	ExpiresAt   string `json:"expires_at,omitempty" form:"expires_at"`
	LastUsed    string `json:"last_used,omitempty" form:"last_used"`

	// Computed fields returned by the API (not stored).
	KeyHint string `json:"key_hint,omitempty" form:"-"`
	Expired bool   `json:"expired" form:"-"`
}

// Access levels of the tokens.
const (
	AccessRead      = "read"
	AccessReadWrite = "read-write"
)

// ValidateAccess normalizes the access level ("" is read-write).
func ValidateAccess(a string) (string, error) {
	switch a {
	case "", AccessReadWrite, "rw":
		return AccessReadWrite, nil
	case AccessRead, "r", "ro":
		return AccessRead, nil
	}
	return "", fmt.Errorf("invalid access %q (read, read-write)", a)
}

// IsReadOnly returns true if the token permits only the read requests.
func (t *Token) IsReadOnly() bool { return t.Access == AccessRead }

// IsScoped returns true if the token is bound to an organization (or a
// project).
func (t *Token) IsScoped() bool { return t.OrgID != "" }

// IsExpired returns true if the token is expired at the time now.
func (t *Token) IsExpired(now time.Time) bool {
	if t.ExpiresAt == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339, t.ExpiresAt)
	// An invalid expiration is considered expired.
	return err != nil || !now.Before(exp)
}

// Public returns the token without the secret: only the last 4 chars of
// the key are returned to recognize it.
func (t Token) Public(now time.Time) Token {
	if len(t.Key) > 4 {
		t.KeyHint = "..." + t.Key[len(t.Key)-4:]
	}
	t.Key = ""
	t.Expired = t.IsExpired(now)
	return t
}

func GenerateUserToken(id string) (*Token, error) {
	t, err := GenerateToken()
	if err != nil {
		return t, err
	}
	t.UserId = id

	return t, nil
}

func GenerateToken() (*Token, error) {
	t := NewToken()
	res, err := password.Generate(64, 10, 10, false, false)
	if err != nil {
		return t, err
	}
	h := sha256.New()
	h.Write([]byte(res))
	t.Key = hex.EncodeToString(h.Sum(nil))

	return t, nil
}

func NewToken() *Token {
	return &Token{}
}

// TODO: Port NewTokenFromMap Task to same or make it common func
func NewTokenFromMap(t map[string]interface{}) Token {
	u := &Token{}
	val := reflect.ValueOf(u).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag

		if typeField.Type.Name() == "string" {
			if str, ok := t[tag.Get("form")].(string); ok {
				valueField.SetString(str)
			}
		}
		if typeField.Type.Name() == "int64" {

			if i, ok := t[tag.Get("form")].(int64); ok {
				valueField.SetInt(i)
			}
		}
		if typeField.Type.Name() == "int" {

			if i, ok := t[tag.Get("form")].(int); ok {
				valueField.SetInt(int64(i))
			}
		}
		if typeField.Type.Name() == "bool" {
			if b, ok := t[tag.Get("form")].(bool); ok {
				valueField.SetBool(b)
			}
		}
		//fmt.Printf("Field Name: %s,\t Field Value: %v,\t Tag Value: %s\n", typeField.Name, valueField.Interface(), tag.Get("tag_name"))
	}
	return *u
}

func NewTokenFromJson(data []byte) Token {
	var t Token
	json.Unmarshal(data, &t)
	return t
}

func (t *Token) Clear() {
}

func (t *Token) ToMap() map[string]interface{} {

	ts := make(map[string]interface{})
	val := reflect.ValueOf(t).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)

		tag := typeField.Tag
		if tag.Get("form") == "-" {
			continue
		}

		ts[tag.Get("form")] = valueField.Interface()
		//fmt.Printf("Field Name: %s,\t Field Value: %v,\t Tag Value: %s\n", typeField.Name, valueField.Interface(), tag.Get("tag_name"))
	}
	return ts
}
