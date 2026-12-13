/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package blobstore abstracts where Mottainai stores files: task
// artefacts, namespaces and storages. Two backends are available:
//
//   - dir: the local filesystem (the historical behavior). Every area
//     is mapped to the path defined in the storage section of the config.
//   - s3: an S3 compatible object storage (AWS, Silo/MinIO, Ceph RGW, ...).
//     Every area is a prefix inside the configured bucket.
//
// Build logs are not managed here: they are appended continuously
// and remain on the local artefact path.
package blobstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

type Area string

const (
	AreaArtefacts  Area = "artefacts"
	AreaNamespaces Area = "namespaces"
	AreaStorages   Area = "storages"

	BackendDir = "dir"
	BackendS3  = "s3"
)

var ErrNotFound = errors.New("object not found")

// MetadataSHA256 is the user metadata of the S3 objects with the
// sha256 of the content (x-amz-meta-sha256). It's set on upload and it
// is kept by the server side copies: the sync compares the hashes
// without downloading the objects.
const MetadataSHA256 = "Sha256"

type ObjectInfo struct {
	Key         string    `json:"key"`
	Size        int64     `json:"size"`
	ModTime     time.Time `json:"mod_time"`
	ContentType string    `json:"content_type,omitempty"`
	// SHA256 of the content when known without reading the object
	// (S3 metadata). Empty otherwise.
	SHA256 string `json:"sha256,omitempty"`
	// ETag of the backend (S3) when available.
	ETag string `json:"etag,omitempty"`
	// Target of the object when it's a symlink (never followed).
	Symlink string `json:"symlink,omitempty"`
}

type Backend interface {
	Type() string

	// Put writes an object. size could be -1 if unknown.
	Put(ctx context.Context, area Area, key string, r io.Reader, size int64) error
	// PutSymlink writes a symlink (the caller validates the target with
	// ValidateSymlink). The symlinks are never followed.
	PutSymlink(ctx context.Context, area Area, key, target string) error
	// Get returns the reader of an object (ErrSymlink for a symlink).
	// The caller must close it.
	Get(ctx context.Context, area Area, key string) (io.ReadCloser, *ObjectInfo, error)
	Stat(ctx context.Context, area Area, key string) (*ObjectInfo, error)
	// List returns all the files (and symlinks) under prefix (recursive)
	// with path relative to the prefix and with a leading '/'.
	List(ctx context.Context, area Area, prefix string) ([]string, error)
	// ListDirs returns the first level entries of the area.
	ListDirs(ctx context.Context, area Area) ([]string, error)
	// Delete removes an object or a whole tree.
	Delete(ctx context.Context, area Area, prefix string) error
	// Copy copies a tree (or an object) to another position.
	Copy(ctx context.Context, srcArea Area, srcPrefix string, dstArea Area, dstPrefix string) error
	// EnsureDir creates the directory for the backends that need it.
	EnsureDir(ctx context.Context, area Area, prefix string) error
	// PresignGet returns an URL valid for ttl to download the object
	// directly from the backend or an empty string if it isn't supported.
	PresignGet(ctx context.Context, area Area, key string, ttl time.Duration) (string, error)
	// Checksum returns the sha256 of an object: the metadata of the
	// object if available, otherwise it's calculated reading the
	// content.
	Checksum(ctx context.Context, area Area, key string) (string, error)
}

// CleanKey normalizes the key and rejects path traversal.
func CleanKey(parts ...string) (string, error) {
	joined := path.Join(parts...)
	joined = strings.ReplaceAll(joined, "\\", "/")
	cleaned := path.Clean("/" + joined)
	for _, s := range strings.Split(joined, "/") {
		if s == ".." {
			return "", fmt.Errorf("invalid key %s", joined)
		}
	}
	return strings.TrimPrefix(cleaned, "/"), nil
}

func NewBackend(cfg *setting.StorageConfig) (Backend, error) {
	switch cfg.Type {
	case "", BackendDir:
		return NewDirBackend(map[Area]string{
			AreaArtefacts:  cfg.ArtefactPath,
			AreaNamespaces: cfg.NamespacePath,
			AreaStorages:   cfg.StoragePath,
		}), nil
	case BackendS3:
		return NewS3Backend(cfg.GetS3())
	}
	return nil, fmt.Errorf("invalid storage type %s", cfg.Type)
}

