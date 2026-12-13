/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultBackendName is the name of the default backend (storage.type).
const DefaultBackendName = "default"

// Route is the position of the files of a namespace: the backend (empty
// for the default) and, on the S3 backends, the dedicated bucket
// (managed or external) and its public access.
type Route struct {
	Backend    string
	BucketMode string
	Bucket     string
	Public     bool
}

// RouteLookup returns the route of a namespace from the key of the
// namespace in the area (an empty route for the default backend).
type RouteLookup func(nsPath string) (Route, error)

// RouterBackend routes the objects of the namespaces to the backends
// defined by the namespaces (e.g. the critical namespaces on S3 and the
// others on a local directory exposed with rsync). The other areas
// (artefacts, storages) and the namespaces without a backend use the
// default backend.
//
// The backend of a namespace is resolved from the key of the object:
// the keys of the namespaces are <org>/<project>/ns/<name>/... and
// <org>/<project>/users/<user>/<name>/... The resolution is cached for
// TTL: the backend of a namespace is set on creation (and changed only
// by an explicit migration), the other instances of the server see a
// new namespace at most after TTL.
type RouterBackend struct {
	Default  Backend
	Backends map[string]Backend
	Lookup   RouteLookup
	TTL      time.Duration

	mu    sync.Mutex
	cache map[string]routeEntry
}

type routeEntry struct {
	route   Route
	backend Backend
	expire  time.Time
}

var _ Backend = (*RouterBackend)(nil)

// NewRouterBackend returns the router of the backends.
func NewRouterBackend(def Backend, backends map[string]Backend, lookup RouteLookup) *RouterBackend {
	return &RouterBackend{Default: def, Backends: backends, Lookup: lookup, TTL: time.Minute,
		cache: map[string]routeEntry{}}
}

// Has returns true if the backend exists (the default included).
func (r *RouterBackend) Has(name string) bool {
	if name == "" || name == DefaultBackendName {
		return true
	}
	_, ok := r.Backends[name]
	return ok
}

// Names returns the names of the backends (the default first).
func (r *RouterBackend) Names() []string {
	ans := []string{}
	for n := range r.Backends {
		ans = append(ans, n)
	}
	sort.Strings(ans)
	return append([]string{DefaultBackendName}, ans...)
}

// Named returns the backend of a name (nil if missing).
func (r *RouterBackend) Named(name string) Backend {
	if name == "" || name == DefaultBackendName {
		return r.Default
	}
	return r.Backends[name]
}

// Invalidate drops the cached route of a namespace (creation, removal
// and migration on this instance).
func (r *RouterBackend) Invalidate(nsPath string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cache, strings.Trim(nsPath, "/"))
}

// NamespaceKeyRoot returns the key of the namespace of an object of the
// area of the namespaces (empty if the key isn't inside a namespace).
func NamespaceKeyRoot(key string) string {
	segs := strings.Split(strings.Trim(key, "/"), "/")
	switch {
	case len(segs) >= 4 && segs[2] == "ns":
		return strings.Join(segs[:4], "/")
	case len(segs) >= 5 && segs[2] == "users":
		return strings.Join(segs[:5], "/")
	}
	return ""
}

// needLookup returns true if the namespaces could be outside the
// default backend (additional backends or dedicated buckets).
func (r *RouterBackend) needLookup() bool {
	if r.Lookup == nil {
		return false
	}
	if len(r.Backends) > 0 {
		return true
	}
	s, ok := r.Default.(*S3Backend)
	return ok && s.HasNamespaceBuckets()
}

// ForRoute returns the backend of the files of a namespace (root) with
// the route: the named backend or the view of its dedicated bucket.
func (r *RouterBackend) ForRoute(root string, rt Route) (Backend, error) {
	b := r.Named(rt.Backend)
	if b == nil {
		return nil, fmt.Errorf("backend %s of the namespace %s not configured", rt.Backend, root)
	}
	if rt.BucketMode == "" {
		return b, nil
	}
	s, ok := b.(*S3Backend)
	if !ok {
		return nil, fmt.Errorf("the backend %s of the namespace %s doesn't support the dedicated buckets", rt.Backend, root)
	}
	return s.NamespaceView(root, rt.BucketMode, rt.Bucket, rt.Public)
}

func (r *RouterBackend) entry(root string) (routeEntry, error) {
	r.mu.Lock()
	e, ok := r.cache[root]
	r.mu.Unlock()
	if ok && time.Now().Before(e.expire) {
		return e, nil
	}
	rt, err := r.Lookup(root)
	if err != nil {
		return e, fmt.Errorf("backend of the namespace %s: %w", root, err)
	}
	b, err := r.ForRoute(root, rt)
	if err != nil {
		return e, err
	}
	e = routeEntry{route: rt, backend: b, expire: time.Now().Add(r.TTL)}
	r.mu.Lock()
	r.cache[root] = e
	r.mu.Unlock()
	return e, nil
}

// route returns the backend of an object.
func (r *RouterBackend) route(area Area, key string) (Backend, error) {
	if area != AreaNamespaces || !r.needLookup() {
		return r.Default, nil
	}
	root := NamespaceKeyRoot(key)
	if root == "" {
		return r.Default, nil
	}
	e, err := r.entry(root)
	if err != nil {
		return nil, err
	}
	return e.backend, nil
}

// PublicURL returns the URL of the object on the public dedicated bucket
// of its namespace (empty when the namespace isn't public direct).
func (r *RouterBackend) PublicURL(area Area, key string) string {
	b, err := r.route(area, key)
	if err != nil {
		return ""
	}
	if s, ok := b.(*S3Backend); ok {
		return s.PublicURL(area, key)
	}
	return ""
}

