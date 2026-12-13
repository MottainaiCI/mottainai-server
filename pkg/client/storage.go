/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	storage "github.com/MottainaiCI/mottainai-server/pkg/storage"
)

// StorageView is a storage returned by the API.
type StorageView struct {
	storage.Storage
	Permission string `json:"permission"`
}

// StorageSpec is the request to create (or clone) a storage.
type StorageSpec struct {
	Organization   string      `json:"organization,omitempty"`
	Project        string      `json:"project,omitempty"`
	Scope          string      `json:"scope,omitempty"`
	Owner          string      `json:"owner,omitempty"`
	Name           string      `json:"name,omitempty"`
	Description    string      `json:"description,omitempty"`
	Projects       []string    `json:"projects,omitempty"`
	ACL            []acl.Entry `json:"acl,omitempty"`
	OwnerTasksOnly *bool       `json:"owner_tasks_only,omitempty"`
}

// StorageUpdate is the request to update a storage.
type StorageUpdate struct {
	Description    *string      `json:"description,omitempty"`
	Projects       *[]string    `json:"projects,omitempty"`
	ACL            *[]acl.Entry `json:"acl,omitempty"`
	OwnerTasksOnly *bool        `json:"owner_tasks_only,omitempty"`
}

// StorageFilter filters the list of the storages.
type StorageFilter struct {
	Org     string
	Project string
	Scope   string
}

// StorageResolve returns the storage of a reference: <id>, the path
// (org/<org>/..., users/<user>/<name>) or a relative reference (<name>,
// ~/<name>, ~<user>/<name>, _org/<name>, ~~/<name>) with the context.
func StorageResolve(c HttpClient, ref string, rc RefContext) (*StorageView, error) {
	var s StorageView
	opts := rc.options(map[string]interface{}{"ref": ref})
	if err := routeCall(c, v1.Schema.GetStorageRoute("resolve"), opts, nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func storageID(c HttpClient, ref string, rc RefContext) (string, error) {
	if isID(ref) {
		return ref, nil
	}
	s, err := StorageResolve(c, ref, rc)
	if err != nil {
		return "", err
	}
	return s.ID, nil
}

func storageCall(c HttpClient, route, ref string, rc RefContext, body, target interface{}) error {
	id, err := storageID(c, ref, rc)
	if err != nil {
		return err
	}
	opts := rc.options(map[string]interface{}{":id": id})
	return routeCall(c, v1.Schema.GetStorageRoute(route), opts, body, target)
}

// StorageList returns the storages visible to the user.
func StorageList(c HttpClient, f StorageFilter) ([]StorageView, error) {
	list := []StorageView{}
	opts := map[string]interface{}{}
	for k, v := range map[string]string{"org": f.Org, "project": f.Project, "scope": f.Scope} {
		if v != "" {
			opts[k] = v
		}
	}
	err := routeCall(c, v1.Schema.GetStorageRoute("show_all"), opts, nil, &list)
	return list, err
}

// StorageCreate creates a storage.
func StorageCreate(c HttpClient, spec StorageSpec) (*StorageView, error) {
	var s StorageView
	if err := routeCall(c, v1.Schema.GetStorageRoute("create"), nil, spec, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// StorageUpdateOptions updates a storage.
func StorageUpdateOptions(c HttpClient, ref string, rc RefContext, u StorageUpdate) (*StorageView, error) {
	var s StorageView
	if err := storageCall(c, "update", ref, rc, u, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// StorageSetProjects replaces the projects allowed to use the storage.
func StorageSetProjects(c HttpClient, ref string, rc RefContext, projects []string) (*StorageView, error) {
	var s StorageView
	if projects == nil {
		projects = []string{}
	}
	if err := storageCall(c, "projects", ref, rc, map[string]interface{}{"projects": projects}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// StorageClone copies the storage in a new storage.
func StorageClone(c HttpClient, ref string, rc RefContext, spec StorageSpec) (*StorageView, *SyncReport, error) {
	var res struct {
		Storage *StorageView `json:"storage"`
		Report  *SyncReport  `json:"report"`
	}
	if err := storageCall(c, "clone", ref, rc, spec, &res); err != nil {
		return nil, nil, err
	}
	return res.Storage, res.Report, nil
}

// StorageDelete removes a storage.
func StorageDelete(c HttpClient, ref string, rc RefContext) error {
	return storageCall(c, "delete", ref, rc, nil, nil)
}

// StorageFiles returns the files of a storage.
func StorageFiles(c HttpClient, ref string, rc RefContext) ([]string, error) {
	list := []string{}
	err := storageCall(c, "show_artefacts", ref, rc, nil, &list)
	return list, err
}

// StorageRemovePaths removes files or directories of the storage.
func StorageRemovePaths(c HttpClient, ref string, rc RefContext, paths ...string) error {
	return storageCall(c, "remove_path", ref, rc, map[string]interface{}{"paths": paths}, nil)
}

// StorageEntries returns the files of a storage with size and symlink
// targets.
func StorageEntries(c HttpClient, ref string, rc RefContext) ([]blobstore.Entry, error) {
	id, err := storageID(c, ref, rc)
	if err != nil {
		return nil, err
	}
	list := []blobstore.Entry{}
	opts := rc.options(map[string]interface{}{":id": id, "details": "true"})
	err = routeCall(c, v1.Schema.GetStorageRoute("show_artefacts"), opts, nil, &list)
	return list, err
}
