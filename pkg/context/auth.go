/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
)

type ToggleOptions struct {
	SignInRequired bool
	// SignOutRequired rejects the signed in users (login/registration).
	SignOutRequired bool
	AdminRequired   bool
	// ManagerRequired: users with the manager profile or superadmins.
	ManagerRequired bool
	// AgentAllowed permits the access to the agents authenticated with an
	// agent token. Without it the agents are rejected.
	AgentAllowed bool
	// Deprecated: the configuration is read from the Context.
	BaseURL string
	// Deprecated: the configuration is read from the Context.
	Config *setting.Config
}

// Toggle returns the middleware that checks the authentication and the
// profile of the caller.
func Toggle(options *ToggleOptions) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ec *echo.Context) error {
			c := FromEcho(ec)
			if !toggleCheck(c, options) {
				return nil
			}
			return next(ec)
		}
	}
}

// toggleCheck returns false when the response was written.
func toggleCheck(c *Context, options *ToggleOptions) bool {
	if c.IsAgent() {
		if !options.AgentAllowed {
			c.APIActionFailed("", "", "Agents are not allowed to call this API.", "", 403)
			return false
		}
		return true
	}
	if agentScheme(c.Request().Header.Get("Authorization")) {
		// Invalid, expired or revoked agent token.
		c.APIActionFailed("", "", "Invalid agent token.", "", 401)
		return false
	}

	if options.SignOutRequired && c.IsLogged {
		c.APIActionFailed("", "", "Already signed in.", "", 400)
		return false
	}

	if options.SignInRequired && !c.IsLogged && c.InvalidToken {
		c.APIActionFailed("", "", "Invalid or expired API token.", "", 401)
		return false
	}

	if options.SignInRequired && !c.IsLogged {
		c.APIActionFailed("", "", "Only signed in user is allowed to call APIs.", "", 403)
		return false
	}

	if options.ManagerRequired {
		if c.User == nil || (!c.User.IsManager() && !c.User.IsAdmin()) {
			c.NoPermission()
			return false
		}
	}

	if options.AdminRequired {
		if c.User == nil || !c.User.IsAdmin() {
			c.NoPermission()
			return false
		}
	}
	return true
}

func agentScheme(h string) bool {
	_, ok := agentCredentials(h)
	return ok
}
