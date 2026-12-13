/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apitoken

import (
	"errors"

	"github.com/MottainaiCI/mottainai-server/pkg/context"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func RemoveToken(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	token, err := db.Driver.GetToken(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to remove token")

	if ctx.IsLogged {
		if token.UserId != ctx.User.ID && !ctx.User.IsAdmin() {
			ctx.ServerError("Failed removing token", e)
			return e
		}
	} else {
		ctx.ServerError("Failed removing token", e)
		return e
	}

	err = db.Driver.DeleteToken(id)
	if err != nil {
		ctx.ServerError("Failed removing token", err)
		return err
	}
	return nil
}

func Remove(ctx *context.Context, db *database.Database) error {
	err := RemoveToken(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
