/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"errors"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	token "github.com/MottainaiCI/mottainai-server/pkg/token"
)

func (f *Fetcher) TokenDelete(id string) (event.APIResponse, error) {

	req := &schema.Request{
		Route: v1.Schema.GetTokenRoute("delete"),
		Options: map[string]interface{}{
			":id": id,
		},
	}

	return f.HandleAPIResponse(req)
}

func (f *Fetcher) TokenCreate() (event.APIResponse, error) {
	req := &schema.Request{
		Route: v1.Schema.GetTokenRoute("create"),
	}

	return f.HandleAPIResponse(req)
}

// TokenOptions are the options of the creation of an API token.
type TokenOptions struct {
	Name        string
	Description string
	// Duration (e.g. 720h, 90d), RFC3339 date or "never". Empty: the
	// default of the server.
	Expires string
	// Scope (names) and access (read or read-write).
	Organization string
	Project      string
	Access       string
}

// TokenCreateWithOptions creates an API token: the key is the field data
// of the response (returned only now).
func TokenCreateWithOptions(c HttpClient, opts TokenOptions) (event.APIResponse, error) {
	options := map[string]interface{}{}
	for k, v := range map[string]string{"name": opts.Name, "description": opts.Description, "expires": opts.Expires,
		"organization": opts.Organization, "project": opts.Project, "access": opts.Access} {
		if v != "" {
			options[k] = v
		}
	}
	res, err := c.HandleAPIResponse(&schema.Request{
		Route:   v1.Schema.GetTokenRoute("create"),
		Options: options,
	})
	if err == nil && res.Status != "ok" {
		msg := res.Error
		if msg == "" {
			msg = "token creation failed"
		}
		err = errors.New(msg)
	}
	return res, err
}

// TokenList returns the API tokens of the user (of all the users for the
// superadmins) without the keys.
func TokenList(c HttpClient) ([]token.Token, error) {
	list := []token.Token{}
	err := routeCall(c, v1.Schema.GetTokenRoute("show"), nil, nil, &list)
	return list, err
}

// TokenRenew changes the expiration of an API token.
func TokenRenew(c HttpClient, id, expires string) (*token.Token, error) {
	var t token.Token
	err := routeCall(c, v1.Schema.GetTokenRoute("renew"), map[string]interface{}{":id": id},
		map[string]string{"expires": expires}, &t)
	return &t, err
}

// ChangePassword changes the password of the signed in user.
func ChangePassword(c HttpClient, current, password string) error {
	return routeCall(c, v1.Schema.GetAuthRoute("password"), nil,
		map[string]string{
			"current_password": current,
			"password":         password,
			"password_confirm": password,
		}, nil)
}
