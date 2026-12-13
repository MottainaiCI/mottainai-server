/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"context"
	"errors"
	launcher "github.com/MottainaiCI/mottainai-server/pkg/launcher"
	"sort"
	"strings"
	"time"

	logrus "github.com/sirupsen/logrus"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	layout "github.com/MottainaiCI/mottainai-server/pkg/layout"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
)

// Collections of the documents managed with the generic API.
const (
	NamespacesColl = "Namespaces"
	AliasesColl    = "NamespaceAliases"
	StoragesColl   = "Storages"
	SchedulersColl = "Schedulers"
)

// EnsureCollections creates the collections (and indexes) of the
// entities managed by the Manager.
func (m *Manager) EnsureCollections() error {
	colls := map[string][][]string{
		NamespacesColl: {{"organization_id"}, {"project_id"}, {"path"}, {"owner_id"}},
		AliasesColl:    {{"namespace_id"}, {"organization_id"}},
		StoragesColl:   {{"organization_id"}, {"project_id"}, {"path"}, {"owner_id"}},
		SchedulersColl: {{"organization_id"}},
		// Launchers: the name is unique in the organization.
		launcher.Coll:     {{"organization_id"}, {"project_id"}},
		launcher.RunsColl: {{"launcher_id"}, {"organization_id"}},
	}
	for coll, idx := range colls {
		if err := m.Driver.EnsureCollection(coll, idx); err != nil {
			return err
		}
	}
	// Key of the launchers: organization and name.
	if u, ok := m.Driver.(dbcommon.UniqueIndexer); ok {
		if err := u.EnsureUniqueIndex(launcher.Coll, []string{"organization_id", "name"}); err != nil {
			return err
		}
	}
	if err := m.EnsureRemoteCollections(); err != nil {
		return err
	}
	return m.EnsureRepositoryCollections()
}

// RefContext is the context used to resolve the relative references:
// the organization and the project of the request (or of the task).
type RefContext struct {
	OrgID     string
	ProjectID string
	// User of the "~/" references (the owner of the task for the
	// requests of the agents).
	UserID string
}

// ---------------------------------------------------------------------
// Permissions
// ---------------------------------------------------------------------

func maxPerm(a, b acl.Perm) acl.Perm {
	if a > b {
		return a
	}
	return b
}

func (m *Manager) loadOrg(id string) *organization.Organization {
	if id == "" {
		return nil
	}
	o, err := m.Driver.GetOrganization(id)
	if err != nil || o.ID == "" {
		return nil
	}
	return &o
}

func (m *Manager) loadProject(id string) *project.Project {
	if id == "" {
		return nil
	}
	p, err := m.Driver.GetProject(id)
	if err != nil || p.ID == "" {
		return nil
	}
	return &p
}

// NamespacePermission returns the permission of the actor:
//
//   - superadmins, managers of the organization and the owner of an
//     user namespace: admin;
//   - project namespaces: the administrators of the project are admin,
//     the members (users associated to the project) read;
//   - the ACL entries (users and projects of the organization);
//   - public namespaces: read for everyone (anonymous included).
func (m *Manager) NamespacePermission(a Actor, n *namespace.Namespace) acl.Perm {
	if a.SysAdmin {
		return acl.PermAdmin
	}
	ans := acl.PermNone
	if n.IsPublic() {
		ans = acl.PermRead
	}
	if a.ID == "" || !a.InScope(n.OrgID, n.ProjectID) {
		return ans
	}
	org := m.loadOrg(n.OrgID)
	if org != nil && org.IsManager(a.ID) {
		return acl.PermAdmin
	}
	if n.Scope == namespace.ScopeUser && n.Owner == a.ID {
		return acl.PermAdmin
	}
	if n.Scope == namespace.ScopeProject {
		if p := m.loadProject(n.ProjectID); p != nil {
			switch pp := p.PermissionFor(a.ID, org, false); {
			case pp >= project.PermAdmin:
				return acl.PermAdmin
			case pp >= project.PermWrite:
				ans = maxPerm(ans, acl.PermRead)
			}
		}
	}
	if len(n.ACL) > 0 {
		ans = maxPerm(ans, m.evaluator().Evaluate(acl.Subject{UserID: a.ID}, &acl.ResourceACL{
			Kind:       acl.KindNamespace,
			Resource:   n.ID,
			OrgID:      n.OrgID,
			Visibility: acl.VisibilityPrivate,
			Entries:    n.ACL,
		}))
	}
	return ans
}

