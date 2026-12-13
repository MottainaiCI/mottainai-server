/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"errors"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
)

func APISendStartTask(m *mottainai.Mottainai, ctx *context.Context, db *database.Database) {
	err := SendStartTask(m, ctx, db)
	if err != nil {
		ctx.ServerError("Failed starting task", err)
	}
	ctx.APIActionSuccess()
}

func SendStartTask(m *mottainai.Mottainai, ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")
	mytask, err := db.Driver.GetTask(db.Config, id)
	if err != nil {
		return errors.New("Task not found")
	}
	if !ctx.CheckTaskPermissions(&mytask) {
		return errors.New("More permission required")
	}

	if mytask.IsWaiting() || mytask.IsRunning() {
		return errors.New("Task is already waiting or running, refusing to start")
	}

	_, err = m.SendTask(id)
	if err != nil {
		return err
	}

	return nil
}
