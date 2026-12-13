/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	gocontext "context"
	"errors"
	"fmt"
	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// taskRefContext returns the context of the references of the task.
func taskRefContext(db *database.Database, t *agenttasks.Task) orgmanager.RefContext {
	return orgmanager.NewManager(db.Driver).TaskRefContext(t)
}

// resolveTaskResources checks the namespaces and the storages of the
// task with the permissions of the user of the request and replaces
// their references with the ids (see orgmanager.ResolveTaskResources).
func resolveTaskResources(ctx *context.Context, db *database.Database, t *agenttasks.Task) error {
	return orgmanager.NewManager(db.Driver).ResolveTaskResources(ctx.Actor(), t)
}

// checkResourcesResponse writes the permission error of the resources.
func checkResourcesResponse(ctx *context.Context, err error) {
	status := 400
	switch {
	case errors.Is(err, orgmanager.ErrForbidden):
		status = 403
	case errors.Is(err, orgmanager.ErrNotFound):
		status = 404
	}
	ctx.APIActionFailed("", "task", err.Error(), "", status)
}

// publishOnSuccess returns the callback executed at the end of the task
// with success: the artefacts are published on the tag_namespace (tag
// or append mode) on behalf of the owner of the task. Only the changed
// files are copied.
func publishOnSuccess(db *database.Database, store blobstore.Backend) func(*agenttasks.Task) error {
	return func(t *agenttasks.Task) error {
		if t.TagNamespace == "" || store == nil {
			return nil
		}
		m := orgmanager.NewManager(db.Driver)
		_, err := m.PublishArtefacts(gocontext.Background(), orgmanager.Actor{ID: t.Owner},
			t.TagNamespace, taskRefContext(db, t),
			orgmanager.TaskArtefacts{TaskID: t.ID, Key: t.ArtefactsDir(), ProjectID: t.ProjectID},
			!t.IsPublishAppendMode(), nil, store)
		if err != nil {
			fmt.Printf("Task %s: error on publish the artefacts on %s: %s\n", t.ID, t.TagNamespace, err.Error())
		}
		return err
	}
}

// finalizeRepositoryRun closes the state of the workflow of a repository
// at the end of its task: the state still running (the executor didn't
// update it) becomes success or failed and the event is recorded.
func finalizeRepositoryRun(db *database.Database, id string) {
	t, err := db.Driver.GetTask(db.Config, id)
	if err != nil || t.RepositoryID == "" || t.Status != setting.TASK_STATE_DONE {
		return
	}
	m := orgmanager.NewManager(db.Driver)
	r, err := m.GetRepositoryByID(t.RepositoryID)
	if err != nil {
		return
	}
	st := r.State[t.Workflow]
	if st == nil || st.TaskID != t.ID || st.Status != repository.StateRunning {
		return
	}
	status, evType := repository.StateSuccess, repository.EventCompleted
	if t.ExitStatus != "0" || t.Result == setting.TASK_RESULT_FAILED || t.Result == setting.TASK_RESULT_ERROR {
		status, evType = repository.StateFailed, repository.EventFailed
	}
	cp := *st
	cp.Status = status
	_ = m.SetRepositoryState(r, &cp)
	_ = m.RecordRepositoryEvent(r, &repository.Event{Workflow: t.Workflow, Tool: st.Tool, Action: t.Action,
		Type: evType, TaskID: t.ID, Message: "task " + t.Result})
}
