/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package namespaces is the API of namespaces and of their global
// aliases.
package namespaces

import (
	"mime/multipart"
	"net/http"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	quotas "github.com/MottainaiCI/mottainai-server/pkg/api/v1/quotas"
	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	quota "github.com/MottainaiCI/mottainai-server/pkg/quota"

	echo "github.com/labstack/echo/v5"
)

// Register registers the routes of namespaces and aliases.
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetNamespaceRoute

	r("show_all").ToEcho(g, ListNamespaces(h), common.SignIn)
	r("create").ToEcho(g, CreateNamespace(h), common.SignIn)
	// The agents resolve the namespaces of the tasks.
	r("resolve").ToEcho(g, ResolveNamespace(h), common.SignInOrAgent)
	r("show").ToEcho(g, ShowNamespace(h), common.SignInOrAgent)
	r("update").ToEcho(g, UpdateNamespace(h), common.SignIn)
	r("delete").ToEcho(g, DeleteNamespace(h), common.SignIn)

	r("show_artefacts").ToEcho(g, ListFiles(h), common.SignInOrAgent)
	r("upload").ToEcho(g, UploadFile(h), common.SignIn)
	r("remove").ToEcho(g, RemoveFiles(h), common.SignIn)

	r("tag").ToEcho(g, PublishTask(h, true), common.SignIn)
	r("append").ToEcho(g, PublishTask(h, false), common.SignIn)
	r("archive").ToEcho(g, DownloadArchive(h), common.SignInOrAgent)
	r("archive_upload").ToEcho(g, UploadArchive(h), common.SignIn)
	r("archive_export").ToEcho(g, ExportArchive(h), common.SignInOrAgent)
	r("sync").ToEcho(g, SyncNamespace(h, false), common.SignIn)
	r("clone").ToEcho(g, SyncNamespace(h, true), common.SignIn)
	r("migrate").ToEcho(g, MigrateNamespace(h), common.SignIn)
	r("migrate_cancel").ToEcho(g, CancelMigration(h), common.SignIn)
	r("backends").ToEcho(g, ListBackends(h), common.SignIn)

	a := v1.Schema.GetAliasRoute
	a("show_all").ToEcho(g, ListAliases(h), common.SignIn)
	a("show").ToEcho(g, ShowAlias(h), common.SignIn)
	a("set").ToEcho(g, SetAlias(h), common.SignIn)
	a("delete").ToEcho(g, DeleteAlias(h), common.SignIn)
}

// refContext returns the context of the relative references of the
// request: the query parameters org/project, or the project of the task
// (?task=<id>) for the agents.
func refContext(h *api.Handler, c *echo.Context) (orgmanager.RefContext, orgmanager.Actor, error) {
	ctx := common.Ctx(c)
	actor := common.Actor(c)
	rc := orgmanager.RefContext{UserID: actor.ID}

	if taskID := c.QueryParam("task"); taskID != "" {
		task, err := h.DB().Driver.GetTask(h.Config(), taskID)
		if err != nil || task.ID == "" {
			return rc, actor, echo.NewHTTPError(http.StatusNotFound, "task not found")
		}
		if ctx.IsAgent() {
			if !ctx.AgentCanAccessTask(&task) && !ctx.AgentCanReadTaskArtefacts(&task) {
				return rc, actor, echo.NewHTTPError(http.StatusForbidden, "permission denied")
			}
			// The agents act on behalf of the owner of the task.
			actor = orgmanager.Actor{ID: task.Owner}
		} else if !ctx.CheckTaskPermissions(&task) {
			return rc, actor, echo.NewHTTPError(http.StatusForbidden, "permission denied")
		}
		p, err := h.DB().Driver.GetProject(task.ProjectID)
		if err == nil {
			rc.OrgID, rc.ProjectID = p.OrgID, p.ID
		}
		rc.UserID = task.Owner
		return rc, actor, nil
	}

	if org := c.QueryParam("org"); org != "" {
		o, err := h.Manager().GetOrganization(org)
		if err != nil {
			return rc, actor, err
		}
		rc.OrgID = o.ID
		if pname := c.QueryParam("project"); pname != "" {
			p, err := h.DB().Driver.GetProjectByName(o.ID, pname)
			if err != nil || p.ID == "" {
				return rc, actor, echo.NewHTTPError(http.StatusNotFound, "project not found")
			}
			rc.ProjectID = p.ID
		}
	}
	return rc, actor, nil
}

