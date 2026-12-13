/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package tui is the interactive terminal UI of mottainai-cli
// (mottainai-cli tui): it shows and manages a Mottainai server with the
// same principles of the Kubernetes tools (kubectl/k9s):
//
//   - resources with names, short names and aliases (":tasks", ":no");
//   - contexts (the profiles of the CLI) and a scope (the organization,
//     like a Kubernetes namespace);
//   - verbs on the selected row: describe, logs, delete (with
//     confirmation), stop, clone;
//   - filter of the rows ("/"), auto refresh, read-only mode;
//   - a dashboard ("pulse") with charts of tasks, nodes and queues.
package tui

import (
	"errors"
	"sort"
	"strings"

	common "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// UserInfo is the signed in user.
type UserInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Admin   string `json:"is_admin"`
	Manager string `json:"is_manager"`
}

// IsAdmin returns true for the superadmin.
func (u UserInfo) IsAdmin() bool { return u.Admin == "yes" || u.Admin == "true" }

// Env is the state shared by the views: the client of the current
// context, the user and the scope.
type Env struct {
	Config *setting.Config
	Client client.HttpClient

	// Context is the name of the profile in use ("" for the flags).
	Context string
	Server  string
	User    UserInfo
	// Org is the scope (name of the organization, "" for all).
	Org string
	// ReadOnly disables the verbs that change the server.
	ReadOnly bool

	Profiles map[string]common.Profile
}

// Call executes a route and decodes the JSON response in target.
func (e *Env) Call(r schema.Route, opts map[string]interface{}, target interface{}) error {
	if r == nil {
		return errors.New("route not available")
	}
	return client.RouteCall(e.Client, r, opts, nil, target)
}

// LoadUser reads the signed in user.
func (e *Env) LoadUser() error {
	var u UserInfo
	if err := e.Call(authRoute("user"), nil, &u); err != nil {
		return err
	}
	e.User = u
	return nil
}

// ContextNames returns the names of the profiles sorted.
func (e *Env) ContextNames() []string {
	ans := make([]string, 0, len(e.Profiles))
	for n := range e.Profiles {
		ans = append(ans, n)
	}
	sort.Strings(ans)
	return ans
}

// UseContext switches the client to the profile in input.
func (e *Env) UseContext(name string) error {
	p, ok := e.Profiles[name]
	if !ok {
		return errors.New("no context " + name + " (available: " + strings.Join(e.ContextNames(), ", ") + ")")
	}
	if p.GetMaster() == "" || p.GetApiKey() == "" {
		return errors.New("the context " + name + " has no server or API key")
	}
	c := client.NewTokenClient(p.GetMaster(), p.GetApiKey(), e.Config)
	old := *e
	e.Client, e.Context, e.Server, e.Org = c, name, p.GetMaster(), ""
	if err := e.LoadUser(); err != nil {
		*e = old
		return err
	}
	return nil
}
