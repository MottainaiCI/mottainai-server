/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"encoding/base64"
	"net/url"
	"strings"
)

func PathEscape(path string) string {

	var encoded string

	for _, part := range strings.Split(path, "/") {
		encoded += url.QueryEscape(part) + "/"
	}

	encoded = strings.TrimSuffix(encoded, "/")

	return encoded
}

// BasicAuthDecode decodes username and password portions of HTTP Basic Authentication
// from encoded content.
func BasicAuthDecode(encoded string) (string, string, error) {
	s, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", "", err
	}

	auth := strings.SplitN(string(s), ":", 2)
	return auth[0], auth[1], nil
}
