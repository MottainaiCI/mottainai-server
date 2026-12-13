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

func RemoveWebHook(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	webhook, err := db.Driver.GetWebHook(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to remove webhook")

	if ctx.IsLogged {
		if webhook.OwnerId != ctx.User.ID && !ctx.User.IsAdmin() {
			ctx.ServerError("Failed removing webhook", e)
			return e
		}
	} else {
		ctx.ServerError("Failed removing webhook", e)
		return e
	}

	err = db.Driver.DeleteWebHook(id)
	if err != nil {
		ctx.ServerError("Failed removing webhook", err)
		return err
	}
	return nil
}

func Remove(ctx *context.Context, db *database.Database) error {
	err := RemoveWebHook(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
