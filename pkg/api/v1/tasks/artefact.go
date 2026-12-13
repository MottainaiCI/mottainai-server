/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"net/http"

	"errors"
	"fmt"
	"mime/multipart"

	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

type ArtefactForm struct {
	TaskID     string                `form:"id" binding:"Required"`
	Name       string                `form:"name"`
	Path       string                `form:"path"`
	FileUpload *multipart.FileHeader `form:"file"`
	// Target of a symlink (instead of the file): relative and inside the
	// artefacts of the task.
	Symlink string `form:"symlink"`
}

func AllArtefactList(ctx *context.Context, db *database.Database) {
	artefacts := db.Driver.AllArtefacts()
	ctx.JSON(200, artefacts)
}

func ArtefactList(ctx *context.Context, db *database.Database) error {

	if !ctx.IsLogged && !ctx.IsAgent() {
		ctx.NoPermission()
		return nil
	}

	id := ctx.Param("id")
	if ctx.IsAgent() {
		// Artefacts of a task of the organization (e.g. root task).
		t, err := db.Driver.GetTask(db.Config, id)
		if err != nil || !ctx.AgentCanReadTaskArtefacts(&t) {
			ctx.NoPermission()
			return nil
		}
		ctx.JSON(200, t.ArtefactsFrom(blobstore.Default(), db.Config.GetStorage().ArtefactPath))
		return nil
	}
	// artefacts, err := db.Driver.GetTaskArtefacts(id)
	// if err != nil {
	// 	panic(err)
	// }

	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	// A scoped token never gets the community access outside its scope.
	cMode := cModeSet.Value == "true" && !ctx.Actor().IsScoped()
	// ns, err := db.SearchNamespace(name)
	// if err != nil {
	// 	ctx.JSON(200, ns)
	// }
	t, err := db.Driver.GetTask(db.Config, id)
	if !cMode && !ctx.CheckTaskPermissions(&t) {
		ctx.NoPermission()
		return nil
	}
	if err != nil {
		return err
	}

	artefacts := t.ArtefactsFrom(blobstore.Default(), db.Config.GetStorage().ArtefactPath)

	ctx.JSON(200, artefacts)
	return nil
}

func ArtefactUpload(uf ArtefactForm, ctx *context.Context, db *database.Database) error {

	if uf.TaskID == "" {
		return errors.New("Invalid artefact without task id")
	}

	fmt.Println(fmt.Sprintf("[%s] Receiving artefact %s for path %s.",
		uf.TaskID, uf.Name, uf.Path))

	if uf.FileUpload == nil && uf.Symlink == "" {
		return errors.New("missing file")
	}

	task, err := db.Driver.GetTask(db.Config, uf.TaskID)
	if err != nil {
		return err
	}

	if task.ID == "" {
		return errors.New("Invalid task id")
	}

	if !ctx.CheckTaskAccess(&task) {
		return nil
	}

	key, err := blobstore.CleanKey(task.ArtefactsDir(), uf.Path, uf.Name)
	if err != nil {
		return err
	}
	if uf.Symlink != "" {
		if err := blobstore.ValidateSymlink(task.ArtefactsDir(), key, uf.Symlink); err != nil {
			ctx.APIActionFailed(task.ID, "artefact", err.Error(), "", 400)
			return nil
		}
		if err := blobstore.Default().PutSymlink(ctx.Request().Context(), blobstore.AreaArtefacts, key, uf.Symlink); err != nil {
			return err
		}
		ctx.APIActionSuccess()
		return nil
	}
	file, err := uf.FileUpload.Open()
	if err != nil {
		return err
	}
	defer file.Close()
	err = blobstore.Default().Put(ctx.Request().Context(), blobstore.AreaArtefacts,
		key, file, uf.FileUpload.Size)
	if err != nil {
		fmt.Println(fmt.Sprintf("[%s] Error on copy file %s: %s.",
			task.ID, uf.Name, err.Error()))
		return err
	}

	db.Driver.CreateArtefact(map[string]interface{}{
		"name": uf.Name,
		"path": uf.Path,
		"task": task.ID,
		//"namespace": task.Namespace,
	})

	ctx.APIActionSuccess()
	return nil
}

// artefactsReadable returns the task if the caller could read its
// artefacts (agents of the organization, users that manage the task or,
// in community mode, every user).
func artefactsReadable(ctx *context.Context, db *database.Database) (*agenttasks.Task, bool) {
	if !ctx.IsLogged && !ctx.IsAgent() {
		ctx.NoPermission()
		return nil, false
	}
	t, err := db.Driver.GetTask(db.Config, ctx.Param("id"))
	if err != nil || t.ID == "" {
		ctx.NotFound()
		return nil, false
	}
	if ctx.IsAgent() {
		if !ctx.AgentCanReadTaskArtefacts(&t) {
			ctx.NoPermission()
			return nil, false
		}
		return &t, true
	}
	cModeSet, _ := db.Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
	if cModeSet.Value == "true" && ctx.InTokenScope(t.ProjectID) {
		return &t, true
	}
	if !ctx.CheckTaskPermissions(&t) {
		return nil, false
	}
	return &t, true
}

// ArtefactArchive returns the artefacts of the task as tar stream
// (?compression=, ?filter=).
//
// GET /api/v1/tasks/:id/artefacts/archive
func ArtefactArchive(ctx *context.Context, db *database.Database) error {
	t, ok := artefactsReadable(ctx, db)
	if !ok {
		return nil
	}
	return common.SendArchive(ctx.Context, blobstore.Default(), blobstore.AreaArtefacts, t.ArtefactsDir())
}

// ArtefactArchiveExport returns the artefacts of the task as tar
// stream selected and renamed by the specfile of the body (see
// common.ExportRequest).
//
// POST /api/v1/tasks/:id/artefacts/archive/export
func ArtefactArchiveExport(ctx *context.Context, db *database.Database) error {
	t, ok := artefactsReadable(ctx, db)
	if !ok {
		return nil
	}
	return common.ExportArchive(ctx.Context, blobstore.Default(), blobstore.AreaArtefacts, t.ArtefactsDir())
}

// ArtefactArchiveUpload extracts the tar stream of the body in the
// artefacts of the task (agent of the task): the entries that escape
// the artefacts are skipped. With a multipart body the part "spec"
// (specfile of tar-formers) filters and renames the entries of the part
// "archive".
//
// POST /api/v1/tasks/:id/artefacts/archive
func ArtefactArchiveUpload(ctx *context.Context, db *database.Database) error {
	t, err := db.Driver.GetTask(db.Config, ctx.Param("id"))
	if err != nil || t.ID == "" {
		ctx.NotFound()
		return nil
	}
	if !ctx.CheckTaskAccess(&t) {
		return nil
	}
	report, err := common.ReceiveArchive(ctx.Context, blobstore.Default(), blobstore.AreaArtefacts, t.ArtefactsDir())
	if err != nil {
		return common.Error(ctx.Context, err)
	}
	return ctx.JSON(http.StatusOK, report)
}
