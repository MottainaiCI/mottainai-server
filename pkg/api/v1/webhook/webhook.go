/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apiwebhook

import (
	"errors"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
)

func RequiresWebHookSetting(c *context.Context, db *database.Database) error {
	// Check setting if we have to process this.
	err := errors.New("Webhook integration disabled")
	uuu, err := db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_ENABLED)
	if err == nil {
		if uuu.IsDisabled() {
			c.ServerError("Webhook integration disabled", err)
			return err
		}
	}
	return nil
}

// requiresWebHook is the middleware that rejects the requests when the
// webhook integration is disabled.
func requiresWebHook(next echo.HandlerFunc) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := context.FromEcho(ec)
		if err := RequiresWebHookSetting(c, c.DB()); err != nil || c.Written() {
			return nil
		}
		return next(ec)
	}
}

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})

	g := m.App
	v1.Schema.GetWebHookRoute("show_all").ToEcho(g, context.DB(ShowAll), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("create").ToEcho(g, context.DBE(Create), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("show").ToEcho(g, context.DBE(ShowSingle), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("delete").ToEcho(g, context.DBE(Remove), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("update_task").ToEcho(g, context.DBFormE(UpdateTask), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("update_pipeline").ToEcho(g, context.DBFormE(UpdatePipeline), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("delete_task").ToEcho(g, context.DBE(DeleteTask), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("delete_pipeline").ToEcho(g, context.DBE(DeletePipeline), requiresWebHook, reqSignIn)
	v1.Schema.GetWebHookRoute("set_field").ToEcho(g, context.DBFormE(SetWebHookField), requiresWebHook, reqSignIn)
}
