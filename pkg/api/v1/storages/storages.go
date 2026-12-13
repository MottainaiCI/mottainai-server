/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package storages is the API of the storages.
package storages

import (
	"mime/multipart"
	"net/http"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"

	echo "github.com/labstack/echo/v5"
)

// Register registers the routes of the storages.
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetStorageRoute

	r("show_all").ToEcho(g, ListStorages(h), common.SignIn)
	r("create").ToEcho(g, CreateStorage(h), common.SignIn)
	r("resolve").ToEcho(g, ShowStorage(h), common.SignIn)
	r("show").ToEcho(g, ShowStorage(h), common.SignIn)
	r("update").ToEcho(g, UpdateStorage(h), common.SignIn)
	r("delete").ToEcho(g, DeleteStorage(h), common.SignIn)
	r("show_artefacts").ToEcho(g, ListFiles(h), common.SignIn)
	r("upload").ToEcho(g, UploadFile(h), common.SignIn)
	r("remove_path").ToEcho(g, RemoveFiles(h), common.SignIn)
	r("clone").ToEcho(g, CloneStorage(h), common.SignIn)
	r("projects").ToEcho(g, SetProjects(h), common.SignIn)
}

// refContext returns the context of the relative references
// (?org=&project=).
func refContext(h *api.Handler, c *echo.Context) (orgmanager.RefContext, error) {
	rc := orgmanager.RefContext{UserID: common.Actor(c).ID}
	if org := c.QueryParam("org"); org != "" {
		o, err := h.Manager().GetOrganization(org)
		if err != nil {
			return rc, err
		}
		rc.OrgID = o.ID
		if pname := c.QueryParam("project"); pname != "" {
			p, err := h.DB().Driver.GetProjectByName(o.ID, pname)
			if err != nil || p.ID == "" {
				return rc, echo.NewHTTPError(http.StatusNotFound, "project not found")
			}
			rc.ProjectID = p.ID
		}
	}
	return rc, nil
}

func storageRef(c *echo.Context) string {
	if id := c.Param("id"); id != "" {
		return id
	}
	return c.QueryParam("ref")
}

// ListStorages returns the storages visible to the user.
//
// GET /api/v1/storages?org=&project=&scope=
func ListStorages(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := h.Manager().ListStorages(common.Actor(c), orgmanager.StorageFilter{
			Org:     c.QueryParam("org"),
			Project: c.QueryParam("project"),
			Scope:   c.QueryParam("scope"),
		})
		return common.Reply(c, list, err)
	}
}

// CreateStorage creates a storage.
//
// POST /api/v1/storages
func CreateStorage(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.StorageSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		s, err := h.Manager().CreateStorage(common.Actor(c), spec, h.Backend())
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusCreated, s)
	}
}

// ShowStorage returns a storage (by id or reference).
//
// GET /api/v1/storages/:id
// GET /api/v1/storages/resolve?ref=<ref>[&org=&project=]
func ShowStorage(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		s, err := h.Manager().ShowStorage(common.Actor(c), storageRef(c), rc)
		return common.Reply(c, s, err)
	}
}

// UpdateStorage updates description, projects, ACL and reservation of
// a storage.
//
// PUT /api/v1/storages/:id
func UpdateStorage(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, err := common.BindJSON[orgmanager.StorageUpdate](c)
		if err != nil {
			return common.Error(c, err)
		}
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		s, err := h.Manager().UpdateStorage(common.Actor(c), storageRef(c), rc, u)
		return common.Reply(c, s, err)
	}
}

// ProjectsSpec is the list of the projects allowed to use a storage.
type ProjectsSpec struct {
	Projects []string `json:"projects"`
}

// SetProjects replaces the projects of the organization allowed to use
// the storage.
//
// PUT /api/v1/storages/:id/projects
func SetProjects(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[ProjectsSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		if spec.Projects == nil {
			spec.Projects = []string{}
		}
		s, err := h.Manager().SetStorageProjects(common.Actor(c), storageRef(c), rc, spec.Projects)
		return common.Reply(c, s, err)
	}
}

