/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// CheckTaskAccess checks the access to a task of the caller: an agent
// must be assigned to the task (AgentCanAccessTask), a user must be
// able to write it (CheckTaskPermissions). It writes the "permission
// denied" response on failure.
func (c *Context) CheckTaskAccess(t *task.Task) bool {
	if c.IsAgent() {
		if c.AgentCanAccessTask(t) {
			return true
		}
		c.NoPermission()
		return false
	}
	return c.CheckTaskPermissions(t)
}

// CheckAgentRequest accepts only the requests of an agent with a
// registered node. It writes the response on failure.
func (c *Context) CheckAgentRequest() bool {
	if !c.IsAgent() {
		c.APIActionFailed("", "", "Only agents are allowed to call this API.", "", 403)
		return false
	}
	return c.CheckAgentNode()
}