// ListNamespaces returns the namespaces visible to the user.
//
// GET /api/v1/namespaces?org=&project=&scope=&owner=
func ListNamespaces(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		f := orgmanager.NamespaceFilter{
			Org:     c.QueryParam("org"),
			Project: c.QueryParam("project"),
			Scope:   c.QueryParam("scope"),
			Owner:   c.QueryParam("owner"),
		}
		list, err := h.Manager().ListNamespaces(common.Actor(c), f)
		return common.Reply(c, list, err)
	}
}

// CreateNamespace creates a namespace.
//
// POST /api/v1/namespaces
func CreateNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.NamespaceSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		// The directory is created after the quota: the provider could
		// create a dataset or a subvolume.
		n, err := h.Manager().CreateNamespace(common.Actor(c), spec, nil)
		if err != nil {
			return common.Error(c, err)
		}
		ctx := c.Request().Context()
		if err := quotas.OnNamespaceCreated(ctx, h, &n.Namespace); err != nil {
			h.Manager().DeleteNamespace(orgmanager.Actor{SysAdmin: true}, n.ID, orgmanager.RefContext{}, nil)
			return common.Error(c, err)
		}
		if err := h.Backend().EnsureDir(ctx, blobstore.AreaNamespaces, n.Path); err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusCreated, n)
	}
}

// namespace returns the namespace of the request (:id or ?ref=) with
// the permission requested.
func namespace(h *api.Handler, c *echo.Context, need acl.Perm) (*orgmanager.NamespaceView, orgmanager.RefContext, orgmanager.Actor, error) {
	rc, actor, err := refContext(h, c)
	if err != nil {
		return nil, rc, actor, err
	}
	ref := c.Param("id")
	if ref == "" {
		ref = c.QueryParam("ref")
	}
	if ref == "" {
		return nil, rc, actor, echo.NewHTTPError(http.StatusBadRequest, "missing namespace")
	}
	ctx := common.Ctx(c)
	if ctx.IsAgent() && c.QueryParam("task") == "" {
		// Agents without task: only the namespaces of their
		// organization (read).
		n, err := h.Manager().LookupNamespace(ref, rc)
		if err != nil {
			return nil, rc, actor, err
		}
		if need > acl.PermRead || !ctx.AgentCanReadNamespace(n.ID) {
			return nil, rc, actor, orgmanager.ErrForbidden
		}
		v, err := h.Manager().ShowNamespace(orgmanager.Actor{SysAdmin: true}, n.ID, rc)
		return v, rc, actor, err
	}
	n, err := h.Manager().Namespace(actor, ref, rc, need)
	if err != nil {
		return nil, rc, actor, err
	}
	v, err := h.Manager().ShowNamespace(actor, n.ID, rc)
	return v, rc, actor, err
}

// ResolveNamespace resolves a reference.
//
// GET /api/v1/namespaces/resolve?ref=<ref>[&org=&project=|&task=]
func ResolveNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, _, _, err := namespace(h, c, acl.PermRead)
		return common.Reply(c, n, err)
	}
}

// ShowNamespace returns a namespace.
//
// GET /api/v1/namespaces/:id
func ShowNamespace(h *api.Handler) echo.HandlerFunc {
	return ResolveNamespace(h)
}

// UpdateNamespace updates description, visibility, cache options and
// ACL of a namespace.
//
// PUT /api/v1/namespaces/:id
func UpdateNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, err := common.BindJSON[orgmanager.NamespaceUpdate](c)
		if err != nil {
			return common.Error(c, err)
		}
		rc, actor, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		n, err := h.Manager().UpdateNamespace(actor, c.Param("id"), rc, u)
		return common.Reply(c, n, err)
	}
}

// MigrateNamespace starts the migration of the files of the namespace to
// another backend (the namespace is read-only until the end).
//
// POST /api/v1/namespaces/:id/migrate
func MigrateNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.NamespaceMigrationSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		rc, actor, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		n, err := h.Manager().MigrateNamespace(actor, c.Param("id"), rc, spec)
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusAccepted, n)
	}
}

// CancelMigration cancels a failed migration (?force=true also a running
// one).
//
// DELETE /api/v1/namespaces/:id/migrate
func CancelMigration(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		rc, actor, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		n, err := h.Manager().CancelNamespaceMigration(actor, c.Param("id"), rc, c.QueryParam("force") == "true")
		return common.Reply(c, n, err)
	}
}

// ListBackends returns the backends of the namespaces with their details
// (superadmins; the users use the backends of the organization).
//
// GET /api/v1/namespace-backends
func ListBackends(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		l, err := h.Manager().NamespaceBackends(common.Actor(c))
		return common.Reply(c, l, err)
	}
}

