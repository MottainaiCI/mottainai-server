/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package layout defines the tree of the files managed by Mottainai
// inside the areas of the storage backend (directories with the dir
// backend, prefixes of the bucket with the s3 backend).
//
// Namespaces (storage.namespace_path):
//
//	<org>/<project>/ns/<namespace>                project namespaces
//	<org>/<project>/users/<user>/<namespace>      namespaces of an user
//
// Storages (storage.storage_path):
//
//	org/<org>/_org/<storage>                      organization storages
//	org/<org>/<project>/<storage>                 project storages
//	org/<org>/<project>/users/<user>/<storage>    storages of an user in a project
//	users/<user>/<storage>                        personal storages of an user
//
// Artefacts of the tasks (storage.artefact_path):
//
//	<org>/<project>/users/<user>/<task-id>
//
// The names of organizations, projects, users and resources are
// validated before reaching this package: they never contain '/' and
// they are never "." or "..".
package layout

import (
	"fmt"
	"path"
	"regexp"
)

const (
	// Directory of the project namespaces.
	NamespaceProjectDir = "ns"
	// Directory of the users of a project.
	UsersDir = "users"
	// Root of the storages of the organizations.
	StorageOrgRoot = "org"
	// Directory of the storages of an organization.
	StorageOrgDir = "_org"
)

// NameRegex validates the names of namespaces, storages and aliases.
var NameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.+-]{0,127}$`)

// ValidateName checks the name of a resource.
func ValidateName(kind, name string) error {
	if !NameRegex.MatchString(name) {
		return fmt.Errorf("invalid %s name %q: only alphanumeric chars, '.', '_', '+' and '-' are admitted (max 128 chars)", kind, name)
	}
	return nil
}

// ProjectNamespace returns the key of a project namespace.
func ProjectNamespace(org, project, name string) string {
	return path.Join(org, project, NamespaceProjectDir, name)
}

// UserNamespace returns the key of a namespace of an user.
func UserNamespace(org, project, user, name string) string {
	return path.Join(org, project, UsersDir, user, name)
}

// OrgStorage returns the key of a storage of an organization.
func OrgStorage(org, name string) string {
	return path.Join(StorageOrgRoot, org, StorageOrgDir, name)
}

// ProjectStorage returns the key of a storage of a project.
func ProjectStorage(org, project, name string) string {
	return path.Join(StorageOrgRoot, org, project, name)
}

// ProjectUserStorage returns the key of a storage of an user inside a
// project.
func ProjectUserStorage(org, project, user, name string) string {
	return path.Join(StorageOrgRoot, org, project, UsersDir, user, name)
}

// PersonalStorage returns the key of a personal storage of an user.
func PersonalStorage(user, name string) string {
	return path.Join(UsersDir, user, name)
}

// TaskArtefacts returns the key of the artefacts of a task.
func TaskArtefacts(org, project, user, taskID string) string {
	return path.Join(org, project, UsersDir, user, taskID)
}
