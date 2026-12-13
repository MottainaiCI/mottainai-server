/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"errors"
	"fmt"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	logrus "github.com/sirupsen/logrus"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

type UpdateTaskForm struct {
	Id        string `form:"id" binding:"Required"`
	Status    string `form:"status"`
	Result    string `form:"result"`
	Output    string `form:"output"`
	xitStatus string `form:"exit_status"`
	Field     string `form:"field"`
	Value     string `form:"value"`
}

// protectedTaskFields can't be changed with update_field: they are
// handled by dedicated routes (node, project and secrets are checked on
// creation and drive the access of the agents to the secrets).
var protectedTaskFields = map[string]bool{
	"ID": true, "id": true, "_id": true, "_key": true,
	"project_id": true, "owner_id": true, "node_id": true,
	"secrets": true, "privkey": true, "pipeline_id": true,
	"status": true, "result": true,
}

// agentTaskFields are the only fields that the agents can change with
// update_field.
var agentTaskFields = map[string]bool{
	"exit_status": true,
}

// canUpdateTaskField returns true if the caller can change the field.
func canUpdateTaskField(ctx *context.Context, field string) bool {
	if ctx.IsAgent() {
		return agentTaskFields[field]
	}
	if protectedTaskFields[field] {
		return ctx.User != nil && ctx.User.IsAdmin()
	}
	return true
}

func SyncTaskLastUpdate(id string, db *database.Database) {
	db.Driver.UpdateTask(id, map[string]interface{}{
		"last_update_time": time.Now().UTC().Format("20060102150405"),
	})
}

func UpdateTaskField(f UpdateTaskForm, ctx *context.Context, db *database.Database) {
	mytask, err := db.Driver.GetTask(db.Config, f.Id)
	if err != nil {
		ctx.ServerError("Failed getting task", err)
		return
	}
	if !ctx.CheckTaskAccess(&mytask) {
		return
	}
	if len(f.Field) > 0 && !canUpdateTaskField(ctx, f.Field) {
		ctx.APIActionFailed(f.Id, "task", "The field "+f.Field+" can't be updated.", "", 403)
		return
	}
	if len(f.Field) > 0 && len(f.Value) > 0 {
		db.Driver.UpdateTask(f.Id, map[string]interface{}{
			f.Field: f.Value,
		})
		// Set state once we have task's exit status
		if f.Field == "exit_status" {

			// TODO: To change to properly handling of fields as well, but for now
			// we can cope with it.

			db.Driver.UpdateTask(f.Id, map[string]interface{}{
				"exit_status": f.Value,
			})

			if !mytask.IsStopped() {
				db.Driver.UpdateTask(f.Id, map[string]interface{}{
					"result": mytask.DecodeStatus(f.Value),
				})

				t, err := db.Driver.GetTask(db.Config, f.Id)
				if err != nil {
					ctx.ServerError("Failed getting task", err)
					return
				}
				t.HandleStatus(publishOnSuccess(db, blobstore.Default()))
				finalizeRepositoryRun(db, t.ID)
			}
		}

		SyncTaskLastUpdate(f.Id, db)
	}

	ctx.APIActionSuccess()
}

// SetNode assigns the task to the node of the agent that calls it. It's
// reserved to the agents: the node is the one registered with the agent
// token and the node id of the request (any other input is ignored).
func SetNode(f UpdateTaskForm, ctx *context.Context, db *database.Database) error {
	if !ctx.CheckAgentRequest() {
		return nil
	}
	mytask, err := db.Driver.GetTask(db.Config, f.Id)
	if err != nil {
		return err
	}
	if !ctx.CheckTaskAccess(&mytask) {
		return nil
	}
	db.Driver.UpdateTask(f.Id, map[string]interface{}{
		"node_id":          ctx.Agent.Node.ID,
		"last_update_time": time.Now().UTC().Format("20060102150405"),
	})

	ctx.APIActionSuccess()

	return nil
}

func AppendToTask(f UpdateTaskForm, ctx *context.Context, db *database.Database) error {
	mytask, err := db.Driver.GetTask(db.Config, f.Id)
	if err != nil {
		return err
	}
	if !ctx.CheckTaskAccess(&mytask) {
		return nil
	}
	if len(f.Output) > 0 {
		mytask, err := db.Driver.GetTask(db.Config, f.Id)
		if err != nil {
			return errors.New("Task not found")
		}
		err = mytask.AppendBuildLog(f.Output, db.Config.GetStorage().ArtefactPath, db.Config.GetWeb().LockPath)
		if err != nil {
			ctx.Log().WithFields(logrus.Fields{
				"component": "api",
				"error":     err.Error(),
			}).Error("Can't write to buildlog")
			return err
		}
	}
	SyncTaskLastUpdate(f.Id, db)

	ctx.APIActionSuccess()
	return nil
}

func UpdateTask(f UpdateTaskForm, ctx *context.Context, db *database.Database) error {
	t, err := db.Driver.GetTask(db.Config, f.Id)
	if err != nil {
		return errors.New("Task not found")
	}
	if !ctx.CheckTaskAccess(&t) {
		return nil
	}

	upd := map[string]interface{}{}
	updtime := time.Now().UTC().Format("20060102150405")

	if len(f.Status) > 0 {
		upd["status"] = f.Status
		if f.Status == setting.TASK_STATE_RUNNING {
			upd["start_time"] = updtime
		}
	}

	if len(f.Output) > 0 {
		upd["output"] = f.Output
	}

	if len(f.Result) > 0 {
		upd["result"] = f.Result
		upd["end_time"] = updtime
	}

	if len(upd) > 0 {
		upd["last_update_time"] = updtime

		fmt.Println(fmt.Sprintf("Task %s update: %s", f.Id, upd))
		db.Driver.UpdateTask(f.Id, upd)

		t.HandleStatus(publishOnSuccess(db, blobstore.Default()))
		finalizeRepositoryRun(db, f.Id)
	} else {
		fmt.Println(fmt.Sprintf("For Task %s no updates received", f.Id))
	}

	if f.Status == setting.TASK_STATE_RUNNING && t.PipelineID != "" {
		// Retrieve pipeline
		pipeline, err := db.Driver.GetPipeline(db.Config, t.PipelineID)
		if err == nil && pipeline.ID != "" {
			// Check if the pipeline is already in queue as in progress
			queue, err := db.Driver.GetQueueByOrgName(context.TaskOrgID(db.Driver, &t), pipeline.Queue)
			if err != nil {
				fmt.Println("Error on retrieve queue data for queue " + pipeline.Queue +
					": " + err.Error())
			} else {
				if queue.Qid == "" {
					fmt.Println("Error on retrieve queue data for queue " + pipeline.Queue + ".")
				} else if !queue.HasPipelineRunning(t.PipelineID) {
					err = db.Driver.AddPipelineInProgress2Queue(queue.Qid, t.PipelineID)
					if err != nil {
						fmt.Println("Error on add pipeline " + t.PipelineID +
							" in the waiting queue for queue " + queue.Qid)
					}

					// Update start time of the pipeline
					err = db.Driver.UpdatePipeline(t.PipelineID, map[string]interface{}{
						"start_time": updtime,
					})
					if err != nil {
						fmt.Println("Error on update pipeline start time " + err.Error())
					}
				}
			}

		} else if err != nil {
			// else ignoring invalid pipeline
			fmt.Println("Error on retrieve pipeline data for task " +
				t.ID + ": " + err.Error())
		}

	}

	ctx.APIActionSuccess()
	return nil
}
