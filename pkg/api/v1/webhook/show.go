/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apiwebhook

import (
	webhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func GetWebHooks(ctx *context.Context, db *database.Database) ([]webhook.WebHook, []webhook.WebHook, error) {
	var all []webhook.WebHook
	var mine []webhook.WebHook

	var err error
	if ctx.IsLogged {
		if ctx.User.IsAdmin() {
			all = db.Driver.AllWebHooks()
			return all, mine, nil
		}
		mine, err = db.Driver.GetWebHooksByUserID(ctx.User.ID)
		if err != nil {
			ctx.ServerError("Failed finding webhook", err)
			return all, mine, err
		}
	}
	return all, mine, nil
}

func ShowSingle(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	w, err := db.Driver.GetWebHook(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	if w.OwnerId != ctx.User.ID && !ctx.User.IsAdmin() {
		ctx.NoPermission()
		return nil
	}
	s := &webhook.WebHookSingle{}
	if w.HasTask() {
		t, err := w.ReadTask()
		if err != nil {
			ctx.ServerError("Failed rendering webhook", err)
			return err
		}
		s.Task = t
	}
	if w.HasPipeline() {
		p, err := w.ReadPipeline()
		if err != nil {
			ctx.ServerError("Failed rendering webhook", err)
			return err
		}
		s.Pipeline = p
	}

	s.WebHook = &w

	ctx.JSON(200, s)
	return nil
}

func ShowAll(ctx *context.Context, db *database.Database) {
	all, mine, err := GetWebHooks(ctx, db)
	if err != nil {
		ctx.ServerError("Failed finding webhook", err)
		return
	}

	all = append(all, mine...)

	ctx.JSON(200, all)
}
