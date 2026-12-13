/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package namespace defines the namespaces: trees of files published
// by the tasks (with tag/append/sync) and served under
// <prefix>/namespace/<path> (and <prefix>/direct/<alias> when the
// namespace has a global alias).
//
// A namespace always belongs to a project of an organization and it
// has a scope:
//
//   - project: created by the managers of the organization (or the
//     administrators of the project); path <org>/<project>/ns/<name>.
//   - user: created by an user for itself; path
//     <org>/<project>/users/<user>/<name>.
//
// A namespace is private (access granted by the ACL entries and by the
// roles of organization/project) or public (read access for everyone,
// anonymous users included).
package namespace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	layout "github.com/MottainaiCI/mottainai-server/pkg/layout"
)

const (
	ScopeProject = "project"
	ScopeUser    = "user"

	VisibilityPrivate = "private"
	VisibilityPublic  = "public"
)

// CacheRule overrides the TTL for the files matching a regex.
type CacheRule struct {
	// Regex matched against the path of the file inside the namespace
	// (with a leading '/').
	Pattern string `json:"pattern"`
	// TTL in seconds: 0 means "no-cache" (always revalidate with the
	// ETag).
	TTL int `json:"ttl"`
}

// CacheOptions defines the Cache-Control header returned with the
// files of the namespace (the ETag is always returned).
type CacheOptions struct {
	// TTL (seconds) of the files. -1 (or unset) means the default of
	// the server (storage.namespace_cache_ttl); 0 means "no-cache".
	TTL *int `json:"ttl,omitempty"`
	// The files are immutable (Cache-Control: immutable).
	Immutable bool `json:"immutable,omitempty"`
	// The files could be cached only by the browsers (private) and not
	// by the shared caches/CDN. The private namespaces are always
	// private.
	Private bool `json:"private,omitempty"`
	// Rules evaluated in order before the TTL.
	Rules []CacheRule `json:"rules,omitempty"`
}

// Validate checks the regexes and the TTLs.
func (c *CacheOptions) Validate() error {
	if c.TTL != nil && *c.TTL < -1 {
		return fmt.Errorf("invalid ttl %d", *c.TTL)
	}
	for _, r := range c.Rules {
		if _, err := regexp.Compile(r.Pattern); err != nil {
			return fmt.Errorf("invalid cache rule %q: %w", r.Pattern, err)
		}
		if r.TTL < 0 {
			return fmt.Errorf("invalid ttl %d of the cache rule %q", r.TTL, r.Pattern)
		}
	}
	return nil
}

// CacheControl returns the value of the Cache-Control header of a
// file. defaultTTL is the TTL of the server.
func (n *Namespace) CacheControl(file string, defaultTTL int) string {
	ttl := defaultTTL
	if n.Cache.TTL != nil && *n.Cache.TTL >= 0 {
		ttl = *n.Cache.TTL
	}
	for _, r := range n.Cache.Rules {
		if re, err := regexp.Compile(r.Pattern); err == nil && re.MatchString(file) {
			ttl = r.TTL
			break
		}
	}
	scope := "public"
	if n.Cache.Private || !n.IsPublic() {
		scope = "private"
	}
	if ttl <= 0 {
		return scope + ", no-cache"
	}
	ans := fmt.Sprintf("%s, max-age=%d", scope, ttl)
	if n.Cache.Immutable {
		ans += ", immutable"
	}
	return ans
}

// Operation is the last change of the content of the namespace.
type Operation struct {
	// tag, append, sync, clone, upload, remove
	Type string `json:"type"`
	// Task or namespace source of the operation
	Source string `json:"source,omitempty"`
	User   string `json:"user,omitempty"`
	Time   string `json:"time"`
}

// Status of a migration.
const (
	MigrationRunning = "running"
	MigrationFailed  = "failed"
)

