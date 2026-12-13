/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"strings"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
)

// RefContext is the context of the relative references of namespaces
// and storages: organization and project names or the task (agents).
type RefContext struct {
	Org     string
	Project string
	Task    string
}

func (r RefContext) options(opts map[string]interface{}) map[string]interface{} {
	if opts == nil {
		opts = map[string]interface{}{}
	}
	if r.Task != "" {
		opts["task"] = r.Task
	}
	if r.Org != "" {
		opts["org"] = r.Org
	}
	if r.Project != "" {
		opts["project"] = r.Project
	}
	return opts
}

// isID returns true if the reference is the id of a document.
func isID(ref string) bool {
	if len(ref) != 32 {
		return false
	}
	for _, c := range ref {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// NamespaceView is a namespace returned by the API.
type NamespaceView struct {
	namespace.Namespace
	Ref        string   `json:"ref"`
	Permission string   `json:"permission"`
	Aliases    []string `json:"aliases"`
	// Directory of the files (backends of type dir, administrators).
	LocalPath string `json:"local_path,omitempty"`
}

// NamespaceSpec is the request to create a namespace.
type NamespaceSpec struct {
	Organization string                  `json:"organization"`
	Project      string                  `json:"project"`
	Scope        string                  `json:"scope,omitempty"`
	Owner        string                  `json:"owner,omitempty"`
	Name         string                  `json:"name"`
	Description  string                  `json:"description,omitempty"`
	Visibility   string                  `json:"visibility,omitempty"`
	Cache        *namespace.CacheOptions `json:"cache,omitempty"`
	ACL          []acl.Entry             `json:"acl,omitempty"`
	// Backend of the files (storage.namespace_backends).
	Backend  string `json:"backend,omitempty"`
	ReadOnly bool   `json:"read_only,omitempty"`
	// Dedicated bucket (S3): managed or external, bucket and redirect
	// of the downloads to the bucket readable without token.
	S3BucketMode   string `json:"s3_bucket_mode,omitempty"`
	S3Bucket       string `json:"s3_bucket,omitempty"`
	S3PublicDirect bool   `json:"s3_public_direct,omitempty"`
}

// NamespaceUpdate is the request to update a namespace (nil fields are
// not modified).
type NamespaceUpdate struct {
	Description *string                 `json:"description,omitempty"`
	Visibility  *string                 `json:"visibility,omitempty"`
	Cache       *namespace.CacheOptions `json:"cache,omitempty"`
	ACL         *[]acl.Entry            `json:"acl,omitempty"`
	ReadOnly    *bool                   `json:"read_only,omitempty"`
	// S3PublicDirect enables or disables the redirect to the public
	// dedicated bucket.
	S3PublicDirect *bool `json:"s3_public_direct,omitempty"`
}

// NamespaceFilter filters the list of the namespaces.
type NamespaceFilter struct {
	Org     string
	Project string
	Scope   string
	Owner   string
}

// SyncReport is the report of a sync (sync, clone, tag, append).
type SyncReport = NamespaceSyncReport

// NamespaceResolve returns the namespace of a reference:
// <id>, <org>/<project>/<name>, <org>/<project>/~<user>/<name>, the path
// of the namespace or a relative reference (<name>, ~/<name>,
// ~<user>/<name>) with the context.
func NamespaceResolve(c HttpClient, ref string, rc RefContext) (*NamespaceView, error) {
	var n NamespaceView
	opts := rc.options(map[string]interface{}{"ref": ref})
	err := routeCall(c, v1.Schema.GetNamespaceRoute("resolve"), opts, nil, &n)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// namespaceID returns the id of the namespace of the reference.
func namespaceID(c HttpClient, ref string, rc RefContext) (string, error) {
	if isID(ref) {
		return ref, nil
	}
	n, err := NamespaceResolve(c, ref, rc)
	if err != nil {
		return "", err
	}
	return n.ID, nil
}

// nsCall resolves the reference and calls the route of the namespace.
func nsCall(c HttpClient, route, ref string, rc RefContext, body, target interface{}) error {
	id, err := namespaceID(c, ref, rc)
	if err != nil {
		return err
	}
	opts := rc.options(map[string]interface{}{":id": id})
	return routeCall(c, v1.Schema.GetNamespaceRoute(route), opts, body, target)
}

// NamespaceList returns the namespaces visible to the user.
func NamespaceList(c HttpClient, f NamespaceFilter) ([]NamespaceView, error) {
	list := []NamespaceView{}
	opts := map[string]interface{}{}
	for k, v := range map[string]string{"org": f.Org, "project": f.Project, "scope": f.Scope, "owner": f.Owner} {
		if v != "" {
			opts[k] = v
		}
	}
	err := routeCall(c, v1.Schema.GetNamespaceRoute("show_all"), opts, nil, &list)
	return list, err
}

// NamespaceCreate creates a namespace.
func NamespaceCreate(c HttpClient, spec NamespaceSpec) (*NamespaceView, error) {
	var n NamespaceView
	if err := routeCall(c, v1.Schema.GetNamespaceRoute("create"), nil, spec, &n); err != nil {
		return nil, err
	}
	return &n, nil
}

// NamespaceShow returns a namespace.
func NamespaceShow(c HttpClient, ref string, rc RefContext) (*NamespaceView, error) {
	return NamespaceResolve(c, ref, rc)
}

// NamespaceUpdateOptions updates description, visibility, cache and ACL.
func NamespaceUpdateOptions(c HttpClient, ref string, rc RefContext, u NamespaceUpdate) (*NamespaceView, error) {
	var n NamespaceView
	if err := nsCall(c, "update", ref, rc, u, &n); err != nil {
		return nil, err
	}
	return &n, nil
}

// NamespaceMigrate starts the migration of the files of the namespace to
// another backend (the namespace is read-only until the end).
func NamespaceMigrate(c HttpClient, ref string, rc RefContext, backend string, deleteSource bool) (*NamespaceView, error) {
	var n NamespaceView
	body := map[string]interface{}{"backend": backend, "delete_source": deleteSource}
	if err := nsCall(c, "migrate", ref, rc, body, &n); err != nil {
		return nil, err
	}
	return &n, nil
}

// NamespaceMigrationCancel cancels a failed migration (force: also a
// running one).
func NamespaceMigrationCancel(c HttpClient, ref string, rc RefContext, force bool) (*NamespaceView, error) {
	id, err := namespaceID(c, ref, rc)
	if err != nil {
		return nil, err
	}
	opts := rc.options(map[string]interface{}{":id": id})
	if force {
		opts["force"] = "true"
	}
	var n NamespaceView
	err = routeCall(c, v1.Schema.GetNamespaceRoute("migrate_cancel"), opts, nil, &n)
	return &n, err
}

// BackendInfo is a backend of the namespaces (see
// orgmanager.BackendInfo).
type BackendInfo struct {
	Name            string `json:"name"`
	Type            string `json:"type"`
	Default         bool   `json:"default"`
	Presign         bool   `json:"presign,omitempty"`
	PresignSTS      bool   `json:"presign_sts,omitempty"`
	ManagedBuckets  bool   `json:"managed_buckets,omitempty"`
	PublicDirect    bool   `json:"s3_public_direct,omitempty"`
	ExternalBuckets []struct {
		Name   string `json:"name"`
		Public bool   `json:"public"`
	} `json:"external_buckets,omitempty"`
	Path     string `json:"path,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
}

// NamespaceBackends returns the backends of the platform (superadmins).
func NamespaceBackends(c HttpClient) ([]BackendInfo, error) {
	ans := []BackendInfo{}
	err := routeCall(c, v1.Schema.GetNamespaceRoute("backends"), nil, nil, &ans)
	return ans, err
}

// OrgNamespaceBackends returns the backends usable by the organization.
func OrgNamespaceBackends(c HttpClient, org string) ([]BackendInfo, error) {
	ans := []BackendInfo{}
	err := orgCall(c, "namespace_backends", orgOpts(org), nil, &ans)
	return ans, err
}

// OrgSetNamespaceBackends sets the backends of the organization
// (superadmins).
func OrgSetNamespaceBackends(c HttpClient, org string, backends []string, def string) ([]BackendInfo, error) {
	ans := []BackendInfo{}
	err := orgCall(c, "namespace_backends_set", orgOpts(org),
		map[string]interface{}{"backends": backends, "default": def}, &ans)
	return ans, err
}

// NamespaceDelete removes a namespace.
func NamespaceDelete(c HttpClient, ref string, rc RefContext) error {
	return nsCall(c, "delete", ref, rc, nil, nil)
}

// NamespaceFiles returns the files of a namespace.
func NamespaceFiles(c HttpClient, ref string, rc RefContext) ([]string, error) {
	list := []string{}
	err := nsCall(c, "show_artefacts", ref, rc, nil, &list)
	return list, err
}

// NamespaceRemovePaths removes files or directories of a namespace.
func NamespaceRemovePaths(c HttpClient, ref string, rc RefContext, paths ...string) error {
	return nsCall(c, "remove", ref, rc, map[string]interface{}{"paths": paths}, nil)
}

// NamespaceTag synchronizes the namespace with the artefacts of a task:
// only the changed files are copied, the files not present in the
// artefacts are removed.
func NamespaceTag(c HttpClient, ref string, rc RefContext, task string) (*SyncReport, error) {
	var r SyncReport
	err := nsCall(c, "tag", ref, rc, map[string]interface{}{"task": task}, &r)
	return &r, err
}

// NamespaceAppend copies the artefacts of a task in the namespace.
func NamespaceAppend(c HttpClient, ref string, rc RefContext, task string) (*SyncReport, error) {
	var r SyncReport
	err := nsCall(c, "append", ref, rc, map[string]interface{}{"task": task}, &r)
	return &r, err
}

// NamespaceClone mirrors the source namespace in the namespace.
func NamespaceClone(c HttpClient, ref string, rc RefContext, source string) (*SyncReport, error) {
	var r SyncReport
	err := nsCall(c, "clone", ref, rc, map[string]interface{}{"source": source}, &r)
	return &r, err
}

// NamespaceSyncFrom synchronizes the namespace from the source.
func NamespaceSyncFrom(c HttpClient, ref string, rc RefContext, opts NamespaceSyncOptions) (*SyncReport, error) {
	var r SyncReport
	body := map[string]interface{}{
		"source":  opts.From,
		"delete":  opts.Delete,
		"dry_run": opts.DryRun,
		"filters": opts.Filters,
	}
	err := nsCall(c, "sync", ref, rc, body, &r)
	return &r, err
}

// Alias is a global alias of a namespace.
type Alias = namespace.Alias

// AliasList returns the aliases visible to the user.
func AliasList(c HttpClient) ([]Alias, error) {
	list := []Alias{}
	err := routeCall(c, v1.Schema.GetAliasRoute("show_all"), nil, nil, &list)
	return list, err
}

// AliasSet creates the alias of the namespace (unique in the
// installation): the namespace is exposed under /direct/<alias>.
func AliasSet(c HttpClient, alias, ref string, rc RefContext) (*Alias, error) {
	var a Alias
	opts := rc.options(map[string]interface{}{":alias": alias})
	err := routeCall(c, v1.Schema.GetAliasRoute("set"), opts, map[string]string{"namespace": ref}, &a)
	return &a, err
}

// AliasDelete removes an alias.
func AliasDelete(c HttpClient, alias string) error {
	return routeCall(c, v1.Schema.GetAliasRoute("delete"), map[string]interface{}{":alias": alias}, nil, nil)
}

// NamespaceEntries returns the files of a namespace with size and
// symlink targets.
func NamespaceEntries(c HttpClient, ref string, rc RefContext) ([]blobstore.Entry, error) {
	id, err := namespaceID(c, ref, rc)
	if err != nil {
		return nil, err
	}
	list := []blobstore.Entry{}
	opts := rc.options(map[string]interface{}{":id": id, "details": "true"})
	err = routeCall(c, v1.Schema.GetNamespaceRoute("show_artefacts"), opts, nil, &list)
	return list, err
}

// NamespaceQuota returns the quota of the namespace with the usage.
func NamespaceQuota(c HttpClient, ref string, rc RefContext) (*QuotaUsage, error) {
	var u QuotaUsage
	err := nsCall(c, "quota", ref, rc, nil, &u)
	return &u, err
}

// NamespaceQuotaSet sets the quota of the namespace (e.g. "10G", "0"
// keeps only the accounting).
func NamespaceQuotaSet(c HttpClient, ref string, rc RefContext, limit string) (*QuotaUsage, error) {
	var u QuotaUsage
	err := nsCall(c, "quota_set", ref, rc, map[string]string{"limit": limit}, &u)
	return &u, err
}

// NamespaceQuotaDelete removes the quota of the namespace.
func NamespaceQuotaDelete(c HttpClient, ref string, rc RefContext) error {
	return nsCall(c, "quota_delete", ref, rc, nil, nil)
}
