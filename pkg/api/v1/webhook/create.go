/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apiwebhook

import (
	"errors"

	webhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func CreateWebHook(ctx *context.Context, db *database.Database) (*webhook.WebHook, error) {
	var t *webhook.WebHook
	var err error

	webtype := ctx.Param("type")

	if !webhook.IsValidType(webtype) {
		err = errors.New("Invalid webtype")
		ctx.ServerError("Failed creating webhook", err)
		return t, err
	}

	if ctx.IsLogged {
		t, err = webhook.GenerateUserWebHook(ctx.User.ID)
		if err != nil {
			ctx.ServerError("Failed creating webhook", err)
			return t, err
		}
		t.Type = webtype
	} else {
		ctx.ServerError("Failed creating webhook", errors.New("Insufficient permission for creating a webhook"))
		return t, err
	}
	return t, nil
}

func Create(ctx *context.Context, db *database.Database) error {
	t, err := CreateWebHook(ctx, db)
	if err != nil {
		// NOTE: If it's used ctx.ServerError we need return error
		//       else a double response is returned and this warning is printed
		//       by macaron: http: superfluous response.WriteHeader call from github.com/MottainaiCI/mottainai-server/vendor/gopkg.in/macaron%2ev1.(*responseWriter).WriteHeader (response_writer.go:59)
		return nil
	}
	id, err := db.Driver.InsertWebHook(t)
	if err != nil {
		ctx.ServerError("Failed creating webhook", err)
		return nil
	}

	ctx.APIPayload(id, "webhook", t.Key)
	return nil
}