// Migration is the move of the files of a namespace to another backend.
type Migration struct {
	From         string `json:"from"`
	To           string `json:"to"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
	DeleteSource bool   `json:"delete_source,omitempty"`
	By           string `json:"by"`
	StartedTime  string `json:"started_time"`
}

// IsWritable returns false for the read-only namespaces and during a
// migration.
func (n *Namespace) IsWritable() bool { return !n.ReadOnly && n.Migration == nil }

type Namespace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Scope of the namespace: project or user.
	Scope string `json:"scope"`

	OrgID     string `json:"organization_id"`
	ProjectID string `json:"project_id"`
	// Owner of the namespace: the user for the user namespaces, the
	// creator for the project namespaces.
	Owner string `json:"owner_id"`

	// Names used to build the path and the reference (they are
	// immutable).
	OrgName     string `json:"organization"`
	ProjectName string `json:"project"`
	OwnerName   string `json:"owner,omitempty"`

	// Key of the namespace inside the area of the namespaces.
	Path string `json:"path"`

	Description string `json:"description,omitempty"`
	Visibility  string `json:"visibility"`
	// ACL entries (users and projects of the same organization).
	ACL []acl.Entry `json:"acl"`

	Cache CacheOptions `json:"cache"`

	// Backend of the files (storage.namespace_backends): empty for the
	// default backend. Changed only by a migration.
	Backend string `json:"backend,omitempty"`
	// ReadOnly refuses the changes of the files (set by the
	// administrators). The namespace is read-only also during a
	// migration.
	ReadOnly bool `json:"read_only,omitempty"`
	// Migration of the files to another backend (running or failed).
	Migration *Migration `json:"migration,omitempty"`

	// Dedicated bucket on a S3 backend: managed (created by Mottainai)
	// or external (an existing bucket of storage.s3.namespace_buckets.
	// external, by name). Set on creation.
	S3BucketMode string `json:"s3_bucket_mode,omitempty"`
	S3Bucket     string `json:"s3_bucket,omitempty"`
	// S3PublicDirect redirects the downloads to the dedicated bucket
	// readable without token (only public namespaces).
	S3PublicDirect bool `json:"s3_public_direct,omitempty"`

	LastOperation *Operation `json:"last_operation,omitempty"`
	CreatedTime   string     `json:"created_time,omitempty"`
	UpdatedTime   string     `json:"updated_time,omitempty"`
}

// DocID returns the id of the namespace: it's derived from the ids of
// organization, project and owner, so the uniqueness is guaranteed by
// the database.
func DocID(orgID, projectID, scope, ownerID, name string) string {
	if scope == ScopeProject {
		ownerID = ""
	}
	h := sha256.Sum256([]byte(strings.Join([]string{orgID, projectID, scope, ownerID, name}, "\x00")))
	return hex.EncodeToString(h[:16])
}

// New creates a namespace. For the project namespaces the owner is the
// creator.
func New(name, scope, orgID, orgName, projectID, projectName, ownerID, ownerName string) (*Namespace, error) {
	if err := layout.ValidateName("namespace", name); err != nil {
		return nil, err
	}
	n := &Namespace{
		Name:        name,
		Scope:       scope,
		OrgID:       orgID,
		OrgName:     orgName,
		ProjectID:   projectID,
		ProjectName: projectName,
		Owner:       ownerID,
		Visibility:  VisibilityPrivate,
		ACL:         []acl.Entry{},
		CreatedTime: time.Now().UTC().Format(time.RFC3339),
	}
	switch scope {
	case ScopeProject:
		n.Path = layout.ProjectNamespace(orgName, projectName, name)
	case ScopeUser:
		if ownerName == "" {
			return nil, fmt.Errorf("missing owner of the namespace")
		}
		n.OwnerName = ownerName
		n.Path = layout.UserNamespace(orgName, projectName, ownerName, name)
	default:
		return nil, fmt.Errorf("invalid scope %q (project, user)", scope)
	}
	n.ID = DocID(orgID, projectID, scope, ownerID, name)
	n.UpdatedTime = n.CreatedTime
	return n, nil
}

func (n *Namespace) IsPublic() bool { return n.Visibility == VisibilityPublic }

// Ref returns the reference of the namespace:
// <org>/<project>/<name> or <org>/<project>/~<user>/<name>.
func (n *Namespace) Ref() string {
	if n.Scope == ScopeUser {
		return fmt.Sprintf("%s/%s/~%s/%s", n.OrgName, n.ProjectName, n.OwnerName, n.Name)
	}
	return fmt.Sprintf("%s/%s/%s", n.OrgName, n.ProjectName, n.Name)
}

func (n *Namespace) Validate() error {
	if err := layout.ValidateName("namespace", n.Name); err != nil {
		return err
	}
	switch n.Visibility {
	case VisibilityPrivate, VisibilityPublic:
	default:
		return fmt.Errorf("invalid visibility %q (private, public)", n.Visibility)
	}
	for _, e := range n.ACL {
		if err := e.Validate(); err != nil {
			return err
		}
	}
	// A bucket readable without token only for the public namespaces.
	if n.S3PublicDirect && (n.Visibility != VisibilityPublic || n.S3BucketMode == "") {
		return fmt.Errorf("s3_public_direct requires a public namespace with a dedicated bucket")
	}
	return n.Cache.Validate()
}

// Normalize fills the empty fields of the documents.
func (n *Namespace) Normalize() {
	if n.ACL == nil {
		n.ACL = []acl.Entry{}
	}
	if n.Visibility == "" {
		n.Visibility = VisibilityPrivate
	}
}
