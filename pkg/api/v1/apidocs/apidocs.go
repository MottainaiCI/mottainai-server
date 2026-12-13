/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package apidocsroute exposes the OpenAPI spec and the Swagger UI.
package apidocsroute

import (
	"net/http"
	"strings"
	"sync"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	apidocs "github.com/MottainaiCI/mottainai-server/pkg/apidocs"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
	httpSwagger "github.com/swaggo/http-swagger/v2"
	"github.com/swaggo/swag"
)

// InstanceName is the name used to register the spec on swag.
const InstanceName = "mottainai"

var register sync.Once

// guards returns the middlewares that enforce the configured visibility.
func guards(config *setting.Config) []echo.MiddlewareFunc {
	switch config.GetSwagger().GetVisibility() {
	case setting.SwaggerVisibilityPublic:
		return nil
	case setting.SwaggerVisibilityAdmin:
		return []echo.MiddlewareFunc{
			context.Toggle(&context.ToggleOptions{SignInRequired: true}),
			context.Toggle(&context.ToggleOptions{AdminRequired: true}),
		}
	default:
		return []echo.MiddlewareFunc{context.Toggle(&context.ToggleOptions{SignInRequired: true})}
	}
}

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	config := m.Config
	cfg := config.GetSwagger()
	if !cfg.Enable {
		return
	}

	register.Do(func() {
		swag.Register(InstanceName, apidocs.NewDoc(config, v1.Schema.Groups()))
	})

	base := "/" + strings.Trim(cfg.Path, "/")
	if base == "/" {
		base = "/api/v1/docs"
	}
	full := config.GetWeb().GroupAppPath() + base

	ui := httpSwagger.Handler(
		httpSwagger.InstanceName(InstanceName),
		httpSwagger.URL(full+"/doc.json"),
		httpSwagger.PersistAuthorization(true),
	)

	handlers := guards(config)
	m.App.GET(base, context.V(func(ctx *context.Context) {
		http.Redirect(ctx.Response(), ctx.Request(), full+"/index.html", http.StatusFound)
	}), handlers...)
	m.App.GET(base+"/*", context.V(func(ctx *context.Context) {
		ui(ctx.Response(), ctx.Request())
	}), handlers...)
}
