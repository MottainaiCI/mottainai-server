/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	logrus "github.com/sirupsen/logrus"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
)

// Backends of the namespaces (storage.namespace_backends): a namespace
// stores its files on the default backend or on an additional backend
// chosen on creation (e.g. the critical namespaces on S3, the others on
// a local directory exposed with rsync). The backend is changed only by
// a migration: the namespace is read-only while the files are copied.

// runAsync runs the migrations in background (replaced by the tests).
var runAsync = func(f func()) { go f() }

func readOnlyError(n *namespace.Namespace) error {
	if n.Migration != nil {
		return wrap(ErrConflict, "the namespace %s is read-only: migration to the backend %s %s",
			n.Ref(), backendName(n.Migration.To), n.Migration.Status)
	}
	return wrap(ErrConflict, "the namespace %s is read-only", n.Ref())
}

func backendName(b string) string {
	if b == "" {
		return blobstore.DefaultBackendName
	}
	return b
}

// validBackend checks the name of a backend and returns the value
// stored in the namespace (empty for the default backend).
func validBackend(name string) (string, error) {
	if name == "" || name == blobstore.DefaultBackendName {
		return "", nil
	}
	r := blobstore.Router()
	if r == nil || !r.Has(name) {
		names := []string{blobstore.DefaultBackendName}
		if r != nil {
			names = r.Names()
		}
		return "", wrap(ErrInvalid, "invalid backend %s (%v)", name, names)
	}
	return name, nil
}

func invalidateRoute(nsPath string) {
	if r := blobstore.Router(); r != nil {
		r.Invalidate(nsPath)
	}
}

// NamespaceRouteByPath returns the route of the namespace of a path
// (lookup of the router of the backends).
func (m *Manager) NamespaceRouteByPath(p string) (blobstore.Route, error) {
	l, err := dbstore.Find[namespace.Namespace](m.Driver, NamespacesColl, dbcommon.Filter{"path": p}, "")
	if err != nil || len(l) == 0 {
		return blobstore.Route{}, err
	}
	return namespaceRoute(&l[0]), nil
}

func namespaceRoute(n *namespace.Namespace) blobstore.Route {
	return blobstore.Route{Backend: n.Backend, BucketMode: n.S3BucketMode, Bucket: n.S3Bucket,
		Public: n.S3PublicDirect}
}

// ---------------------------------------------------------------------
// Backends of the organizations
// ---------------------------------------------------------------------

// orgBackends returns the backends usable by the organization (the
// default backend when the superadmins didn't configure them) and the
// default backend of its namespaces.
func orgBackends(org *organization.Organization) ([]string, string) {
	allowed := []string{}
	for _, b := range org.NamespaceBackends {
		if _, err := validBackend(b); err == nil {
			allowed = append(allowed, backendName(b))
		}
	}
	if len(allowed) == 0 {
		allowed = []string{blobstore.DefaultBackendName}
	}
	def := backendName(org.NamespaceBackendDefault)
	for _, b := range allowed {
		if b == def {
			return allowed, def
		}
	}
	return allowed, allowed[0]
}

// orgBackend returns the backend of a new namespace of the organization
// (the default of the organization for an empty name). The superadmins
// use every backend.
func orgBackend(a Actor, org *organization.Organization, name string) (string, error) {
	allowed, def := orgBackends(org)
	if name == "" {
		name = def
	}
	b, err := validBackend(name)
	if err != nil {
		return "", err
	}
	if a.SysAdmin {
		return b, nil
	}
	for _, x := range allowed {
		if x == backendName(b) {
			return b, nil
		}
	}
	return "", wrap(ErrForbidden, "the backend %s isn't enabled for the organization %s (%v)", backendName(b), org.Name, allowed)
}

// ExternalBucketInfo is an external bucket in the list of the backends.
type ExternalBucketInfo struct {
	Name   string `json:"name"`
	Public bool   `json:"public"`
}

