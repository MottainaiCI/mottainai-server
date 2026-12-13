/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"encoding/gob"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func APICreate(m *mottainai.Mottainai, ctx *context.Context, db *database.Database, opts agenttasks.Task) error {
	if !bindTaskSecrets(ctx, &opts) || !checkTaskInput(ctx, &opts, "task") {
		return nil
	}
	docID, err := Create(m, ctx, db, opts)
	if err != nil {
		return err
	}

	ctx.APICreationSuccess(docID, "task")
	return nil
}

func Create(m *mottainai.Mottainai, ctx *context.Context,
	db *database.Database, opts agenttasks.Task) (string, error) {

	opts.Reset()
	opts.Result = "none"

	if ctx.IsLogged {
		opts.Owner = ctx.User.ID
	}

	projectID, err := resolveProject(ctx, opts.ProjectID)
	if err != nil {
		return "", err
	}
	opts.ProjectID = projectID

	if err := resolveTaskResources(ctx, db, &opts); err != nil {
		return "", err
	}

	err = m.CreateTask(&opts)
	if err != nil {
		return "", err
	}

	fmt.Println(fmt.Sprintf(
		"Created task %s for queue %s.", opts.ID, opts.Queue,
	))

	if _, err := m.SendTask(opts.ID); err != nil {
		return "", err
	}
	return opts.ID, nil
}

func CloneAndSend(id string, m *mottainai.Mottainai, ctx *context.Context, db *database.Database) (string, error) {

	task, err := db.Driver.GetTask(db.Config, id)
	if err != nil {
		return "", err
	}

	if task.ID == "" {
		return "", errors.New("Invalid task id")
	}

	task.Reset()

	if ctx.IsLogged {
		task.Owner = ctx.User.ID
	}
	// The clone stays in the project only if the user can write it.
	if task.ProjectID, err = resolveProject(ctx, task.ProjectID); err != nil {
		return "", err
	}
	// The resources are checked again with the new owner.
	if err := resolveTaskResources(ctx, db, &task); err != nil {
		return "", err
	}
	task.ID = ""
	task.ArtefactsKey = ""
	task.EndTime = ""
	task.StartTime = ""

	err = m.CreateTask(&task)
	if err != nil {
		return "", errors.New("Error on create task " + err.Error())
	}

	if _, err := m.SendTask(task.ID); err != nil {
		return "", err
	}
	return task.ID, nil
}

func CloneTask(m *mottainai.Mottainai, ctx *context.Context, db *database.Database) error {
	id := ctx.Param("id")

	docID, err := CloneAndSend(id, m, ctx, db)
	if errors.Is(err, errProjectRequired) {
		ctx.APIActionFailed(id, "task", err.Error(), "", http.StatusBadRequest)
		return nil
	} else if err != nil {
		return err
	}
	if docID == "" {
		// Response already written (permission denied).
		return nil
	}

	ctx.APICreationSuccess(docID, "task")
	return nil
}

// errProjectRequired is returned when a task/pipeline/plan is created
// without project: the agents are bound to an organization and run only
// the tasks of the projects of their organization.
var errProjectRequired = errors.New("A project is required (--project <org>/<project> or project id): " +
	"the tasks run only on the agents of the organization of the project")

// resolveProject resolves the project of a task/plan/pipeline ("<org>/<project>"
// or id). The user must be able to write the project. The project is
// mandatory.
func resolveProject(ctx *context.Context, ref string) (string, error) {
	if strings.TrimSpace(ref) == "" {
		return "", errProjectRequired
	}
	id, err := ctx.ResolveProject(ref)
	if err != nil {
		return "", errors.New("Invalid project " + ref + ": " + err.Error())
	}
	return id, nil
}

// checkTaskInput validates the input of a task/plan/pipeline before the
// creation: project mandatory and valid secrets. It writes a 400
// response on failure.
func checkTaskInput(ctx *context.Context, t *agenttasks.Task, kind string) bool {
	if strings.TrimSpace(t.ProjectID) == "" {
		ctx.APIActionFailed("", kind, errProjectRequired.Error(), "", http.StatusBadRequest)
		return false
	}
	if err := t.ValidateSecrets(); err != nil {
		ctx.APIActionFailed("", kind, "Invalid secrets: "+err.Error(), "", http.StatusBadRequest)
		return false
	}
	return true
}

// bindTaskSecrets decodes the secrets of the form requests: the client
// sends the complex fields gob encoded (see routes/schema) and the form
// binding doesn't support slices of structs. JSON requests are already
// decoded by the binding. It writes a 400 response on failure.
func bindTaskSecrets(ctx *context.Context, t *agenttasks.Task) bool {
	if len(t.Secrets) > 0 || ctx.Request() == nil {
		return true
	}
	if ctx.Request().Form == nil {
		ctx.Request().ParseForm()
	}
	values := ctx.Request().Form["secrets"]
	if len(values) == 0 {
		return true
	}
	refs, err := decodeSecretRefs(values)
	if err != nil {
		ctx.APIActionFailed("", "task", "Invalid secrets: "+err.Error(), "", http.StatusBadRequest)
		return false
	}
	t.Secrets = refs
	return true
}

// decodeSecretRefs decodes the form values of the secrets: gob encoded
// list (mottainai client) or "name:env:VAR" / "name:file:path" strings.
func decodeSecretRefs(values []string) ([]agenttasks.SecretRef, error) {
	ans := []agenttasks.SecretRef{}
	for _, v := range values {
		if v == "" {
			continue
		}
		var refs []agenttasks.SecretRef
		if err := gob.NewDecoder(strings.NewReader(v)).Decode(&refs); err == nil {
			ans = append(ans, refs...)
			continue
		}
		parts := strings.SplitN(v, ":", 3)
		if len(parts) != 3 {
			return nil, fmt.Errorf("invalid secret %q: expected <name>:env:<VAR> or <name>:file:<path>", v)
		}
		switch parts[1] {
		case "env":
			ans = append(ans, agenttasks.SecretRef{Name: parts[0], Env: parts[2]})
		case "file":
			ans = append(ans, agenttasks.SecretRef{Name: parts[0], File: parts[2]})
		default:
			return nil, fmt.Errorf("invalid secret %q: expected <name>:env:<VAR> or <name>:file:<path>", v)
		}
	}
	return ans, nil
}
