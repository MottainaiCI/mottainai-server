/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apisecret

import (
	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func GetSecrets(ctx *context.Context, db *database.Database) ([]secret.Secret, []secret.Secret, error) {
	var all []secret.Secret
	var mine []secret.Secret

	var err error
	if ctx.IsLogged {
		if ctx.User.IsAdmin() {
			all = db.Driver.AllSecrets()
			return all, mine, nil
		}
		mine, err = db.Driver.GetSecretsByUserID(ctx.User.ID)
		if err != nil {
			ctx.ServerError("Failed finding secret", err)
			return all, mine, err
		}
		// Secrets shared with the user through the ACLs.
		for _, s := range db.Driver.AllSecrets() {
			if s.OwnerId != ctx.User.ID && ctx.HasSecretAccess(&s, acl.PermRead) {
				mine = append(mine, s)
			}
		}
	}
	return all, mine, nil
}

func ShowSingle(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	w, err := db.Driver.GetSecret(id)
	if err != nil {
		ctx.NotFound()
		return err
	}
	if !ctx.HasSecretAccess(&w, acl.PermRead) {
		ctx.NoPermission()
		return nil
	}
	ctx.JSON(200, w)
	return nil
}

func ShowByName(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("name")

	w, err := db.Driver.GetSecretByName(id)
	if err != nil {
		ctx.NotFound()
		return err
	}
	if !ctx.HasSecretAccess(&w, acl.PermRead) {
		ctx.NoPermission()
		return nil
	}
	ctx.JSON(200, w)
	return nil
}

func ShowAll(ctx *context.Context, db *database.Database) {
	all, mine, err := GetSecrets(ctx, db)
	if err != nil {
		ctx.ServerError("Failed finding secret", err)
		return
	}

	all = append(all, mine...)

	ctx.JSON(200, all)
}
