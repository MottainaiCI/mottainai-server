/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apiwebhook

import (
	"errors"

	"github.com/MottainaiCI/mottainai-server/pkg/context"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func DeleteTaskWebHook(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	webhook, err := db.Driver.GetWebHook(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to remove webhook")

	if ctx.IsLogged {
		if webhook.OwnerId != ctx.User.ID && !ctx.User.IsAdmin() {
			ctx.ServerError("Failed removing webhook task", e)
			return e
		}
	} else {
		ctx.ServerError("Failed removing webhook task", e)
		return e
	}
	webhook.Task = ""
	err = db.Driver.UpdateWebHook(id, webhook.ToMap())
	if err != nil {
		ctx.ServerError("Failed deleting webhook task", err)
		return err
	}
	return nil
}

func DeletePipelineWebHook(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	webhook, err := db.Driver.GetWebHook(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to remove webhook pipeline")

	if ctx.IsLogged {
		if webhook.OwnerId != ctx.User.ID && !ctx.User.IsAdmin() {
			ctx.ServerError("Failed removing webhook pipeline", e)
			return e
		}
	} else {
		ctx.ServerError("Failed removing webhook pipeline", e)
		return e
	}
	webhook.Pipeline = ""
	err = db.Driver.UpdateWebHook(id, webhook.ToMap())
	if err != nil {
		ctx.ServerError("Failed deleting webhook pipeline", err)
		return err
	}
	return nil
}
func DeletePipeline(ctx *context.Context, db *database.Database) error {
	err := DeletePipelineWebHook(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
func DeleteTask(ctx *context.Context, db *database.Database) error {
	err := DeleteTaskWebHook(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