func needPerm(have, need acl.Perm, what string) error {
	if have >= need {
		return nil
	}
	if have == acl.PermNone {
		return wrap(ErrNotFound, "%s", what)
	}
	return ErrForbidden
}

// ---------------------------------------------------------------------
// Lookup
// ---------------------------------------------------------------------

func (m *Manager) getNamespace(id string) (*namespace.Namespace, error) {
	n, err := dbstore.Get[namespace.Namespace](m.Driver, NamespacesColl, id)
	if err != nil {
		return nil, err
	}
	if n == nil {
		return nil, wrap(ErrNotFound, "namespace %s", id)
	}
	n.Normalize()
	return n, nil
}

func (m *Manager) namespaceByPath(p string) (*namespace.Namespace, error) {
	list, err := dbstore.Find[namespace.Namespace](m.Driver, NamespacesColl,
		dbcommon.Filter{"path": p}, "")
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, wrap(ErrNotFound, "namespace %s", p)
	}
	n := list[0]
	n.Normalize()
	return &n, nil
}

func (m *Manager) userName(id string) string {
	if id == "" {
		return ""
	}
	u, err := m.Driver.GetUser(id)
	if err != nil {
		return ""
	}
	return u.Name
}

// contextNames returns the names of organization and project of the
// context.
func (m *Manager) contextNames(rc RefContext) (string, string, error) {
	org := m.loadOrg(rc.OrgID)
	p := m.loadProject(rc.ProjectID)
	if org == nil || p == nil {
		return "", "", wrap(ErrInvalid, "the relative references require the organization and the project")
	}
	return org.Name, p.Name, nil
}

// namespacePath translates a reference to the path of the namespace.
//
//	<id>                          id of the namespace (32 hex chars)
//	<org>/<project>/ns/<n>        path
//	<org>/<project>/users/<u>/<n> path
//	<org>/<project>/<n>           project namespace
//	<org>/<project>/~<u>/<n>      namespace of an user
//	<n>                           project namespace of the context
//	~/<n>                         namespace of the user of the context
//	~<u>/<n>                      namespace of an user in the project
//	                              of the context
func (m *Manager) namespacePath(ref string, rc RefContext) (string, error) {
	ref = strings.Trim(strings.TrimSpace(ref), "/")
	parts := strings.Split(ref, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", wrap(ErrInvalid, "invalid reference %q", ref)
		}
	}
	userOf := func(s string) (string, error) {
		u := strings.TrimPrefix(s, "~")
		if u == "" {
			u = m.userName(rc.UserID)
			if u == "" {
				return "", wrap(ErrInvalid, "the reference %q requires an user", ref)
			}
		}
		return u, nil
	}

	switch len(parts) {
	case 1:
		org, proj, err := m.contextNames(rc)
		if err != nil {
			return "", err
		}
		return layout.ProjectNamespace(org, proj, parts[0]), nil
	case 2:
		if !strings.HasPrefix(parts[0], "~") {
			return "", wrap(ErrInvalid, "invalid reference %q", ref)
		}
		org, proj, err := m.contextNames(rc)
		if err != nil {
			return "", err
		}
		u, err := userOf(parts[0])
		if err != nil {
			return "", err
		}
		return layout.UserNamespace(org, proj, u, parts[1]), nil
	case 3:
		return layout.ProjectNamespace(parts[0], parts[1], parts[2]), nil
	case 4:
		if parts[2] == layout.NamespaceProjectDir {
			return ref, nil
		}
		if strings.HasPrefix(parts[2], "~") {
			u, err := userOf(parts[2])
			if err != nil {
				return "", err
			}
			return layout.UserNamespace(parts[0], parts[1], u, parts[3]), nil
		}
	case 5:
		if parts[2] == layout.UsersDir {
			return ref, nil
		}
	}
	return "", wrap(ErrInvalid, "invalid reference %q", ref)
}

