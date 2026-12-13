/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"errors"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

func APIStop(ctx *context.Context, db *database.Database) {
	err := Stop(ctx, db)
	if err != nil {
		ctx.ServerError("Failed stopping task", err)
		return
	}
	ctx.APIActionSuccess()
}

func Stop(ctx *context.Context, db *database.Database) error {
	// XXX: Nothing to see here for now
	// ok, id := ValidateNodeKey(&f, db)
	//
	// if ok == false {
	// 	ctx.NotFound()
	// 	return ":( "
	// }
	id := ctx.Param("id")
	mytask, err := db.Driver.GetTask(db.Config, id)
	if err != nil {
		return errors.New("Task not found")
	}
	if !ctx.CheckTaskPermissions(&mytask) {
		return errors.New("More permissions required")
	}
	err = db.Driver.UpdateTask(id, map[string]interface{}{
		"status": "stop",
	})
	if err != nil {
		return errors.New("Failed updating database")
	}
	//ctx.Redirect302("/tasks")
	//ctx.Redirect302("/tasks/display/" + strconv.Itoa(id))

	return nil
	//ShowAll(ctx, db)
}