// DeleteNamespace removes a namespace with its files and aliases.
//
// DELETE /api/v1/namespaces/:id
func DeleteNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		rc, actor, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		n, err := h.Manager().Namespace(actor, c.Param("id"), rc, acl.PermAdmin)
		if err != nil {
			return common.Error(c, err)
		}
		// The quota (dataset/subvolume) is removed before the data.
		if err := quotas.OnDeleted(c.Request().Context(), h, quota.KindNamespace, n.ID); err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, nil, h.Manager().DeleteNamespace(actor, n.ID, rc, h.Backend()))
	}
}

// ListFiles returns the files of the namespace (paths with a leading
// '/').
//
// GET /api/v1/namespaces/:id/files
func ListFiles(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, _, _, err := namespace(h, c, acl.PermRead)
		if err != nil {
			return common.Error(c, err)
		}
		if c.QueryParam("details") == "true" {
			// Files with size and symlink targets.
			entries, err := blobstore.ListEntries(c.Request().Context(), h.Backend(), blobstore.AreaNamespaces, n.Path)
			return common.Reply(c, entries, err)
		}
		files, err := h.Backend().List(c.Request().Context(), blobstore.AreaNamespaces, n.Path)
		return common.Reply(c, files, err)
	}
}

// UploadForm is the multipart form of the upload of a file.
type UploadForm struct {
	// Directory of the file inside the namespace.
	Path string `form:"path"`
	// Name of the file (default the name of the uploaded file).
	Name       string                `form:"name"`
	FileUpload *multipart.FileHeader `form:"file"`
	// Target of a symlink (instead of the file): it must be relative and
	// stay inside the resource. The links are never followed.
	Symlink string `form:"symlink"`
}

// UploadFile uploads a file in the namespace (write permission).
//
// POST /api/v1/namespaces/:id/files
func UploadFile(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var f UploadForm
		if err := binding.Bind(c, &f); err != nil {
			return common.Error(c, err)
		}
		if f.FileUpload == nil && f.Symlink == "" {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "missing file"))
		}
		n, _, actor, err := namespace(h, c, acl.PermWrite)
		if err != nil {
			return common.Error(c, err)
		}
		name := f.Name
		if name == "" && f.FileUpload != nil {
			name = f.FileUpload.Filename
		}
		key, err := blobstore.CleanKey(n.Path, f.Path, name)
		if err != nil {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		if f.Symlink != "" {
			if err := blobstore.ValidateSymlink(n.Path, key, f.Symlink); err != nil {
				return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
			}
			if err := h.Backend().PutSymlink(c.Request().Context(), blobstore.AreaNamespaces, key, f.Symlink); err != nil {
				return common.Error(c, err)
			}
			return common.Reply(c, nil, nil)
		}
		file, err := f.FileUpload.Open()
		if err != nil {
			return common.Error(c, err)
		}
		defer file.Close()
		if err := h.Backend().Put(c.Request().Context(), blobstore.AreaNamespaces,
			key, file, f.FileUpload.Size); err != nil {
			return common.Error(c, err)
		}
		h.Manager().TouchNamespace(actor, &n.Namespace, "upload")
		return common.Reply(c, nil, nil)
	}
}

// RemoveSpec is the list of files (or directories) to remove.
type RemoveSpec struct {
	Paths []string `json:"paths"`
}

// RemoveFiles removes files or directories of the namespace.
//
// DELETE /api/v1/namespaces/:id/files {"paths": [...]} or ?path=
func RemoveFiles(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[RemoveSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		if p := c.QueryParam("path"); p != "" {
			spec.Paths = append(spec.Paths, p)
		}
		if len(spec.Paths) == 0 {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "missing paths"))
		}
		n, _, actor, err := namespace(h, c, acl.PermWrite)
		if err != nil {
			return common.Error(c, err)
		}
		for _, p := range spec.Paths {
			key, err := blobstore.CleanKey(n.Path, p)
			if err != nil || key == n.Path {
				return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "invalid path "+p))
			}
			if err := h.Backend().Delete(c.Request().Context(), blobstore.AreaNamespaces, key); err != nil {
				return common.Error(c, err)
			}
		}
		h.Manager().TouchNamespace(actor, &n.Namespace, "remove")
		return common.Reply(c, nil, nil)
	}
}

// PublishSpec is the request to publish the artefacts of a task.
type PublishSpec struct {
	Task    string   `json:"task"`
	Filters []string `json:"filters,omitempty"`
}

