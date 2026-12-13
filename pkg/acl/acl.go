/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package acl implements the access control lists of namespaces,
// storages and secrets.
//
// A resource without ACL keeps the legacy behaviour: namespaces are
// readable by every logged user and writable by the owner, storages and
// secrets are accessible only by the owner. System admins/managers and
// the owner of the resource always have full access.
//
// When a resource has an ACL it's bound to an organization: the
// organization owners/admins administer it (they can change the ACL),
// and the access is granted by the visibility and by the entries:
//
//   - visibility private: only the entries.
//   - visibility internal: read access to every member of the organization.
//   - visibility public: read access to every logged user.
//   - entries: user, organization (members) or project (members and admins
//     of the project) with read, write or admin permission.
package acl

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
)

// Kind of the resources protected by ACL.
type Kind string

const (
	KindNamespace Kind = "namespace"
	KindStorage   Kind = "storage"
	KindSecret    Kind = "secret"
)

func NewKind(s string) (Kind, error) {
	switch Kind(s) {
	case KindNamespace, KindStorage, KindSecret:
		return Kind(s), nil
	}
	return "", fmt.Errorf("invalid resource kind %q (namespace, storage, secret)", s)
}

// Perm is the access level on a resource.
type Perm int

const (
	PermNone Perm = iota
	PermRead
	PermWrite
	PermAdmin
)

func (p Perm) String() string {
	switch p {
	case PermRead:
		return "read"
	case PermWrite:
		return "write"
	case PermAdmin:
		return "admin"
	}
	return "none"
}

func NewPerm(s string) (Perm, error) {
	switch strings.ToLower(s) {
	case "read", "r":
		return PermRead, nil
	case "write", "rw", "w":
		return PermWrite, nil
	case "admin":
		return PermAdmin, nil
	}
	return PermNone, fmt.Errorf("invalid permission %q (read, write, admin)", s)
}

const (
	VisibilityPrivate  = "private"
	VisibilityInternal = "internal"
	VisibilityPublic   = "public"

	SubjectUser    = "user"
	SubjectOrg     = "org"
	SubjectProject = "project"
	// Agent token of the organization: the agents authenticated with
	// the token (storages).
	SubjectAgent = "agent"
)

// Entry grants a permission to a subject.
type Entry struct {
	Subject string `json:"subject"`
	ID      string `json:"id"`
	Perm    string `json:"perm"`
}

func (e Entry) String() string { return e.Subject + ":" + e.ID + ":" + e.Perm }

// ParseEntry parses an entry in the format subject:id:perm.
func ParseEntry(s string) (Entry, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return Entry{}, fmt.Errorf("invalid entry %q, expected <user|org|project|agent>:<id>:<read|write|admin>", s)
	}
	e := Entry{Subject: parts[0], ID: parts[1], Perm: parts[2]}
	if err := e.Validate(); err != nil {
		return e, err
	}
	e.Normalize()
	return e, nil
}

// Normalize converts the permission to the canonical name.
func (e *Entry) Normalize() {
	if p, err := NewPerm(e.Perm); err == nil {
		e.Perm = p.String()
	}
}

func (e Entry) Validate() error {
	switch e.Subject {
	case SubjectUser, SubjectOrg, SubjectProject, SubjectAgent:
	default:
		return fmt.Errorf("invalid subject %q (user, org, project, agent)", e.Subject)
	}
	if e.ID == "" {
		return fmt.Errorf("missing subject id")
	}
	_, err := NewPerm(e.Perm)
	return err
}

// ResourceACL is the ACL document of a resource.
type ResourceACL struct {
	ID         string  `json:"id"`
	Kind       Kind    `json:"kind"`
	Resource   string  `json:"resource"`
	OrgID      string  `json:"organization_id"`
	Visibility string  `json:"visibility"`
	Entries    []Entry `json:"entries"`

	UpdatedBy   string `json:"updated_by,omitempty"`
	UpdatedTime string `json:"updated_time,omitempty"`
}

// DocID returns the id of the ACL document of a resource. Resource
// names (namespaces) could contain any char so the id is an hash.
func DocID(kind Kind, resource string) string {
	h := sha256.Sum256([]byte(string(kind) + "\x00" + resource))
	return hex.EncodeToString(h[:16])
}

func New(kind Kind, resource, orgID string) *ResourceACL {
	return &ResourceACL{
		ID:         DocID(kind, resource),
		Kind:       kind,
		Resource:   resource,
		OrgID:      orgID,
		Visibility: VisibilityPrivate,
		Entries:    []Entry{},
	}
}

func NewFromMap(m map[string]interface{}) ResourceACL {
	var ans ResourceACL
	if data, err := json.Marshal(m); err == nil {
		json.Unmarshal(data, &ans)
	}
	if ans.Entries == nil {
		ans.Entries = []Entry{}
	}
	return ans
}

