/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apitoken

import (
	"time"

	token "github.com/MottainaiCI/mottainai-server/pkg/token"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func GetTokens(ctx *context.Context, db *database.Database) ([]token.Token, []token.Token, error) {
	var all []token.Token
	var mine []token.Token

	var err error
	if ctx.IsLogged {
		if ctx.User.IsAdmin() {
			all = db.Driver.AllTokens()
		}
		mine, err = db.Driver.GetTokensByUserID(ctx.User.ID)
		if err != nil {
			ctx.ServerError("Failed finding token", err)
			return all, mine, err
		}
	}
	return all, mine, nil
}

func ShowAll(ctx *context.Context, db *database.Database) {
	all, mine, err := GetTokens(ctx, db)
	if err != nil {
		ctx.ServerError("Failed finding token", err)
		return
	}

	allIds := map[string]bool{}
	for _, token := range all {
		allIds[token.ID] = true
	}

	for _, token := range mine {
		if _, ok := allIds[token.ID]; !ok {
			all = append(all, token)
		}
	}

	// The keys are never returned by the list.
	now := time.Now().UTC()
	ans := make([]token.Token, 0, len(all))
	for _, t := range all {
		ans = append(ans, t.Public(now))
	}
	ctx.JSON(200, ans)
}
