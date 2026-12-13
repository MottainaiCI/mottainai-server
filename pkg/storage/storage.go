/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package storage defines the storages: trees of files (caches,
// datasets, ...) mounted inside the tasks.
//
// A storage has a scope:
//
//   - org: storage of the organization, path org/<org>/_org/<name>.
//     Created by the managers of the organization.
//   - project: storage of a project, path org/<org>/<project>/<name>.
//     Created by the managers or by the administrators of the project.
//   - user: storage of an user inside a project, path
//     org/<org>/<project>/users/<user>/<name>.
//   - personal: storage of an user outside the organizations, path
//     users/<user>/<name>. It's usable only by the tasks of the user.
//
// The storages of org/project/user scope could be used by the tasks of
// the projects listed in Projects (the project of the storage is always
// allowed). The ACL entries grant the access to the users of the same
// organization and to the agents of the organization (agent tokens).
package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	layout "github.com/MottainaiCI/mottainai-server/pkg/layout"
)

const (
	ScopeOrg      = "org"
	ScopeProject  = "project"
	ScopeUser     = "user"
	ScopePersonal = "personal"
)

type Storage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Scope string `json:"scope"`

	OrgID     string `json:"organization_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	Owner     string `json:"owner_id"`

	// Names used to build the path (immutable).
	OrgName     string `json:"organization,omitempty"`
	ProjectName string `json:"project,omitempty"`
	OwnerName   string `json:"owner,omitempty"`

	// Key of the storage inside the area of the storages.
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`

	// Projects of the organization (ids) allowed to use the storage
	// in their tasks, in addition to the project of the storage.
	Projects []string `json:"projects"`
	// ACL entries: users/projects of the organization and agent
	// tokens of the organization (subject agent).
	ACL []acl.Entry `json:"acl"`
	// Only the tasks of the owner could use the storage (user and
	// personal scopes).
	OwnerTasksOnly bool `json:"owner_tasks_only"`

	// Storage cloned from (id).
	ClonedFrom  string `json:"cloned_from,omitempty"`
	CreatedTime string `json:"created_time,omitempty"`
	UpdatedTime string `json:"updated_time,omitempty"`
}

// DocID returns the id of the storage derived from scope, owners and
// name (the uniqueness is guaranteed by the database).
func DocID(scope, orgID, projectID, ownerID, name string) string {
	switch scope {
	case ScopeOrg:
		projectID, ownerID = "", ""
	case ScopeProject:
		ownerID = ""
	case ScopePersonal:
		orgID, projectID = "", ""
	}
	h := sha256.Sum256([]byte(strings.Join([]string{scope, orgID, projectID, ownerID, name}, "\x00")))
	return hex.EncodeToString(h[:16])
}

// Target is where the storage is created.
type Target struct {
	Scope       string
	OrgID       string
	OrgName     string
	ProjectID   string
	ProjectName string
	OwnerID     string
	OwnerName   string
}

// New creates a storage.
func New(name string, t Target) (*Storage, error) {
	if err := layout.ValidateName("storage", name); err != nil {
		return nil, err
	}
	s := &Storage{
		Name:        name,
		Scope:       t.Scope,
		OrgID:       t.OrgID,
		OrgName:     t.OrgName,
		ProjectID:   t.ProjectID,
		ProjectName: t.ProjectName,
		Owner:       t.OwnerID,
		Projects:    []string{},
		ACL:         []acl.Entry{},
		CreatedTime: time.Now().UTC().Format(time.RFC3339),
	}
	switch t.Scope {
	case ScopeOrg:
		s.ProjectID, s.ProjectName = "", ""
		s.Path = layout.OrgStorage(t.OrgName, name)
	case ScopeProject:
		if name == layout.UsersDir {
			return nil, fmt.Errorf("the name %q is reserved", name)
		}
		s.Path = layout.ProjectStorage(t.OrgName, t.ProjectName, name)
	case ScopeUser:
		s.OwnerName = t.OwnerName
		s.Path = layout.ProjectUserStorage(t.OrgName, t.ProjectName, t.OwnerName, name)
		s.OwnerTasksOnly = true
	case ScopePersonal:
		s.OrgID, s.OrgName, s.ProjectID, s.ProjectName = "", "", "", ""
		s.OwnerName = t.OwnerName
		s.Path = layout.PersonalStorage(t.OwnerName, name)
		s.OwnerTasksOnly = true
	default:
		return nil, fmt.Errorf("invalid scope %q (org, project, user, personal)", t.Scope)
	}
	if t.Scope != ScopePersonal && t.OrgID == "" {
		return nil, fmt.Errorf("the storage must be bound to an organization")
	}
	if (t.Scope == ScopeProject || t.Scope == ScopeUser) && t.ProjectID == "" {
		return nil, fmt.Errorf("the storage must be bound to a project")
	}
	if (t.Scope == ScopeUser || t.Scope == ScopePersonal) && t.OwnerName == "" {
		return nil, fmt.Errorf("missing owner of the storage")
	}
	s.ID = DocID(s.Scope, s.OrgID, s.ProjectID, s.Owner, name)
	s.UpdatedTime = s.CreatedTime
	return s, nil
}

func (s *Storage) IsOwner(id string) bool { return id != "" && id == s.Owner }

// AllowsProject returns true if the tasks of the project could use the
// storage.
func (s *Storage) AllowsProject(projectID string) bool {
	if projectID == "" {
		return false
	}
	if s.Scope == ScopeOrg && len(s.Projects) == 0 {
		// The storages of the organization without restrictions are
		// available to all its projects (the caller checks the org).
		return true
	}
	if projectID == s.ProjectID {
		return true
	}
	for _, p := range s.Projects {
		if p == projectID {
			return true
		}
	}
	return false
}

func (s *Storage) Normalize() {
	if s.Projects == nil {
		s.Projects = []string{}
	}
	if s.ACL == nil {
		s.ACL = []acl.Entry{}
	}
}

func (s *Storage) Validate() error {
	if err := layout.ValidateName("storage", s.Name); err != nil {
		return err
	}
	for _, e := range s.ACL {
		if err := e.Validate(); err != nil {
			return err
		}
	}
	return nil
}