var (
	defaultBackend Backend
	// baseBackend is the default backend without the router and the
	// wrappers (e.g. quotas).
	baseBackend   Backend
	defaultRouter *RouterBackend
	defaultMutex  sync.Mutex
)

var backendNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// newNamespaceBackend creates an additional backend of the namespaces.
func newNamespaceBackend(name string, c setting.NamespaceBackendConfig) (Backend, error) {
	if !backendNameRegex.MatchString(name) || name == DefaultBackendName {
		return nil, fmt.Errorf("invalid name of the namespace backend %q", name)
	}
	switch c.Type {
	case "", BackendDir:
		if c.Path == "" || !filepath.IsAbs(c.Path) {
			return nil, fmt.Errorf("namespace backend %s: the path must be absolute", name)
		}
		return NewDirBackend(map[Area]string{AreaNamespaces: c.Path}), nil
	case BackendS3:
		s3cfg := c.S3
		return NewS3Backend(&s3cfg)
	}
	return nil, fmt.Errorf("namespace backend %s: invalid type %s", name, c.Type)
}

// Setup initializes the default backend used by the server. With the
// additional backends of the namespaces (storage.namespace_backends)
// the backend is a router (see Router): the lookup of the backend of the
// namespaces is set with SetRouteLookup.
func Setup(cfg *setting.Config) (Backend, error) {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	b, err := NewBackend(cfg.GetStorage())
	if err != nil {
		return nil, err
	}
	baseBackend = b
	backends := map[string]Backend{}
	// Two backends on the same directory would share (and remove on a
	// migration) the same files.
	roots := map[string]string{}
	if p := LocalPath(b, AreaNamespaces, ""); p != "" {
		roots[filepath.Clean(p)] = DefaultBackendName
	}
	for name, c := range cfg.GetStorage().NamespaceBackends {
		nb, err := newNamespaceBackend(name, c)
		if err != nil {
			return nil, err
		}
		if p := LocalPath(nb, AreaNamespaces, ""); p != "" {
			if other, dup := roots[filepath.Clean(p)]; dup {
				return nil, fmt.Errorf("the namespace backends %s and %s use the same directory %s", name, other, p)
			}
			roots[filepath.Clean(p)] = name
		}
		backends[name] = nb
	}
	// The router resolves the backend (and the dedicated bucket) of the
	// namespaces: without additional backends and dedicated buckets it
	// uses always the default backend.
	defaultRouter = NewRouterBackend(b, backends, nil)
	b = defaultRouter
	defaultBackend = b
	return b, nil
}

// Router returns the router of the backends (nil before Setup).
func Router() *RouterBackend {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	return defaultRouter
}

// NamedBackend returns the backend of a namespace (the default for an
// empty name): nil if it doesn't exist.
func NamedBackend(name string) Backend {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	if defaultRouter != nil {
		return defaultRouter.Named(name)
	}
	if name == "" || name == DefaultBackendName {
		return baseBackend
	}
	return nil
}

// SetRouteLookup sets the lookup of the backend of the namespaces.
func SetRouteLookup(l RouteLookup) {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	if defaultRouter != nil {
		defaultRouter.Lookup = l
	}
}

// LocalPath returns the path on the filesystem of a key of a directory
// backend (empty for the other backends).
func LocalPath(b Backend, area Area, key string) string {
	d, ok := b.(*DirBackend)
	if !ok {
		return ""
	}
	root, k, err := d.resolve(area, key)
	if err != nil {
		return ""
	}
	return filepath.Join(root, filepath.FromSlash(k))
}

// Default returns the backend initialized by Setup().
func Default() Backend {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	return defaultBackend
}

// SetDefault overrides the default backend (useful on tests).
func SetDefault(b Backend) {
	defaultMutex.Lock()
	defer defaultMutex.Unlock()
	defaultBackend = b
}
