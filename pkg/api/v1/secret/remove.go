/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apisecret

import (
	"errors"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"

	"github.com/MottainaiCI/mottainai-server/pkg/context"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func RemoveSecret(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	secret, err := db.Driver.GetSecret(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to remove secret")

	if ctx.IsLogged {
		if !ctx.HasSecretAccess(&secret, acl.PermAdmin) {
			ctx.ServerError("Failed removing secret", e)
			return e
		}
	} else {
		ctx.ServerError("Failed removing secret", e)
		return e
	}

	err = db.Driver.DeleteSecret(id)
	if err != nil {
		ctx.ServerError("Failed removing secret", err)
		return err
	}
	// The ACL of the secret is removed with it.
	db.Driver.DeleteResourceACL(acl.KindSecret, id)
	return nil
}

func Remove(ctx *context.Context, db *database.Database) error {
	err := RemoveSecret(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
