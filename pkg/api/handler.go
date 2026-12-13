/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package api contains the HTTP API of the server.
//
// The API is versioned: every version lives in its own package
// (pkg/api/v1, ...) and registers its routes under /api/<version>
// through an InitApi function. The Handler is the object shared by
// all the versions: it holds the services (configuration, database,
// storage backend, task dispatching, authentication providers) used
// by the route handlers.
//
// The route table of every version (paths, methods and content types)
// is defined in pkg/api/schema/<version> and it's shared with the
// clients (CLI, agent, scheduler).
package api

import (
	auth "github.com/MottainaiCI/mottainai-server/pkg/auth"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	mottainai "github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	"github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
)

// Handler holds the services used by the API handlers.
type Handler struct {
	// Core is the task engine of the server (dispatching of tasks,
	// pipelines and plans, background jobs).
	Core *mottainai.Mottainai

	// Group of the routes under web.application_subpath.
	App *echo.Group

	// Authentication providers (local, LDAP, OAuth).
	Auth *auth.Registry
}

// NewHandler creates the handler of the API.
func NewHandler(core *mottainai.Mottainai, providers *auth.Registry) *Handler {
	return &Handler{
		Core: core,
		App:  core.App,
		Auth: providers,
	}
}

func (h *Handler) Config() *setting.Config      { return h.Core.Config }
func (h *Handler) DB() *database.Database       { return h.Core.DB }
func (h *Handler) Logger() *logging.Logger      { return h.Core.Logger }
func (h *Handler) Backend() blobstore.Backend   { return h.Core.Backend }
func (h *Handler) Manager() *orgmanager.Manager { return h.Core.Manager() }

// Group returns the group of the routes of an API version
// (e.g. /api/v1). The path of the routes defined by the schema
// already contains the version prefix, so the routes are registered
// on the application group.
func (h *Handler) Group() *echo.Group { return h.App }