// S3 returns the S3 backend of a name (nil for the other types).
func (r *RouterBackend) S3(name string) *S3Backend {
	s, _ := r.Named(name).(*S3Backend)
	return s
}

func (r *RouterBackend) Type() string { return r.Default.Type() }

func (r *RouterBackend) Put(ctx context.Context, area Area, key string, rd io.Reader, size int64) error {
	b, err := r.route(area, key)
	if err != nil {
		return err
	}
	return b.Put(ctx, area, key, rd, size)
}

func (r *RouterBackend) PutSymlink(ctx context.Context, area Area, key, target string) error {
	b, err := r.route(area, key)
	if err != nil {
		return err
	}
	return b.PutSymlink(ctx, area, key, target)
}

func (r *RouterBackend) Get(ctx context.Context, area Area, key string) (io.ReadCloser, *ObjectInfo, error) {
	b, err := r.route(area, key)
	if err != nil {
		return nil, nil, err
	}
	return b.Get(ctx, area, key)
}

func (r *RouterBackend) Stat(ctx context.Context, area Area, key string) (*ObjectInfo, error) {
	b, err := r.route(area, key)
	if err != nil {
		return nil, err
	}
	return b.Stat(ctx, area, key)
}

func (r *RouterBackend) List(ctx context.Context, area Area, prefix string) ([]string, error) {
	b, err := r.route(area, prefix)
	if err != nil {
		return nil, err
	}
	return b.List(ctx, area, prefix)
}

// ListDirs merges the first level entries of all the backends.
func (r *RouterBackend) ListDirs(ctx context.Context, area Area) ([]string, error) {
	seen := map[string]bool{}
	ans := []string{}
	backends := []Backend{r.Default}
	if area == AreaNamespaces {
		for _, n := range r.Names()[1:] {
			backends = append(backends, r.Backends[n])
		}
	}
	for _, b := range backends {
		l, err := b.ListDirs(ctx, area)
		if err != nil {
			return nil, err
		}
		for _, d := range l {
			if !seen[d] {
				seen[d] = true
				ans = append(ans, d)
			}
		}
	}
	sort.Strings(ans)
	return ans, nil
}

func (r *RouterBackend) Delete(ctx context.Context, area Area, prefix string) error {
	b, err := r.route(area, prefix)
	if err != nil {
		return err
	}
	return b.Delete(ctx, area, prefix)
}

func (r *RouterBackend) EnsureDir(ctx context.Context, area Area, prefix string) error {
	b, err := r.route(area, prefix)
	if err != nil {
		return err
	}
	return b.EnsureDir(ctx, area, prefix)
}

func (r *RouterBackend) PresignGet(ctx context.Context, area Area, key string, ttl time.Duration) (string, error) {
	b, err := r.route(area, key)
	if err != nil {
		return "", err
	}
	return b.PresignGet(ctx, area, key, ttl)
}

func (r *RouterBackend) Checksum(ctx context.Context, area Area, key string) (string, error) {
	b, err := r.route(area, key)
	if err != nil {
		return "", err
	}
	return b.Checksum(ctx, area, key)
}

// Copy copies inside the backend when source and destination are on the
// same backend (server side), otherwise the objects are streamed from a
// backend to the other (symlinks included, never followed).
func (r *RouterBackend) Copy(ctx context.Context, srcArea Area, srcPrefix string, dstArea Area, dstPrefix string) error {
	src, err := r.route(srcArea, srcPrefix)
	if err != nil {
		return err
	}
	dst, err := r.route(dstArea, dstPrefix)
	if err != nil {
		return err
	}
	if src == dst {
		return src.Copy(ctx, srcArea, srcPrefix, dstArea, dstPrefix)
	}
	return CopyBetween(ctx, src, srcArea, srcPrefix, dst, dstArea, dstPrefix)
}

// CopyBetween copies an object or a tree from a backend to another one.
func CopyBetween(ctx context.Context, src Backend, srcArea Area, srcPrefix string,
	dst Backend, dstArea Area, dstPrefix string) error {
	srcPrefix, dstPrefix = strings.Trim(srcPrefix, "/"), strings.Trim(dstPrefix, "/")
	// A single object (file or symlink): Stat of a directory (tree) is
	// ErrNotFound on all the backends.
	if info, err := src.Stat(ctx, srcArea, srcPrefix); err == nil && info != nil {
		return copyObject(ctx, src, srcArea, srcPrefix, dst, dstArea, dstPrefix)
	}
	files, err := src.List(ctx, srcArea, srcPrefix)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := strings.TrimPrefix(f, "/")
		if err := copyObject(ctx, src, srcArea, srcPrefix+"/"+rel, dst, dstArea, dstPrefix+"/"+rel); err != nil {
			return err
		}
	}
	return nil
}

func copyObject(ctx context.Context, src Backend, srcArea Area, srcKey string, dst Backend, dstArea Area, dstKey string) error {
	rd, info, err := src.Get(ctx, srcArea, srcKey)
	if errors.Is(err, ErrSymlink) && info != nil {
		return dst.PutSymlink(ctx, dstArea, dstKey, info.Symlink)
	}
	if err != nil {
		return err
	}
	defer rd.Close()
	size := int64(-1)
	if info != nil {
		size = info.Size
	}
	return dst.Put(ctx, dstArea, dstKey, rd, size)
}
