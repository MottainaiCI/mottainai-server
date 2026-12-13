/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package quota

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// Collection of the quotas.
const Coll = "Quotas"

// App is the provider of the application: the usage is calculated with
// the listing of the backend and updated on every write; the writes
// over the limit are refused by the Backend wrapper.
type App struct {
	Store blobstore.Backend
}

func (a *App) Name() string                                  { return "app" }
func (a *App) Prepare(context.Context, *Quota, string) error { return nil }
func (a *App) Apply(context.Context, *Quota, string) error   { return nil }
func (a *App) Release(context.Context, *Quota, string) error { return nil }
func (a *App) Used(ctx context.Context, q *Quota, _ string) (int64, error) {
	entries, err := blobstore.ListEntries(ctx, a.Store, q.Area, q.Path)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, e := range entries {
		n += e.Size
	}
	return n, nil
}

// Manager manages the quotas: documents, provider and cache of the
// usage of the app provider.
type Manager struct {
	Store    dbcommon.DocumentStore
	Provider Provider
	// Path of the areas (dir backend).
	Roots     map[blobstore.Area]string
	Defaults  Defaults
	RescanTTL time.Duration

	mu       sync.Mutex
	quotas   []Quota
	loadedAt time.Time
	used     map[string]int64
	scanned  map[string]time.Time
}

// Defaults are the default limits of new organizations and namespaces.
type Defaults struct {
	OrgBytes       int64
	NamespaceBytes int64
	OrgAreas       []blobstore.Area
}

// NewManager creates the manager of the configuration. It returns nil
// when the quotas are disabled.
func NewManager(cfg *setting.StorageConfig, store dbcommon.DocumentStore, backend blobstore.Backend) (*Manager, error) {
	qc := cfg.Quota
	if !qc.Enable {
		return nil, nil
	}
	m := &Manager{
		Store: store,
		Roots: map[blobstore.Area]string{
			blobstore.AreaArtefacts:  cfg.ArtefactPath,
			blobstore.AreaNamespaces: cfg.NamespacePath,
			blobstore.AreaStorages:   cfg.StoragePath,
		},
		RescanTTL: time.Duration(qc.RescanSec) * time.Second,
		used:      map[string]int64{},
		scanned:   map[string]time.Time{},
	}
	if m.RescanTTL <= 0 {
		m.RescanTTL = 10 * time.Minute
	}
	var err error
	if m.Defaults.OrgBytes, err = ParseSize(qc.DefaultOrg); err != nil {
		return nil, err
	}
	if m.Defaults.NamespaceBytes, err = ParseSize(qc.DefaultNamespace); err != nil {
		return nil, err
	}
	areas := qc.OrgAreas
	if len(areas) == 0 {
		areas = []string{string(blobstore.AreaNamespaces), string(blobstore.AreaStorages)}
	}
	for _, a := range areas {
		switch blobstore.Area(a) {
		case blobstore.AreaNamespaces, blobstore.AreaStorages, blobstore.AreaArtefacts:
			m.Defaults.OrgAreas = append(m.Defaults.OrgAreas, blobstore.Area(a))
		default:
			return nil, fmt.Errorf("invalid quota area %s", a)
		}
	}

	provider := qc.Provider
	if cfg.Type == blobstore.BackendS3 {
		if provider != "" && provider != "app" {
			return nil, fmt.Errorf("the s3 backend supports only the app quota provider")
		}
		provider = "app"
	}
	switch provider {
	case "", "app":
		m.Provider = &App{Store: backend}
	case "zfs":
		m.Provider = &ZFS{Runner: ExecRunner{}, Datasets: qc.ZFSDatasets}
	case "btrfs":
		m.Provider = &Btrfs{Runner: ExecRunner{}}
	case "xfs":
		m.Provider = &XFS{Runner: ExecRunner{}, Mountpoints: qc.XFSMountpoints}
	default:
		return nil, fmt.Errorf("invalid quota provider %s (zfs, btrfs, xfs, app)", provider)
	}
	if err := store.EnsureCollection(Coll, [][]string{{"organization_id"}, {"kind", "ref"}}); err != nil {
		return nil, err
	}
	return m, nil
}

