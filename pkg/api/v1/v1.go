/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package apiv1 registers the version 1 of the Mottainai API. All the
// routes are under /api/v1 (see pkg/api/schema/v1 for the route table
// shared with the clients).
package apiv1

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	agents "github.com/MottainaiCI/mottainai-server/pkg/api/v1/agents"
	apidocs "github.com/MottainaiCI/mottainai-server/pkg/api/v1/apidocs"
	auditapi "github.com/MottainaiCI/mottainai-server/pkg/api/v1/audit"
	authapi "github.com/MottainaiCI/mottainai-server/pkg/api/v1/auth"
	instances "github.com/MottainaiCI/mottainai-server/pkg/api/v1/instances"
	integrations "github.com/MottainaiCI/mottainai-server/pkg/api/v1/integrations"
	launchers "github.com/MottainaiCI/mottainai-server/pkg/api/v1/launchers"
	namespaces "github.com/MottainaiCI/mottainai-server/pkg/api/v1/namespaces"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/api/v1/nodes"
	organizations "github.com/MottainaiCI/mottainai-server/pkg/api/v1/organizations"
	queues "github.com/MottainaiCI/mottainai-server/pkg/api/v1/queues"
	quotas "github.com/MottainaiCI/mottainai-server/pkg/api/v1/quotas"
	repositories "github.com/MottainaiCI/mottainai-server/pkg/api/v1/repositories"
	schedulers "github.com/MottainaiCI/mottainai-server/pkg/api/v1/schedulers"
	secrets "github.com/MottainaiCI/mottainai-server/pkg/api/v1/secret"
	settings "github.com/MottainaiCI/mottainai-server/pkg/api/v1/settings"
	stats "github.com/MottainaiCI/mottainai-server/pkg/api/v1/stats"
	storages "github.com/MottainaiCI/mottainai-server/pkg/api/v1/storages"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/api/v1/tasks"
	tokens "github.com/MottainaiCI/mottainai-server/pkg/api/v1/token"
	users "github.com/MottainaiCI/mottainai-server/pkg/api/v1/user"
	webhooks "github.com/MottainaiCI/mottainai-server/pkg/api/v1/webhook"
)

// Version of the API.
const Version = v1.Version

// modules are the API modules of the version, registered in order.
var modules = []func(*api.Handler){
	authapi.Register,
	users.Register,
	tokens.Register,
	organizations.Register,
	agents.Register,
	schedulers.Register,
	integrations.Register,
	nodes.Register,
	queues.Register,
	tasks.Register,
	launchers.Register,
	repositories.Register,
	namespaces.Register,
	storages.Register,
	quotas.Register,
	secrets.Register,
	webhooks.Register,
	settings.Register,
	instances.Register,
	stats.Register,
	auditapi.Register,
	apidocs.Register,
}

// InitApiV1 registers all the routes of the version 1.
func InitApiV1(h *api.Handler) error {
	for _, register := range modules {
		register(h)
	}
	return nil
}