// BackendInfo describes a backend of the namespaces for the form of
// creation of a namespace (no credentials; the paths and the endpoints
// only for the superadmins).
type BackendInfo struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Default bool   `json:"default"`
	// Downloads with presigned URLs (signed with STS).
	Presign    bool `json:"presign,omitempty"`
	PresignSTS bool `json:"presign_sts,omitempty"`
	// Dedicated buckets (S3).
	ManagedBuckets  bool                 `json:"managed_buckets,omitempty"`
	PublicDirect    bool                 `json:"s3_public_direct,omitempty"`
	ExternalBuckets []ExternalBucketInfo `json:"external_buckets,omitempty"`
	// Superadmins only.
	Path     string `json:"path,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
}

func describeBackend(name string, isDefault, details bool) BackendInfo {
	info := BackendInfo{Name: name, Default: isDefault}
	b := blobstore.NamedBackend(name)
	if b == nil {
		return info
	}
	info.Type = b.Type()
	if details {
		info.Path = blobstore.LocalPath(b, blobstore.AreaNamespaces, "")
	}
	if s, ok := b.(*blobstore.S3Backend); ok {
		ttl, sts := s.Presign()
		info.Presign, info.PresignSTS = ttl > 0, sts
		nb := s.NamespaceBuckets()
		info.ManagedBuckets, info.PublicDirect = nb.Managed, nb.PublicDirect
		for n, e := range nb.External {
			info.ExternalBuckets = append(info.ExternalBuckets, ExternalBucketInfo{Name: n, Public: e.Public})
		}
		sort.Slice(info.ExternalBuckets, func(i, j int) bool { return info.ExternalBuckets[i].Name < info.ExternalBuckets[j].Name })
		if details {
			info.Bucket = s.Bucket
			if c := s.Config(); c != nil {
				info.Endpoint = c.Endpoint
			}
		}
	}
	return info
}

// NamespaceBackends returns the backends of the platform with their
// details (superadmins).
func (m *Manager) NamespaceBackends(a Actor) ([]BackendInfo, error) {
	if !a.SysAdmin {
		return nil, ErrForbidden
	}
	ans := []BackendInfo{}
	r := blobstore.Router()
	names := []string{blobstore.DefaultBackendName}
	if r != nil {
		names = r.Names()
	}
	for _, n := range names {
		ans = append(ans, describeBackend(n, false, true))
	}
	return ans, nil
}

// OrganizationBackends returns the backends usable by the organization
// for the creation of the namespaces (users of the organization).
func (m *Manager) OrganizationBackends(a Actor, orgName string) ([]BackendInfo, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	if !a.InOrg(org.ID) || (!a.SysAdmin && !m.isOrgUser(org, a.ID)) {
		return nil, wrap(ErrNotFound, "organization %s", orgName)
	}
	allowed, def := orgBackends(org)
	ans := []BackendInfo{}
	for _, n := range allowed {
		ans = append(ans, describeBackend(n, n == def, a.SysAdmin))
	}
	return ans, nil
}

// OrganizationBackendsSpec sets the backends of an organization.
type OrganizationBackendsSpec struct {
	Backends []string `json:"backends"`
	Default  string   `json:"default,omitempty"`
}

// SetOrganizationBackends sets the backends of the namespaces usable by
// the organization (superadmins). The namespaces already created keep
// their backend.
func (m *Manager) SetOrganizationBackends(a Actor, orgName string, spec OrganizationBackendsSpec) ([]BackendInfo, error) {
	if !a.SysAdmin {
		return nil, ErrForbidden
	}
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	list := []string{}
	seen := map[string]bool{}
	for _, b := range spec.Backends {
		if _, err := validBackend(b); err != nil {
			return nil, err
		}
		if b = backendName(b); !seen[b] {
			seen[b] = true
			list = append(list, b)
		}
	}
	def := ""
	if spec.Default != "" {
		if _, err := validBackend(spec.Default); err != nil {
			return nil, err
		}
		def = backendName(spec.Default)
		if len(list) > 0 && !seen[def] || len(list) == 0 && def != blobstore.DefaultBackendName {
			return nil, wrap(ErrInvalid, "the default backend %s isn't enabled for the organization", def)
		}
	}
	org.NamespaceBackends, org.NamespaceBackendDefault = list, def
	if err := m.saveOrganization(org); err != nil {
		return nil, err
	}
	m.audit(&audit.Event{Source: audit.SourceAPI, Action: "organization.namespace_backends", UserID: a.ID,
		OrgID: org.ID, Resource: "orgs", ResourceID: org.Name,
		Details: map[string]string{"backends": strings.Join(list, ","), "default": def}})
	return m.OrganizationBackends(a, orgName)
}

// ---------------------------------------------------------------------
// Dedicated buckets
// ---------------------------------------------------------------------

// bucketSpec checks the dedicated bucket of a new namespace and returns
// the S3 backend and the bucket (managed: the name of the bucket,
// external: the name of the external bucket).
func (m *Manager) bucketSpec(spec NamespaceSpec, n *namespace.Namespace) (*blobstore.S3Backend, string, error) {
	if spec.S3BucketMode == "" {
		if spec.S3PublicDirect || spec.S3Bucket != "" {
			return nil, "", wrap(ErrInvalid, "s3_bucket and s3_public_direct require s3_bucket_mode (managed, external)")
		}
		return nil, "", nil
	}
	r := blobstore.Router()
	var s *blobstore.S3Backend
	if r != nil {
		s = r.S3(n.Backend)
	}
	if s == nil || !s.HasNamespaceBuckets() {
		return nil, "", wrap(ErrInvalid, "the backend %s doesn't support the dedicated buckets", backendName(n.Backend))
	}
	cfg := s.NamespaceBuckets()
	if spec.S3PublicDirect && !cfg.PublicDirect {
		return nil, "", wrap(ErrInvalid, "s3_public_direct isn't enabled on the backend %s", backendName(n.Backend))
	}
	bucket := spec.S3Bucket
	switch spec.S3BucketMode {
	case blobstore.BucketManaged:
		if !cfg.Managed {
			return nil, "", wrap(ErrInvalid, "the managed buckets aren't enabled on the backend %s", backendName(n.Backend))
		}
		if bucket == "" {
			bucket = blobstore.BucketFromTemplate(cfg.BucketTemplate, n.OrgName, n.ProjectName, n.Name, n.OwnerName)
		}
		if err := blobstore.ValidBucketName(bucket); err != nil {
			return nil, "", wrap(ErrInvalid, "%s", err.Error())
		}
		if spec.S3PublicDirect && s.Config().PublicURL == "" {
			return nil, "", wrap(ErrInvalid, "public_url isn't configured on the backend %s", backendName(n.Backend))
		}
	case blobstore.BucketExternal:
		e, ok := cfg.External[bucket]
		if !ok {
			return nil, "", wrap(ErrInvalid, "external bucket %q not configured on the backend %s", bucket, backendName(n.Backend))
		}
		if spec.S3PublicDirect && !e.Public {
			return nil, "", wrap(ErrInvalid, "the external bucket %s isn't public", bucket)
		}
	default:
		return nil, "", wrap(ErrInvalid, "invalid s3_bucket_mode %q (managed, external)", spec.S3BucketMode)
	}
	// A bucket (and an external bucket) belongs to a namespace.
	used, err := dbstore.Find[namespace.Namespace](m.Driver, NamespacesColl,
		dbcommon.Filter{"s3_bucket": bucket, "backend": n.Backend}, "")
	if err != nil {
		return nil, "", err
	}
	if len(used) > 0 {
		return nil, "", wrap(ErrConflict, "the bucket %s is used by the namespace %s", bucket, used[0].Ref())
	}
	return s, bucket, nil
}

// setupBucket creates (managed) the bucket and applies the public
// policy: the returned function undoes the changes.
func (m *Manager) setupBucket(ctx context.Context, s *blobstore.S3Backend, n *namespace.Namespace) (func(), error) {
	undo := func() {}
	if n.S3BucketMode != blobstore.BucketManaged {
		return undo, nil
	}
	if err := s.CreateBucket(ctx, n.S3Bucket); err != nil {
		if errors.Is(err, blobstore.ErrBucketExists) {
			return undo, wrap(ErrConflict, "%s", err.Error())
		}
		return undo, err
	}
	undo = func() { _ = s.RemoveBucket(context.Background(), n.S3Bucket) }
	if n.S3PublicDirect {
		if err := s.SetPublicRead(ctx, n.S3Bucket, true); err != nil {
			undo()
			return func() {}, err
		}
	}
	return undo, nil
}

// verifyPublic checks with an anonymous request that the dedicated
// bucket of the namespace is readable (storage.s3.namespace_buckets.
// verify_public).
func verifyPublic(ctx context.Context, s *blobstore.S3Backend, n *namespace.Namespace) error {
	if !n.S3PublicDirect || !s.NamespaceBuckets().IsVerifyPublic() {
		return nil
	}
	v, err := s.NamespaceView(n.Path, n.S3BucketMode, n.S3Bucket, true)
	if err != nil {
		return err
	}
	if err := v.VerifyPublic(ctx); err != nil {
		return wrap(ErrInvalid, "%s", err.Error())
	}
	return nil
}

// SetPublicDirect enables or disables the redirect of the downloads to
// the public dedicated bucket (managers of the organization): on the
// managed buckets the anonymous read policy is applied or removed, the
// external buckets aren't changed.
func (m *Manager) setPublicDirect(a Actor, n *namespace.Namespace, enable bool) error {
	if enable == n.S3PublicDirect {
		return nil
	}
	if err := m.canMigrate(a, n); err != nil {
		return err
	}
	if n.S3BucketMode == "" {
		return wrap(ErrInvalid, "the namespace %s hasn't a dedicated bucket", n.Ref())
	}
	r := blobstore.Router()
	s := r.S3(n.Backend)
	if s == nil {
		return wrap(ErrInvalid, "backend %s not configured", backendName(n.Backend))
	}
	ctx := context.Background()
	if enable {
		if n.Visibility != namespace.VisibilityPublic {
			return wrap(ErrInvalid, "s3_public_direct requires a public namespace")
		}
		cfg := s.NamespaceBuckets()
		if !cfg.PublicDirect {
			return wrap(ErrInvalid, "s3_public_direct isn't enabled on the backend %s", backendName(n.Backend))
		}
		if n.S3BucketMode == blobstore.BucketExternal && !cfg.External[n.S3Bucket].Public {
			return wrap(ErrInvalid, "the external bucket %s isn't public", n.S3Bucket)
		}
	}
	if n.S3BucketMode == blobstore.BucketManaged {
		if err := s.SetPublicRead(ctx, n.S3Bucket, enable); err != nil {
			return err
		}
	}
	n.S3PublicDirect = enable
	if enable {
		if err := verifyPublic(ctx, s, n); err != nil {
			if n.S3BucketMode == blobstore.BucketManaged {
				_ = s.SetPublicRead(ctx, n.S3Bucket, false)
			}
			n.S3PublicDirect = false
			return err
		}
	}
	return nil
}

// NamespaceMigrationSpec is the request of migration of a namespace.
type NamespaceMigrationSpec struct {
	// Backend of destination ("default" for the default backend).
	Backend string `json:"backend"`
	// DeleteSource removes the files from the previous backend at the
	// end of the migration.
	DeleteSource bool `json:"delete_source,omitempty"`
}

// canMigrate checks that the actor administers the storage of the
// organization (managers of the organization and superadmins).
func (m *Manager) canMigrate(a Actor, n *namespace.Namespace) error {
	if a.SysAdmin {
		return nil
	}
	if org := m.loadOrg(n.OrgID); org != nil && org.IsManager(a.ID) && a.CanManageOrgScope(org.ID) {
		return nil
	}
	return wrap(ErrForbidden, "only the managers of the organization migrate the namespaces")
}

// MigrateNamespace moves the files of the namespace to another backend
// (managers of the organization). The namespace is read-only during the
// migration (in background): at the end the backend of the namespace is
// changed and the namespace is writable again. With DeleteSource the
// files are removed from the previous backend after the TTL of the
// routes (the other instances of the server stop reading them). A
// failed migration leaves the namespace read-only with the error: it's
// retried with a new migration or cancelled.
func (m *Manager) MigrateNamespace(a Actor, ref string, rc RefContext, spec NamespaceMigrationSpec) (*NamespaceView, error) {
	n, err := m.Namespace(a, ref, rc, acl.PermAdmin)
	if err != nil {
		return nil, err
	}
	if err := m.canMigrate(a, n); err != nil {
		return nil, err
	}
	r := blobstore.Router()
	if r == nil {
		return nil, wrap(ErrInvalid, "storage.namespace_backends isn't configured")
	}
	if n.S3BucketMode != "" {
		return nil, wrap(ErrInvalid, "the namespace %s has a dedicated bucket: create a new namespace and sync the files", n.Ref())
	}
	org := m.loadOrg(n.OrgID)
	if org == nil {
		return nil, wrap(ErrNotFound, "organization of the namespace %s", n.Ref())
	}
	to, err := orgBackend(a, org, spec.Backend)
	if err != nil {
		return nil, err
	}
	if spec.Backend == "" {
		return nil, wrap(ErrInvalid, "the backend of destination is mandatory")
	}
	if n.Migration != nil && n.Migration.Status == namespace.MigrationRunning {
		return nil, wrap(ErrConflict, "the namespace %s is already in migration", n.Ref())
	}
	if to == n.Backend {
		return nil, wrap(ErrInvalid, "the namespace %s is already on the backend %s", n.Ref(), backendName(to))
	}
	n.Migration = &namespace.Migration{From: n.Backend, To: to, Status: namespace.MigrationRunning,
		DeleteSource: spec.DeleteSource, By: a.ID, StartedTime: time.Now().UTC().Format(time.RFC3339)}
	if err := m.saveNamespace(n); err != nil {
		return nil, err
	}
	m.audit(&audit.Event{Source: audit.SourceAPI, Action: "namespace.migrate", UserID: a.ID,
		OrgID: n.OrgID, ProjectID: n.ProjectID, Resource: "namespaces", ResourceID: n.ID,
		Details: map[string]string{"ref": n.Ref(), "from": backendName(n.Migration.From), "to": backendName(to)}})
	id := n.ID
	runAsync(func() { m.runMigration(r, id) })
	v := m.namespaceView(a, n)
	return &v, nil
}

// runMigration copies the files and switches the backend of the
// namespace.
func (m *Manager) runMigration(r *blobstore.RouterBackend, id string) {
	n, err := m.getNamespace(id)
	if err != nil || n.Migration == nil {
		return
	}
	mig := *n.Migration
	log := logrus.WithFields(logrus.Fields{"component": "namespaces", "namespace": n.Ref(),
		"from": backendName(mig.From), "to": backendName(mig.To)})
	src, dst := r.Named(mig.From), r.Named(mig.To)
	ctx := context.Background()
	err = func() error {
		if src == nil || dst == nil {
			return wrap(ErrInvalid, "backend not configured")
		}
		// A clean destination (e.g. the files of a failed migration).
		if err := dst.Delete(ctx, blobstore.AreaNamespaces, n.Path); err != nil {
			return err
		}
		if err := dst.EnsureDir(ctx, blobstore.AreaNamespaces, n.Path); err != nil {
			return err
		}
		return blobstore.CopyBetween(ctx, src, blobstore.AreaNamespaces, n.Path, dst, blobstore.AreaNamespaces, n.Path)
	}()

	// Reload: the other fields could be changed during the copy.
	cur, lerr := m.getNamespace(id)
	if lerr != nil {
		log.WithField("error", lerr.Error()).Error("Namespace removed during the migration")
		return
	}
	if err != nil {
		cur.Migration = &mig
		cur.Migration.Status, cur.Migration.Error = namespace.MigrationFailed, err.Error()
		_ = m.saveNamespace(cur)
		log.WithField("error", err.Error()).Error("Migration of the namespace failed")
		return
	}
	cur.Backend, cur.Migration = mig.To, nil
	if err := m.saveNamespace(cur); err != nil {
		log.WithField("error", err.Error()).Error("Error on save the migrated namespace")
		return
	}
	r.Invalidate(cur.Path)
	m.audit(&audit.Event{Source: audit.SourceSystem, Action: "namespace.migrated", UserID: mig.By,
		OrgID: cur.OrgID, ProjectID: cur.ProjectID, Resource: "namespaces", ResourceID: cur.ID,
		Details: map[string]string{"ref": cur.Ref(), "from": backendName(mig.From), "to": backendName(mig.To)}})
	log.Info("Namespace migrated")
	if mig.DeleteSource {
		// The other instances use the previous backend until the TTL of
		// their routes.
		time.Sleep(2 * r.TTL)
		if err := src.Delete(ctx, blobstore.AreaNamespaces, cur.Path); err != nil {
			log.WithField("error", err.Error()).Warn("Error on remove the files from the previous backend")
		}
	}
}

// CancelNamespaceMigration cancels a failed migration (or, with force, a
// running migration interrupted by a restart of the server): the files
// copied on the backend of destination are removed and the namespace
// stays on its backend.
func (m *Manager) CancelNamespaceMigration(a Actor, ref string, rc RefContext, force bool) (*NamespaceView, error) {
	n, err := m.Namespace(a, ref, rc, acl.PermAdmin)
	if err != nil {
		return nil, err
	}
	if err := m.canMigrate(a, n); err != nil {
		return nil, err
	}
	if n.Migration == nil {
		return nil, wrap(ErrInvalid, "the namespace %s isn't in migration", n.Ref())
	}
	if n.Migration.Status == namespace.MigrationRunning && !force {
		return nil, wrap(ErrConflict, "the migration of the namespace %s is running (force to cancel it)", n.Ref())
	}
	if dst := blobstore.NamedBackend(n.Migration.To); dst != nil && n.Migration.To != n.Backend {
		_ = dst.Delete(context.Background(), blobstore.AreaNamespaces, n.Path)
	}
	n.Migration = nil
	if err := m.saveNamespace(n); err != nil {
		return nil, err
	}
	v := m.namespaceView(a, n)
	return &v, nil
}
