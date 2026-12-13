/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"errors"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

func APIDelete(ctx *context.Context, db *database.Database) error {
	err := Delete(ctx, db)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func Delete(ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	task, err := db.Driver.GetTask(db.Config, id)
	if err != nil || task.ID == "" {
		return errors.New("Task not found")
	}
	if !ctx.CheckTaskPermissions(&task) {
		return errors.New("More permissions are required for this user")
	}

	if task.Status == setting.TASK_STATE_RUNNING {
		return errors.New("Task is running. You can't delete it until is completed.")
	}

	if task.Status == setting.TASK_STATE_WAIT && task.Queue != "" {
		// Retrieve the queue id
		q, err := db.Driver.GetQueueByOrgName(context.TaskOrgID(db.Driver, &task), task.Queue)
		if err != nil {
			return errors.New("Error on retrieve queue id: " + err.Error())
		}

		if q.Qid != "" {
			// Remove task from queue
			err = db.Driver.DelTaskInWaiting2Queue(q.Qid, task.ID)
			if err != nil {
				return errors.New("Error on delete task from the queue: " + err.Error())
			}
		}
	}

	err = db.Driver.DeleteTask(db.Config, id)
	if err != nil {
		return err
	}

	// Remove artefacts from the storage backend and the local build log.
	err = blobstore.Default().Delete(ctx.Request().Context(), blobstore.AreaArtefacts, task.ArtefactsDir())
	if err != nil {
		return err
	}
	task.Clear(db.Config.GetStorage().ArtefactPath, db.Config.GetWeb().LockPath)

	return nil
}