// PublishTask publishes the artefacts of a task in the namespace: with
// tag the namespace becomes equal to the artefacts (only the changed
// files are copied), with append the files are added.
//
// POST /api/v1/namespaces/:id/tag
// POST /api/v1/namespaces/:id/append
func PublishTask(h *api.Handler, tag bool) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[PublishSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		task, err := h.DB().Driver.GetTask(h.Config(), spec.Task)
		if err != nil || task.ID == "" {
			return common.Error(c, echo.NewHTTPError(http.StatusNotFound, "task not found"))
		}
		ctx := common.Ctx(c)
		if !ctx.CheckTaskPermissions(&task) {
			return nil
		}
		rc, actor, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		report, err := h.Manager().PublishArtefacts(c.Request().Context(), actor, c.Param("id"), rc,
			orgmanager.TaskArtefacts{TaskID: task.ID, Key: task.ArtefactsDir(), ProjectID: task.ProjectID},
			tag, spec.Filters, h.Backend())
		return common.Reply(c, report, err)
	}
}

// SyncNamespace synchronizes the namespace from another namespace. The
// clone is a sync with delete.
//
// POST /api/v1/namespaces/:id/sync
// POST /api/v1/namespaces/:id/clone
func SyncNamespace(h *api.Handler, clone bool) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.NamespaceSyncSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		if clone {
			spec.Delete = true
		}
		rc, actor, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		report, err := h.Manager().SyncNamespace(c.Request().Context(), actor, c.Param("id"), rc,
			spec, h.Backend())
		return common.Reply(c, report, err)
	}
}

// ListAliases returns the aliases of the namespaces readable by the
// user.
//
// GET /api/v1/aliases
func ListAliases(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := h.Manager().ListAliases(common.Actor(c))
		return common.Reply(c, list, err)
	}
}

// ShowAlias returns an alias with its namespace.
//
// GET /api/v1/aliases/:alias
func ShowAlias(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		al, err := h.Manager().GetAlias(c.Param("alias"))
		if err != nil {
			return common.Error(c, err)
		}
		if _, err := h.Manager().Namespace(common.Actor(c), al.NamespaceID,
			orgmanager.RefContext{}, acl.PermRead); err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, al, nil)
	}
}

// SetAlias creates the global alias of a namespace (unique in the
// installation): the namespace is exposed under /direct/<alias>.
//
// PUT /api/v1/aliases/:alias {"namespace": "<ref>"}
func SetAlias(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.AliasSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		rc, actor, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		al, err := h.Manager().SetAlias(actor, c.Param("alias"), spec, rc)
		return common.Reply(c, al, err)
	}
}

// DeleteAlias removes an alias.
//
// DELETE /api/v1/aliases/:alias
func DeleteAlias(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return common.Reply(c, nil, h.Manager().DeleteAlias(common.Actor(c), c.Param("alias")))
	}
}

// DownloadArchive returns the files of the namespace as tar stream
// (?compression=none|gz|zstd|xz|bz2, ?filter=<regex>). The symlinks are
// symlink entries.
//
// GET /api/v1/namespaces/:id/archive
func DownloadArchive(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, _, _, err := namespace(h, c, acl.PermRead)
		if err != nil {
			return common.Error(c, err)
		}
		return common.SendArchive(c, h.Backend(), blobstore.AreaNamespaces, n.Path)
	}
}

// ExportArchive returns the files of the namespace as tar stream
// selected and renamed by the specfile of the body
// ({"compression": "zstd", "filters": [], "spec": {...}}, JSON or YAML).
//
// POST /api/v1/namespaces/:id/archive/export
func ExportArchive(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, _, _, err := namespace(h, c, acl.PermRead)
		if err != nil {
			return common.Error(c, err)
		}
		return common.ExportArchive(c, h.Backend(), blobstore.AreaNamespaces, n.Path)
	}
}

// UploadArchive extracts in the namespace the tar stream of the body
// (?compression=): the entries that escape the namespace are skipped.
// With a multipart body the part "spec" (specfile of tar-formers)
// filters and renames the entries of the part "archive".
//
// POST /api/v1/namespaces/:id/archive
func UploadArchive(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, _, actor, err := namespace(h, c, acl.PermWrite)
		if err != nil {
			return common.Error(c, err)
		}
		// ?path=: directory of the namespace where the stream is extracted.
		root, err := blobstore.CleanKey(n.Path, c.QueryParam("path"))
		if err != nil {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		report, err := common.ReceiveArchive(c, h.Backend(), blobstore.AreaNamespaces, root)
		if err != nil {
			return common.Error(c, err)
		}
		h.Manager().TouchNamespace(actor, &n.Namespace, "upload")
		return common.Reply(c, report, nil)
	}
}
