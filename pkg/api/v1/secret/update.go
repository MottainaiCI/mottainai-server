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

type SecretUpdate struct {
	Id    string `form:"id" binding:"Required"`
	Value string `form:"value"`
	Key   string `form:"key"`
}

func UpdateSecret(upd SecretUpdate, ctx *context.Context, db *database.Database) error {
	id := upd.Id

	secret, err := db.Driver.GetSecret(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to update secret")

	if ctx.IsLogged {
		if !ctx.HasSecretAccess(&secret, acl.PermWrite) {
			ctx.ServerError("Failed updating secret pipeline", e)
			return e
		}
	} else {
		ctx.ServerError("Failed updating secret pipeline", e)
		return e
	}

	values := secret.ToMap()
	values[upd.Key] = upd.Value

	err = db.Driver.UpdateSecret(id, values)
	if err != nil {
		ctx.ServerError("Failed updating secret", err)
		return err
	}
	return nil
}

func SetSecretField(ctx *context.Context, db *database.Database, upd SecretUpdate) error {
	err := UpdateSecret(upd, ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