var hexID = func(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// LookupNamespace returns the namespace identified by id or reference
// without permission checks (internal use).
func (m *Manager) LookupNamespace(ref string, rc RefContext) (*namespace.Namespace, error) {
	if hexID(ref) {
		if n, err := m.getNamespace(ref); err == nil {
			return n, nil
		}
	}
	p, err := m.namespacePath(ref, rc)
	if err != nil {
		return nil, err
	}
	return m.namespaceByPath(p)
}

// Namespace returns the namespace if the actor has the permission.
func (m *Manager) Namespace(a Actor, ref string, rc RefContext, need acl.Perm) (*namespace.Namespace, error) {
	n, err := m.LookupNamespace(ref, rc)
	if err != nil {
		return nil, err
	}
	if err := needPerm(m.NamespacePermission(a, n), need, "namespace "+ref); err != nil {
		return nil, err
	}
	// The changes of the files are refused on the read-only namespaces
	// and during a migration (the document is reloaded at every
	// request: the block applies to all the instances).
	if need == acl.PermWrite && !n.IsWritable() {
		return nil, readOnlyError(n)
	}
	return n, nil
}

// NamespaceFilter filters the list of the namespaces.
type NamespaceFilter struct {
	Org     string `json:"org" form:"org"`
	Project string `json:"project" form:"project"`
	Scope   string `json:"scope" form:"scope"`
	// Name of the owner of the user namespaces.
	Owner string `json:"owner" form:"owner"`
}

// NamespaceView is the namespace with the permission of the actor.
type NamespaceView struct {
	namespace.Namespace
	Ref        string   `json:"ref"`
	Permission string   `json:"permission"`
	Aliases    []string `json:"aliases"`
	// Directory of the files for the backends of type dir
	// (administrators of the namespace).
	LocalPath string `json:"local_path,omitempty"`
}

func (m *Manager) namespaceView(a Actor, n *namespace.Namespace) NamespaceView {
	perm := m.NamespacePermission(a, n)
	v := NamespaceView{
		Namespace:  *n,
		Ref:        n.Ref(),
		Permission: perm.String(),
		Aliases:    []string{},
	}
	if perm >= acl.PermAdmin {
		// Directory of the files on the server (backends of type dir):
		// e.g. to expose the namespace with rsync.
		if b := blobstore.NamedBackend(n.Backend); b != nil {
			v.LocalPath = blobstore.LocalPath(b, blobstore.AreaNamespaces, n.Path)
		}
	}
	if aliases, err := dbstore.Find[namespace.Alias](m.Driver, AliasesColl,
		dbcommon.Filter{"namespace_id": n.ID}, ""); err == nil {
		for _, al := range aliases {
			v.Aliases = append(v.Aliases, al.ID)
		}
	}
	return v
}

// ShowNamespace returns the namespace with the permission of the actor.
func (m *Manager) ShowNamespace(a Actor, ref string, rc RefContext) (*NamespaceView, error) {
	n, err := m.Namespace(a, ref, rc, acl.PermRead)
	if err != nil {
		return nil, err
	}
	v := m.namespaceView(a, n)
	return &v, nil
}

// ListNamespaces returns the namespaces visible to the actor.
func (m *Manager) ListNamespaces(a Actor, f NamespaceFilter) ([]NamespaceView, error) {
	filter := dbcommon.Filter{}
	if f.Org != "" {
		org, err := m.GetOrganization(f.Org)
		if err != nil {
			return nil, err
		}
		filter["organization_id"] = org.ID
		if f.Project != "" {
			p, err := m.getProject(org, f.Project)
			if err != nil {
				return nil, err
			}
			filter["project_id"] = p.ID
		}
	} else if f.Project != "" {
		return nil, wrap(ErrInvalid, "the project requires the organization")
	}
	if f.Scope != "" {
		filter["scope"] = f.Scope
	}
	if f.Owner != "" {
		filter["owner"] = f.Owner
	}
	list, err := dbstore.Find[namespace.Namespace](m.Driver, NamespacesColl, filter, "path")
	if err != nil {
		return nil, err
	}
	ans := []NamespaceView{}
	for i := range list {
		n := &list[i]
		n.Normalize()
		if m.NamespacePermission(a, n) >= acl.PermRead {
			ans = append(ans, m.namespaceView(a, n))
		}
	}
	return ans, nil
}

// ---------------------------------------------------------------------
// Create, update, delete
// ---------------------------------------------------------------------

// NamespaceSpec is the request to create a namespace.
type NamespaceSpec struct {
	Organization string `json:"organization" form:"organization"`
	Project      string `json:"project" form:"project"`
	// project or user (default)
	Scope string `json:"scope" form:"scope"`
	// User of the user namespace (default the actor). Only the
	// managers of the organization create namespaces for other users.
	Owner       string                  `json:"owner" form:"owner"`
	Name        string                  `json:"name" form:"name"`
	Description string                  `json:"description" form:"description"`
	Visibility  string                  `json:"visibility" form:"visibility"`
	Cache       *namespace.CacheOptions `json:"cache,omitempty"`
	ACL         []acl.Entry             `json:"acl,omitempty"`
	// Backend of the files (storage.namespace_backends, empty for the
	// default backend).
	Backend  string `json:"backend,omitempty" form:"backend"`
	ReadOnly bool   `json:"read_only,omitempty" form:"read_only"`
	// Dedicated bucket (S3 backends): managed or external, the bucket
	// (managed: default from the template, external: name of the
	// external bucket) and the redirect of the downloads to the bucket
	// readable without token.
	S3BucketMode   string `json:"s3_bucket_mode,omitempty" form:"s3_bucket_mode"`
	S3Bucket       string `json:"s3_bucket,omitempty" form:"s3_bucket"`
	S3PublicDirect bool   `json:"s3_public_direct,omitempty" form:"s3_public_direct"`
}

// CreateNamespace creates a namespace:
//
//   - user namespaces: every user associated to the project creates
//     its namespaces; the managers of the organization create the
//     namespaces of the other users.
//   - project namespaces: the managers of the organization and the
//     administrators of the project.
func (m *Manager) CreateNamespace(a Actor, spec NamespaceSpec, store blobstore.Backend) (*NamespaceView, error) {
	if a.ID == "" {
		return nil, ErrForbidden
	}
	if spec.Organization == "" || spec.Project == "" {
		return nil, wrap(ErrInvalid, "organization and project are mandatory")
	}
	org, p, err := m.resolve(a, spec.Organization, spec.Project, project.PermRead)
	if err != nil {
		return nil, err
	}
	isManager := a.SysAdmin || org.IsManager(a.ID)
	projectPerm := p.PermissionFor(a.ID, org, a.SysAdmin)

	scope := spec.Scope
	if scope == "" {
		scope = namespace.ScopeUser
	}

	ownerID, ownerName := a.ID, m.userName(a.ID)
	switch scope {
	case namespace.ScopeProject:
		if projectPerm < project.PermAdmin {
			return nil, wrap(ErrForbidden, "only the managers of the organization and the administrators of the project create project namespaces")
		}
	case namespace.ScopeUser:
		if spec.Owner != "" && spec.Owner != ownerName {
			if !isManager {
				return nil, wrap(ErrForbidden, "only the managers of the organization create namespaces for other users")
			}
			u, err := m.Driver.GetUserByName(spec.Owner)
			if err != nil || u.ID == "" {
				return nil, wrap(ErrNotFound, "user %s", spec.Owner)
			}
			if !org.IsMember(u.ID) {
				return nil, wrap(ErrInvalid, "the user %s isn't a member of the organization", spec.Owner)
			}
			ownerID, ownerName = u.ID, u.Name
		} else if projectPerm < project.PermWrite {
			return nil, wrap(ErrForbidden, "the user isn't associated to the project %s/%s", org.Name, p.Name)
		}
	default:
		return nil, wrap(ErrInvalid, "invalid scope %q (project, user)", scope)
	}

	n, err := namespace.New(spec.Name, scope, org.ID, org.Name, p.ID, p.Name, ownerID, ownerName)
	if err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	n.Description = spec.Description
	if spec.Visibility != "" {
		n.Visibility = spec.Visibility
	}
	if spec.Cache != nil {
		n.Cache = *spec.Cache
	}
	if len(spec.ACL) > 0 {
		if n.ACL, err = m.validateEntries(org.ID, spec.ACL); err != nil {
			return nil, err
		}
	}
	// Backend: the backends enabled for the organization.
	if n.Backend, err = orgBackend(a, org, spec.Backend); err != nil {
		return nil, err
	}
	n.ReadOnly = spec.ReadOnly
	s3b, bucket, err := m.bucketSpec(spec, n)
	if err != nil {
		return nil, err
	}
	if s3b != nil {
		// The managed buckets and the public direct are infrastructure:
		// managers of the organization.
		if !isManager && (spec.S3BucketMode == "managed" || spec.S3PublicDirect) {
			return nil, wrap(ErrForbidden, "only the managers of the organization create managed or public buckets")
		}
		n.S3BucketMode, n.S3Bucket, n.S3PublicDirect = spec.S3BucketMode, bucket, spec.S3PublicDirect
	}
	if err := n.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	ctx := context.Background()
	undo := func() {}
	if s3b != nil {
		if undo, err = m.setupBucket(ctx, s3b, n); err != nil {
			return nil, err
		}
	}

	if err := dbstore.Insert(m.Driver, NamespacesColl, n.ID, n); err != nil {
		undo()
		if errors.Is(err, dbcommon.ErrDuplicate) {
			return nil, wrap(ErrConflict, "namespace %s", n.Ref())
		}
		return nil, err
	}
	invalidateRoute(n.Path)
	rollback := func(err error) (*NamespaceView, error) {
		_ = m.Driver.DeleteDocument(NamespacesColl, n.ID)
		invalidateRoute(n.Path)
		undo()
		return nil, err
	}
	if store != nil {
		if err := store.EnsureDir(ctx, blobstore.AreaNamespaces, n.Path); err != nil {
			return rollback(err)
		}
	}
	if s3b != nil {
		if err := verifyPublic(ctx, s3b, n); err != nil {
			return rollback(err)
		}
	}
	v := m.namespaceView(a, n)
	return &v, nil
}

// NamespaceUpdate is the request to update a namespace. The nil fields
// aren't modified.
type NamespaceUpdate struct {
	Description *string                 `json:"description,omitempty"`
	Visibility  *string                 `json:"visibility,omitempty"`
	Cache       *namespace.CacheOptions `json:"cache,omitempty"`
	ACL         *[]acl.Entry            `json:"acl,omitempty"`
	// ReadOnly refuses (true) or allows (false) the changes of the
	// files. The backend is changed only by a migration.
	ReadOnly *bool `json:"read_only,omitempty"`
	// S3PublicDirect enables or disables the redirect of the downloads
	// to the dedicated bucket readable without token (managers).
	S3PublicDirect *bool `json:"s3_public_direct,omitempty"`
}

func (m *Manager) saveNamespace(n *namespace.Namespace) error {
	n.UpdatedTime = time.Now().UTC().Format(time.RFC3339)
	return dbstore.Put(m.Driver, NamespacesColl, n.ID, n)
}

// UpdateNamespace updates the options of the namespace (administrators
// of the namespace).
func (m *Manager) UpdateNamespace(a Actor, ref string, rc RefContext, u NamespaceUpdate) (*NamespaceView, error) {
	n, err := m.Namespace(a, ref, rc, acl.PermAdmin)
	if err != nil {
		return nil, err
	}
	if u.Description != nil {
		n.Description = *u.Description
	}
	if u.Visibility != nil {
		n.Visibility = *u.Visibility
	}
	if u.Cache != nil {
		n.Cache = *u.Cache
	}
	if u.ReadOnly != nil {
		n.ReadOnly = *u.ReadOnly
	}
	if u.Visibility != nil && *u.Visibility != namespace.VisibilityPublic && n.S3PublicDirect &&
		(u.S3PublicDirect == nil || *u.S3PublicDirect) {
		return nil, wrap(ErrConflict, "disable s3_public_direct before making the namespace private")
	}
	if u.S3PublicDirect != nil {
		if err := m.setPublicDirect(a, n, *u.S3PublicDirect); err != nil {
			return nil, err
		}
	}
	if u.ACL != nil {
		if n.ACL, err = m.validateEntries(n.OrgID, *u.ACL); err != nil {
			return nil, err
		}
	}
	if err := n.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	if err := m.saveNamespace(n); err != nil {
		return nil, err
	}
	v := m.namespaceView(a, n)
	return &v, nil
}

// DeleteNamespace removes the namespace, its files and its aliases.
func (m *Manager) DeleteNamespace(a Actor, ref string, rc RefContext, store blobstore.Backend) error {
	n, err := m.Namespace(a, ref, rc, acl.PermAdmin)
	if err != nil {
		return err
	}
	// The files of a read-only namespace (or in migration) aren't
	// removed.
	if !n.IsWritable() {
		return readOnlyError(n)
	}
	aliases, err := dbstore.Find[namespace.Alias](m.Driver, AliasesColl,
		dbcommon.Filter{"namespace_id": n.ID}, "")
	if err != nil {
		return err
	}
	for _, al := range aliases {
		if err := m.Driver.DeleteDocument(AliasesColl, al.ID); err != nil {
			return err
		}
	}
	if store != nil {
		if err := store.Delete(context.Background(), blobstore.AreaNamespaces, n.Path); err != nil {
			return err
		}
	}
	if err := m.Driver.DeleteDocument(NamespacesColl, n.ID); err != nil {
		return err
	}
	invalidateRoute(n.Path)
	// The managed bucket is removed with the namespace (the external
	// buckets aren't changed: only the files of the namespace).
	if n.S3BucketMode == blobstore.BucketManaged {
		if r := blobstore.Router(); r != nil {
			if s := r.S3(n.Backend); s != nil {
				if err := s.RemoveBucket(context.Background(), n.S3Bucket); err != nil {
					logrus.WithFields(logrus.Fields{"component": "namespaces", "bucket": n.S3Bucket,
						"error": err.Error()}).Warn("Error on remove the bucket of the namespace")
				}
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Content
// ---------------------------------------------------------------------

func (m *Manager) recordOperation(a Actor, n *namespace.Namespace, op, source string) {
	n.LastOperation = &namespace.Operation{
		Type:   op,
		Source: source,
		User:   a.ID,
		Time:   time.Now().UTC().Format(time.RFC3339),
	}
	_ = m.saveNamespace(n)
	// Audit trail: the operations on the namespaces (the tags of the
	// tasks included).
	e := &audit.Event{Source: audit.SourceAPI, Action: "namespace." + op, UserID: a.ID,
		OrgID: n.OrgID, ProjectID: n.ProjectID, Resource: "namespaces", ResourceID: n.ID,
		Details: map[string]string{"ref": n.Ref()}}
	if source != "" {
		e.Source, e.TaskID = audit.SourceTask, source
	}
	m.audit(e)
}

// NamespaceSyncSpec is the request of sync of a namespace from another
// namespace.
type NamespaceSyncSpec struct {
	// Reference of the source namespace.
	Source string `json:"source"`
	blobstore.SyncOptions
}

// SyncNamespace synchronizes the namespace (write permission) from
// another namespace (read permission): new and changed files are
// copied, with Delete the files not present in the source are removed.
func (m *Manager) SyncNamespace(ctx context.Context, a Actor, ref string, rc RefContext,
	spec NamespaceSyncSpec, store blobstore.Backend) (*blobstore.SyncReport, error) {
	dst, err := m.Namespace(a, ref, rc, acl.PermWrite)
	if err != nil {
		return nil, err
	}
	if spec.Source == "" {
		return nil, wrap(ErrInvalid, "missing source namespace")
	}
	// The relative references of the source are resolved in the
	// project of the destination.
	src, err := m.Namespace(a, spec.Source,
		RefContext{OrgID: dst.OrgID, ProjectID: dst.ProjectID, UserID: rc.UserID}, acl.PermRead)
	if err != nil {
		return nil, err
	}
	report, err := blobstore.Sync(ctx, store,
		blobstore.Location{Area: blobstore.AreaNamespaces, Prefix: src.Path},
		blobstore.Location{Area: blobstore.AreaNamespaces, Prefix: dst.Path},
		spec.SyncOptions)
	if err != nil {
		return report, wrap(ErrInvalid, "%s", err.Error())
	}
	if !spec.DryRun {
		op := "sync"
		if spec.Delete {
			op = "clone"
		}
		m.recordOperation(a, dst, op, src.Ref())
	}
	report.Source = src.Ref()
	report.Destination = dst.Ref()
	return report, nil
}

// TaskArtefacts identifies the artefacts of a task.
type TaskArtefacts struct {
	TaskID string
	// Key of the artefacts in the area of the artefacts.
	Key string
	// Project of the task.
	ProjectID string
}

// PublishArtefacts publishes the artefacts of a task in the namespace
// (write permission). With mirror (tag) the namespace becomes equal to
// the artefacts: only the changed files are copied and the files not
// present in the artefacts are removed, so the unchanged resources keep
// their ETag. Without mirror (append) no file is removed.
func (m *Manager) PublishArtefacts(ctx context.Context, a Actor, ref string, rc RefContext,
	t TaskArtefacts, mirror bool, filters []string, store blobstore.Backend) (*blobstore.SyncReport, error) {
	dst, err := m.Namespace(a, ref, rc, acl.PermWrite)
	if err != nil {
		return nil, err
	}
	if t.Key == "" {
		return nil, wrap(ErrInvalid, "task without artefacts")
	}
	report, err := blobstore.Sync(ctx, store,
		blobstore.Location{Area: blobstore.AreaArtefacts, Prefix: t.Key},
		blobstore.Location{Area: blobstore.AreaNamespaces, Prefix: dst.Path},
		blobstore.SyncOptions{Delete: mirror, Filters: filters})
	if err != nil {
		return report, wrap(ErrInvalid, "%s", err.Error())
	}
	op := "append"
	if mirror {
		op = "tag"
	}
	m.recordOperation(a, dst, op, t.TaskID)
	report.Source = "task:" + t.TaskID
	report.Destination = dst.Ref()
	return report, nil
}

// TouchNamespace records an upload or a removal of files.
func (m *Manager) TouchNamespace(a Actor, n *namespace.Namespace, op string) {
	m.recordOperation(a, n, op, "")
}

// ---------------------------------------------------------------------
// Aliases
// ---------------------------------------------------------------------

// GetAlias returns the alias (internal: used by the file server).
func (m *Manager) GetAlias(name string) (*namespace.Alias, error) {
	al, err := dbstore.Get[namespace.Alias](m.Driver, AliasesColl, name)
	if err != nil {
		return nil, err
	}
	if al == nil {
		return nil, wrap(ErrNotFound, "alias %s", name)
	}
	return al, nil
}

// ResolveAlias returns the namespace of the alias.
func (m *Manager) ResolveAlias(name string) (*namespace.Namespace, error) {
	al, err := m.GetAlias(name)
	if err != nil {
		return nil, err
	}
	return m.getNamespace(al.NamespaceID)
}

// AliasSpec is the request to create an alias.
type AliasSpec struct {
	Namespace string `json:"namespace"`
}

// SetAlias creates the global alias of a namespace (administrators of
// the namespace). The names are unique in the installation: an alias
// already used returns ErrConflict.
func (m *Manager) SetAlias(a Actor, name string, spec AliasSpec, rc RefContext) (*namespace.Alias, error) {
	if err := namespace.ValidateAlias(name); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	n, err := m.Namespace(a, spec.Namespace, rc, acl.PermAdmin)
	if err != nil {
		return nil, err
	}
	al := &namespace.Alias{
		ID:          name,
		NamespaceID: n.ID,
		Namespace:   n.Ref(),
		OrgID:       n.OrgID,
		CreatedBy:   a.ID,
		CreatedTime: time.Now().UTC().Format(time.RFC3339),
	}
	if err := dbstore.Insert(m.Driver, AliasesColl, name, al); err != nil {
		if errors.Is(err, dbcommon.ErrDuplicate) {
			current, _ := m.GetAlias(name)
			if current != nil && current.NamespaceID == n.ID {
				return current, nil
			}
			return nil, wrap(ErrConflict, "the alias %s is already used by another namespace", name)
		}
		return nil, err
	}
	return al, nil
}

// DeleteAlias removes an alias (administrators of the namespace).
func (m *Manager) DeleteAlias(a Actor, name string) error {
	al, err := m.GetAlias(name)
	if err != nil {
		return err
	}
	if !a.SysAdmin {
		n, err := m.getNamespace(al.NamespaceID)
		if err == nil {
			if err := needPerm(m.NamespacePermission(a, n), acl.PermAdmin, "alias "+name); err != nil {
				return err
			}
		} else {
			// Orphan alias: only the managers of the organization.
			org := m.loadOrg(al.OrgID)
			if org == nil || !org.IsManager(a.ID) {
				return ErrForbidden
			}
		}
	}
	return m.Driver.DeleteDocument(AliasesColl, name)
}

// ListAliases returns the aliases of the namespaces readable by the
// actor (all for the superadmins).
func (m *Manager) ListAliases(a Actor) ([]namespace.Alias, error) {
	list, err := dbstore.Find[namespace.Alias](m.Driver, AliasesColl, dbcommon.Filter{}, "")
	if err != nil {
		return nil, err
	}
	ans := []namespace.Alias{}
	for _, al := range list {
		if !a.SysAdmin {
			n, err := m.getNamespace(al.NamespaceID)
			if err != nil || m.NamespacePermission(a, n) < acl.PermRead {
				continue
			}
		}
		ans = append(ans, al)
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].ID < ans[j].ID })
	return ans, nil
}
