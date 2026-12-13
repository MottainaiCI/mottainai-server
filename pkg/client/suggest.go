/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"strconv"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
)

// Suggestion is an entry of the autocomplete (users: email when
// visible, organizations: role of the user).
type Suggestion struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	Role  string `json:"role,omitempty"`
}

func suggestOpts(prefix string, limit int) map[string]interface{} {
	opts := map[string]interface{}{"q": prefix}
	if limit > 0 {
		opts["limit"] = strconv.Itoa(limit)
	}
	return opts
}

// UserSuggest returns the users whose name starts with the prefix.
func UserSuggest(c HttpClient, prefix string, limit int) ([]Suggestion, error) {
	ans := []Suggestion{}
	err := routeCall(c, v1.Schema.GetUserRoute("suggest"), suggestOpts(prefix, limit), nil, &ans)
	return ans, err
}

// OrgSuggest returns the organizations whose name starts with the prefix
// (directory: all the organizations in community mode).
func OrgSuggest(c HttpClient, prefix string, limit int, directory bool) ([]Suggestion, error) {
	opts := suggestOpts(prefix, limit)
	if directory {
		opts["all"] = "true"
	}
	ans := []Suggestion{}
	err := orgCall(c, "suggest", opts, nil, &ans)
	return ans, err
}
