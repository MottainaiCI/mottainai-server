/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apisecret

import (
	"errors"

	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func CreateSecret(ctx *context.Context, db *database.Database) (*secret.Secret, error) {
	name := ctx.Param("name")
	var t *secret.Secret
	var err error
	if ctx.IsLogged {
		t = &secret.Secret{Name: name, OwnerId: ctx.User.ID}
	} else {
		ctx.ServerError("Failed creating secret", errors.New("Insufficient permission for creating a secret"))
		return t, err
	}
	return t, nil
}

func Create(ctx *context.Context, db *database.Database) error {
	t, err := CreateSecret(ctx, db)
	if err != nil {
		return err
	}
	id, err := db.Driver.InsertSecret(t)
	if err != nil {
		ctx.ServerError("Failed creating secret", err)
		return err
	}

	ctx.APIPayload(id, "secret", t.Secret)
	return nil
}