// ToMap returns the document to store (without id).
func (a *ResourceACL) ToMap() map[string]interface{} {
	ans := map[string]interface{}{}
	if data, err := json.Marshal(a); err == nil {
		json.Unmarshal(data, &ans)
	}
	delete(ans, "id")
	return ans
}

func (a *ResourceACL) Validate() error {
	if _, err := NewKind(string(a.Kind)); err != nil {
		return err
	}
	if a.Resource == "" {
		return fmt.Errorf("missing resource")
	}
	if a.OrgID == "" {
		return fmt.Errorf("the ACL must be bound to an organization")
	}
	switch a.Visibility {
	case VisibilityPrivate, VisibilityInternal, VisibilityPublic:
	default:
		return fmt.Errorf("invalid visibility %q (private, internal, public)", a.Visibility)
	}
	seen := map[string]bool{}
	for _, e := range a.Entries {
		if err := e.Validate(); err != nil {
			return err
		}
		k := e.Subject + ":" + e.ID
		if seen[k] {
			return fmt.Errorf("duplicated entry for %s", k)
		}
		seen[k] = true
	}
	return nil
}

// Store is the subset of the database driver used by the evaluator.
type Store interface {
	// GetResourceACL returns nil without error if the resource hasn't ACL.
	GetResourceACL(kind Kind, resource string) (*ResourceACL, error)
	GetOrganization(docID string) (organization.Organization, error)
	GetProject(docID string) (project.Project, error)
}

// Subject is the user (or the agent) that requests the access.
type Subject struct {
	UserID   string
	SysAdmin bool
	// Agent token of the agent that requests the access.
	AgentTokenID string
}

// Resource identifies the resource and its owner.
type Resource struct {
	Kind Kind
	// Namespace name, storage id or secret id
	ID string
	// The subject is the owner of the resource.
	IsOwner bool
}

// Evaluator calculates the permissions.
type Evaluator struct {
	Store Store
}

func NewEvaluator(s Store) *Evaluator { return &Evaluator{Store: s} }

// legacy returns the permission of a resource without ACL.
func legacy(sub Subject, res Resource) Perm {
	if sub.UserID != "" && res.Kind == KindNamespace {
		return PermRead
	}
	return PermNone
}

// PermissionFor returns the permission of the subject on the resource.
func (e *Evaluator) PermissionFor(sub Subject, res Resource) (Perm, error) {
	if sub.SysAdmin || (sub.UserID != "" && res.IsOwner) {
		return PermAdmin, nil
	}

	a, err := e.Store.GetResourceACL(res.Kind, res.ID)
	if err != nil {
		return PermNone, err
	}
	if a == nil {
		return legacy(sub, res), nil
	}
	if sub.UserID == "" {
		return PermNone, nil
	}
	return e.Evaluate(sub, a), nil
}

// Evaluate returns the permission granted by the ACL.
func (e *Evaluator) Evaluate(sub Subject, a *ResourceACL) Perm {
	if sub.SysAdmin {
		return PermAdmin
	}
	if sub.UserID == "" && sub.AgentTokenID == "" {
		return PermNone
	}

	ans := PermNone
	grant := func(p Perm) {
		if p > ans {
			ans = p
		}
	}

	var org *organization.Organization
	if a.OrgID != "" {
		if o, err := e.Store.GetOrganization(a.OrgID); err == nil && o.ID != "" {
			org = &o
		}
	}
	if org != nil && sub.UserID != "" {
		if org.IsManager(sub.UserID) {
			return PermAdmin
		}
		if a.Visibility == VisibilityInternal && org.IsMember(sub.UserID) {
			grant(PermRead)
		}
	}
	if a.Visibility == VisibilityPublic && sub.UserID != "" {
		grant(PermRead)
	}

	for _, entry := range a.Entries {
		p, err := NewPerm(entry.Perm)
		if err != nil || p <= ans {
			continue
		}
		if entry.Subject == SubjectAgent {
			if sub.AgentTokenID != "" && entry.ID == sub.AgentTokenID {
				grant(p)
			}
			continue
		}
		if sub.UserID == "" {
			continue
		}
		switch entry.Subject {
		case SubjectUser:
			if entry.ID == sub.UserID {
				grant(p)
			}
		case SubjectOrg:
			o, err := e.Store.GetOrganization(entry.ID)
			if err == nil && o.IsMember(sub.UserID) {
				grant(p)
			}
		case SubjectProject:
			pr, err := e.Store.GetProject(entry.ID)
			if err != nil || pr.ID == "" {
				continue
			}
			var porg *organization.Organization
			if org != nil && org.ID == pr.OrgID {
				porg = org
			}
			// Only the users that work on the project (members, admins,
			// owner and org admins), not the readers of a public project.
			if pr.PermissionFor(sub.UserID, porg, false) >= project.PermWrite {
				grant(p)
			}
		}
	}
	return ans
}