// DeleteStorage removes the storage and its files.
//
// DELETE /api/v1/storages/:id
func DeleteStorage(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, nil, h.Manager().DeleteStorage(common.Actor(c), storageRef(c), rc, h.Backend()))
	}
}

// CloneStorage copies the storage in a new storage (e.g. in another
// project of the organization).
//
// POST /api/v1/storages/:id/clone
func CloneStorage(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		spec, err := common.BindJSON[orgmanager.StorageSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		s, report, err := h.Manager().CloneStorage(c.Request().Context(), common.Actor(c),
			storageRef(c), rc, spec, h.Backend())
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusCreated, map[string]interface{}{
			"storage": s,
			"report":  report,
		})
	}
}

// ListFiles returns the files of the storage.
//
// GET /api/v1/storages/:id/files
func ListFiles(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		s, err := h.Manager().Storage(common.Actor(c), storageRef(c), rc, acl.PermRead)
		if err != nil {
			return common.Error(c, err)
		}
		if c.QueryParam("details") == "true" {
			// Files with size and symlink targets.
			entries, err := blobstore.ListEntries(c.Request().Context(), h.Backend(), blobstore.AreaStorages, s.Path)
			return common.Reply(c, entries, err)
		}
		files, err := h.Backend().List(c.Request().Context(), blobstore.AreaStorages, s.Path)
		return common.Reply(c, files, err)
	}
}

// UploadForm is the multipart form of the upload of a file.
type UploadForm struct {
	Path       string                `form:"path"`
	Name       string                `form:"name"`
	FileUpload *multipart.FileHeader `form:"file"`
	// Target of a symlink (instead of the file): it must be relative and
	// stay inside the resource. The links are never followed.
	Symlink string `form:"symlink"`
}

// UploadFile uploads a file in the storage (write permission).
//
// POST /api/v1/storages/:id/files
func UploadFile(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var f UploadForm
		if err := binding.Bind(c, &f); err != nil {
			return common.Error(c, err)
		}
		if f.FileUpload == nil && f.Symlink == "" {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "missing file"))
		}
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		s, err := h.Manager().Storage(common.Actor(c), storageRef(c), rc, acl.PermWrite)
		if err != nil {
			return common.Error(c, err)
		}
		name := f.Name
		if name == "" && f.FileUpload != nil {
			name = f.FileUpload.Filename
		}
		key, err := blobstore.CleanKey(s.Path, f.Path, name)
		if err != nil {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		if f.Symlink != "" {
			if err := blobstore.ValidateSymlink(s.Path, key, f.Symlink); err != nil {
				return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
			}
			if err := h.Backend().PutSymlink(c.Request().Context(), blobstore.AreaStorages, key, f.Symlink); err != nil {
				return common.Error(c, err)
			}
			return common.Reply(c, nil, nil)
		}
		file, err := f.FileUpload.Open()
		if err != nil {
			return common.Error(c, err)
		}
		defer file.Close()
		err = h.Backend().Put(c.Request().Context(), blobstore.AreaStorages, key, file, f.FileUpload.Size)
		return common.Reply(c, nil, err)
	}
}

// RemoveSpec is the list of files (or directories) to remove.
type RemoveSpec struct {
	Paths []string `json:"paths"`
}

// RemoveFiles removes files or directories of the storage.
//
// DELETE /api/v1/storages/:id/files {"paths": [...]} or ?path=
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
		rc, err := refContext(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		s, err := h.Manager().Storage(common.Actor(c), storageRef(c), rc, acl.PermWrite)
		if err != nil {
			return common.Error(c, err)
		}
		for _, p := range spec.Paths {
			key, err := blobstore.CleanKey(s.Path, p)
			if err != nil || key == s.Path {
				return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, "invalid path "+p))
			}
			if err := h.Backend().Delete(c.Request().Context(), blobstore.AreaStorages, key); err != nil {
				return common.Error(c, err)
			}
		}
		return common.Reply(c, nil, nil)
	}
}
