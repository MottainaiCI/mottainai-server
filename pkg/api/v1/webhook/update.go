/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apiwebhook

import (
	"bytes"
	"encoding/gob"
	"errors"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func UpdatePipelineWebHook(ctx *context.Context, db *database.Database, pipeform agenttasks.PipelineForm) error {
	id := ctx.Param("id")

	webhook, err := db.Driver.GetWebHook(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to remove webhook pipeline")

	if ctx.IsLogged {
		if webhook.OwnerId != ctx.User.ID && !ctx.User.IsAdmin() {
			ctx.ServerError("Failed updating webhook pipeline", e)
			return e
		}
	} else {
		ctx.ServerError("Failed updating webhook pipeline", e)
		return e
	}

	var tasks map[string]agenttasks.Task
	d := gob.NewDecoder(bytes.NewBuffer([]byte(pipeform.Tasks)))
	if err := d.Decode(&tasks); err != nil {
		panic(err)
	}
	opts := pipeform.Pipeline
	opts.Tasks = tasks
	opts.Reset()
	webhook.SetPipeline(opts)

	err = db.Driver.UpdateWebHook(id, webhook.ToMap())
	if err != nil {
		ctx.ServerError("Failed updating webhook pipeline", err)
		return err
	}
	return nil
}

func UpdateTaskWebHook(ctx *context.Context, db *database.Database, task agenttasks.Task) error {
	id := ctx.Param("id")

	webhook, err := db.Driver.GetWebHook(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to remove webhook pipeline")

	if ctx.IsLogged {
		if webhook.OwnerId != ctx.User.ID && !ctx.User.IsAdmin() {
			ctx.ServerError("Failed updating webhook pipeline", e)
			return e
		}
	} else {
		ctx.ServerError("Failed updating webhook pipeline", e)
		return e
	}
	webhook.SetTask(&task)
	err = db.Driver.UpdateWebHook(id, webhook.ToMap())
	if err != nil {
		ctx.ServerError("Failed updating webhook", err)
		return err
	}
	return nil
}

type WebhookUpdate struct {
	Id    string `form:"id" binding:"Required"`
	Value string `form:"value"`
	Key   string ` form:"key"`
}

func UpdateWebHook(upd WebhookUpdate, ctx *context.Context, db *database.Database) error {
	id := upd.Id

	webhook, err := db.Driver.GetWebHook(id)
	if err != nil {
		ctx.NotFound()
		return err
	}

	e := errors.New("Insufficient permission to update webhook")

	if ctx.IsLogged {
		if webhook.OwnerId != ctx.User.ID && !ctx.User.IsAdmin() {
			ctx.ServerError("Failed updating webhook pipeline", e)
			return e
		}
	} else {
		ctx.ServerError("Failed updating webhook pipeline", e)
		return e
	}

	values := webhook.ToMap()
	values[upd.Key] = upd.Value

	err = db.Driver.UpdateWebHook(id, values)
	if err != nil {
		ctx.ServerError("Failed updating webhook", err)
		return err
	}
	return nil
}

func UpdateTask(ctx *context.Context, db *database.Database, task agenttasks.Task) error {
	err := UpdateTaskWebHook(ctx, db, task)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func SetWebHookField(ctx *context.Context, db *database.Database, upd WebhookUpdate) error {
	err := UpdateWebHook(upd, ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func UpdatePipeline(ctx *context.Context, db *database.Database, pipeform agenttasks.PipelineForm) error {
	err := UpdatePipelineWebHook(ctx, db, pipeform)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
