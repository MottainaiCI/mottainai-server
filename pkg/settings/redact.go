/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"encoding/json"
	"net/url"
	"strings"
)

// secretKeys are the configuration options that contain a credential.
var secretKeys = map[string]bool{
	"token":          true,
	"access_key":     true,
	"session_key":    true,
	"encryption_key": true,
	"ssh_config_key": true,
}

// isSecretKey returns true if the option (JSON name) contains a
// credential: passwords, secrets, tokens and keys (not the paths of the
// key files).
func isSecretKey(k string) bool {
	k = strings.ToLower(k)
	return secretKeys[k] ||
		strings.Contains(k, "password") ||
		strings.Contains(k, "secret") ||
		strings.HasSuffix(k, "_token")
}

// redactURI removes the password from the user info of an URI (e.g.
// mongodb://user:pass@host).
func redactURI(s string) string {
	if !strings.Contains(s, "://") || !strings.Contains(s, "@") {
		return s
	}
	u, err := url.Parse(s)
	if err != nil || u.User == nil {
		return s
	}
	if _, ok := u.User.Password(); !ok {
		return s
	}
	u.User = url.UserPassword(u.User.Username(), redactedSecret)
	return strings.Replace(u.String(), url.QueryEscape(redactedSecret), redactedSecret, 1)
}

func redactValue(k string, v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		for ck, cv := range t {
			t[ck] = redactValue(ck, cv)
		}
		return t
	case []interface{}:
		for i, cv := range t {
			t[i] = redactValue(k, cv)
		}
		return t
	case string:
		if t != "" && isSecretKey(k) {
			return redactedSecret
		}
		return redactURI(t)
	}
	return v
}

// RedactedMap returns the configuration as JSON map without the
// credentials (passwords, secrets, tokens, keys and the passwords of
// the URIs).
func (c *Config) RedactedMap() (map[string]interface{}, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	ans := map[string]interface{}{}
	if err := json.Unmarshal(data, &ans); err != nil {
		return nil, err
	}
	redactValue("", ans)
	return ans, nil
}