// OrgPath returns the directory of an organization in an area.
func OrgPath(area blobstore.Area, orgName string) string {
	if area == blobstore.AreaStorages {
		return "org/" + orgName
	}
	return orgName
}

func (m *Manager) dir(q *Quota) string {
	return filepath.Join(m.Roots[q.Area], filepath.FromSlash(strings.Trim(q.Path, "/")))
}

// load reloads the quotas from the database (at most every minute).
func (m *Manager) load(force bool) []Quota {
	m.mu.Lock()
	defer m.mu.Unlock()
	if force || m.quotas == nil || time.Since(m.loadedAt) > time.Minute {
		list, err := dbstore.Find[Quota](m.Store, Coll, dbcommon.Filter{}, "")
		if err == nil {
			m.quotas = list
			m.loadedAt = time.Now()
		}
	}
	return m.quotas
}

// Covering returns the quotas of the directories that contain the key.
func (m *Manager) Covering(area blobstore.Area, key string) []Quota {
	ans := []Quota{}
	for _, q := range m.load(false) {
		if q.Covers(area, key) {
			ans = append(ans, q)
		}
	}
	return ans
}

// Get returns the quota of a directory (nil if missing).
func (m *Manager) Get(area blobstore.Area, key string) (*Quota, error) {
	return dbstore.Get[Quota](m.Store, Coll, DocID(area, key))
}

// Set creates or updates the quota of the directory: the first time the
// provider prepares the directory (dataset, subvolume, project).
func (m *Manager) Set(ctx context.Context, q *Quota) error {
	q.ID = DocID(q.Area, q.Path)
	if cur, err := m.Get(q.Area, q.Path); err != nil {
		return err
	} else if cur != nil {
		q.Dataset, q.ProjectID, q.Prepared = cur.Dataset, cur.ProjectID, cur.Prepared
	}
	q.Provider = m.Provider.Name()
	dir := m.dir(q)
	if !q.Prepared {
		if err := m.Provider.Prepare(ctx, q, dir); err != nil {
			return err
		}
	}
	if err := m.Provider.Apply(ctx, q, dir); err != nil {
		return err
	}
	q.UpdatedTime = now()
	if err := dbstore.Put(m.Store, Coll, q.ID, q); err != nil {
		return err
	}
	m.load(true)
	return nil
}

// Remove removes the quota of the directory (the data isn't touched).
func (m *Manager) Remove(ctx context.Context, area blobstore.Area, key string) error {
	q, err := m.Get(area, key)
	if err != nil || q == nil {
		return err
	}
	if err := m.Provider.Release(ctx, q, m.dir(q)); err != nil {
		return err
	}
	if err := m.Store.DeleteDocument(Coll, q.ID); err != nil {
		return err
	}
	m.load(true)
	return nil
}

// RemoveByRef removes the quotas of an organization or a namespace.
func (m *Manager) RemoveByRef(ctx context.Context, kind, ref string) error {
	list, err := dbstore.Find[Quota](m.Store, Coll, dbcommon.Filter{"kind": kind, "ref": ref}, "")
	if err != nil {
		return err
	}
	for _, q := range list {
		if err := m.Remove(ctx, q.Area, q.Path); err != nil {
			return err
		}
	}
	return nil
}

// usedLocked returns the usage of the quota (cached for the app
// provider).
func (m *Manager) usedCached(ctx context.Context, q *Quota) (int64, error) {
	m.mu.Lock()
	n, ok := m.used[q.ID]
	fresh := ok && time.Since(m.scanned[q.ID]) < m.RescanTTL
	m.mu.Unlock()
	if fresh {
		return n, nil
	}
	n, err := m.Provider.Used(ctx, q, m.dir(q))
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	m.used[q.ID] = n
	m.scanned[q.ID] = time.Now()
	m.mu.Unlock()
	return n, nil
}

