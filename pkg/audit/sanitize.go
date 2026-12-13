/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package audit

import (
	"encoding/json"
	"sort"
	"strings"
)

// Redacted replaces the sensitive values in the events.
const Redacted = "***"

const (
	// maxFieldLen is the max length of a value of the details.
	maxFieldLen = 512
	// maxDetails is the max number of the details of a request.
	maxDetails = 40
)

// sensitiveKeys are the parts of the names of the fields with
// credentials: their values are never stored.
var sensitiveKeys = []string{
	"password", "passwd", "passphrase", "token", "privkey", "private", "credential",
	"apikey", "api_key", "secret_value", "client_secret", "webhook_secret", "encryption_key",
	"master_key", "authorization", "cookie", "certificate", "cert_data", "key_data", "pem",
}

// IsSensitiveKey returns true if the field contains credentials.
func IsSensitiveKey(k string) bool {
	k = strings.ToLower(k)
	for _, s := range sensitiveKeys {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// looksLikeCredentials returns true for the values with credentials
// (auth:<user>:<pass>, PEM keys).
func looksLikeCredentials(v string) bool {
	v = strings.TrimSpace(v)
	return strings.HasPrefix(v, "auth:") || strings.Contains(v, "-----BEGIN")
}

// sanitizeString redacts a value: credentials and environment variables
// with a sensitive name ("TOKEN=...").
func sanitizeString(v string) string {
	if looksLikeCredentials(v) {
		return Redacted
	}
	if k, _, ok := strings.Cut(v, "="); ok && k != "" && !strings.ContainsAny(k, " \t\n") && IsSensitiveKey(k) {
		return k + "=" + Redacted
	}
	return v
}

// Sanitize returns a copy of the value (decoded JSON) without the
// credentials: the fields with a sensitive name are redacted (also in
// the nested objects and lists).
func Sanitize(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		ans := make(map[string]interface{}, len(t))
		for k, x := range t {
			if IsSensitiveKey(k) {
				ans[k] = Redacted
				continue
			}
			ans[k] = Sanitize(x)
		}
		return ans
	case []interface{}:
		ans := make([]interface{}, len(t))
		for i, x := range t {
			ans[i] = Sanitize(x)
		}
		return ans
	case string:
		return sanitizeString(t)
	}
	return v
}

func truncate(s string) string {
	if len(s) <= maxFieldLen {
		return s
	}
	return s[:maxFieldLen] + "..."
}

// Summary returns the details of the data of a request (decoded JSON or
// form) without credentials: "<prefix><field>" -> value (the objects
// and the lists as compact JSON), truncated. With redactAll (e.g. the
// values of the secrets) only the fields in keep are stored.
func Summary(prefix string, data map[string]interface{}, redactAll bool, keep ...string) map[string]string {
	ans := map[string]string{}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	kept := map[string]bool{}
	for _, k := range keep {
		kept[k] = true
	}
	for _, k := range keys {
		if len(ans) >= maxDetails {
			ans[prefix+"..."] = "truncated"
			break
		}
		if redactAll && !kept[k] {
			ans[prefix+k] = Redacted
			continue
		}
		v := Sanitize(map[string]interface{}{k: data[k]}).(map[string]interface{})[k]
		switch t := v.(type) {
		case string:
			ans[prefix+k] = truncate(t)
		case nil:
			ans[prefix+k] = ""
		default:
			b, err := json.Marshal(t)
			if err != nil {
				continue
			}
			ans[prefix+k] = truncate(string(b))
		}
	}
	return ans
}