// Usage returns the usage of the quota.
func (m *Manager) Usage(ctx context.Context, q *Quota) Usage {
	u := Usage{Quota: *q, AvailableBytes: -1}
	n, err := m.Provider.Used(ctx, q, m.dir(q))
	if err != nil {
		u.Error = err.Error()
		return u
	}
	u.UsedBytes = n
	if q.LimitBytes > 0 {
		u.AvailableBytes = q.LimitBytes - n
		if u.AvailableBytes < 0 {
			u.AvailableBytes = 0
		}
	}
	return u
}

// List returns the quotas of an organization (or all with empty org)
// with the usage.
func (m *Manager) List(ctx context.Context, orgID string) []Usage {
	filter := dbcommon.Filter{}
	if orgID != "" {
		filter["organization_id"] = orgID
	}
	list, _ := dbstore.Find[Quota](m.Store, Coll, filter, "path")
	ans := make([]Usage, 0, len(list))
	for i := range list {
		ans = append(ans, m.Usage(ctx, &list[i]))
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Path < ans[j].Path })
	return ans
}

// IsApp returns true if the quotas are enforced by the application.
func (m *Manager) IsApp() bool { return m.Provider.Name() == "app" }

// Reserve checks that size bytes could be written under the key and
// accounts them (app provider only: the kernel providers enforce the
// quotas by themselves).
func (m *Manager) Reserve(ctx context.Context, area blobstore.Area, key string, size int64) error {
	if !m.IsApp() || size <= 0 {
		return nil
	}
	covering := m.Covering(area, key)
	for i := range covering {
		q := &covering[i]
		if q.LimitBytes <= 0 {
			continue
		}
		n, err := m.usedCached(ctx, q)
		if err != nil {
			return err
		}
		if n+size > q.LimitBytes {
			return fmt.Errorf("%w: %s %s (%d of %d bytes used)", ErrExceeded, q.Kind, q.Path, n, q.LimitBytes)
		}
	}
	m.mu.Lock()
	for _, q := range covering {
		if _, ok := m.used[q.ID]; ok {
			m.used[q.ID] += size
		}
	}
	m.mu.Unlock()
	return nil
}

// Invalidate forces the recalculation of the usage of the quotas that
// contain the key (after a delete).
func (m *Manager) Invalidate(area blobstore.Area, key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, q := range m.quotas {
		if q.Covers(area, key) || strings.HasPrefix(strings.Trim(q.Path, "/")+"/", strings.Trim(key, "/")+"/") {
			delete(m.used, q.ID)
		}
	}
}

// IsExceeded returns true for the errors of the quotas (ErrExceeded or
// EDQUOT of the filesystem).
func IsExceeded(err error) bool {
	return err != nil && (errors.Is(err, ErrExceeded) || isEDQUOT(err))
}

// Destroyer is implemented by the providers that create a dataset or a
// subvolume for the quotas: Destroy removes it with its data.
type Destroyer interface {
	Destroy(ctx context.Context, q *Quota, dir string) error
}

// DestroyByRef removes the quotas of an organization or a namespace
// that is going to be deleted: the datasets and subvolumes created for
// them are destroyed (with their data).
func (m *Manager) DestroyByRef(ctx context.Context, kind, ref string) error {
	list, err := dbstore.Find[Quota](m.Store, Coll, dbcommon.Filter{"kind": kind, "ref": ref}, "")
	if err != nil {
		return err
	}
	for i := range list {
		q := &list[i]
		if d, ok := m.Provider.(Destroyer); ok && q.Prepared {
			if err := d.Destroy(ctx, q, m.dir(q)); err != nil {
				return err
			}
		} else if err := m.Provider.Release(ctx, q, m.dir(q)); err != nil {
			return err
		}
		if err := m.Store.DeleteDocument(Coll, q.ID); err != nil {
			return err
		}
	}
	m.load(true)
	return nil
}
