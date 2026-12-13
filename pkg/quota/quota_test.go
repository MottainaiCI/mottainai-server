/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
)

// fakeRunner records the commands and returns the configured outputs.
type fakeRunner struct {
	calls   []string
	outputs map[string]string
	fail    map[string]bool
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	c := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, c)
	for prefix := range f.fail {
		if strings.HasPrefix(c, prefix) {
			return "", errors.New("failed")
		}
	}
	for prefix, out := range f.outputs {
		if strings.HasPrefix(c, prefix) {
			return out, nil
		}
	}
	return "", nil
}

// memDocs is an in-memory document store.
type memDocs struct {
	docs map[string]map[string]map[string]interface{}
}

func newMemDocs() *memDocs { return &memDocs{docs: map[string]map[string]map[string]interface{}{}} }

func cp(d map[string]interface{}) map[string]interface{} {
	b, _ := json.Marshal(d)
	ans := map[string]interface{}{}
	json.Unmarshal(b, &ans)
	return ans
}
func (m *memDocs) GetDocument(c, id string) (map[string]interface{}, error) {
	if d, ok := m.docs[c][id]; ok {
		return cp(d), nil
	}
	return nil, nil
}
func (m *memDocs) PutDocument(c, id string, d map[string]interface{}) error {
	if m.docs[c] == nil {
		m.docs[c] = map[string]map[string]interface{}{}
	}
	m.docs[c][id] = cp(d)
	return nil
}
func (m *memDocs) InsertDocument(c, id string, d map[string]interface{}) error {
	return m.PutDocument(c, id, d)
}
func (m *memDocs) DeleteDocument(c, id string) error { delete(m.docs[c], id); return nil }
func (m *memDocs) FindDocuments(c string, f dbcommon.Filter, _ string) ([]dbcommon.DocItem, error) {
	ans := []dbcommon.DocItem{}
	for id, d := range m.docs[c] {
		ok := true
		for k, v := range f {
			if fmt.Sprint(d[k]) != fmt.Sprint(v) {
				ok = false
			}
		}
		if ok {
			ans = append(ans, dbcommon.DocItem{Id: id, Content: cp(d)})
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Id < ans[j].Id })
	return ans, nil
}
func (m *memDocs) EnsureCollection(string, [][]string) error { return nil }

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"": 0, "1024": 1024, "10K": 10 << 10, "5MiB": 5 << 20, "2G": 2 << 30, "1TB": 1 << 40} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("%s: %d %v", in, got, err)
		}
	}
	if _, err := ParseSize("abc"); err == nil {
		t.Error("expected error")
	}
}

func TestZFSProvider(t *testing.T) {
	r := &fakeRunner{fail: map[string]bool{"zfs list": true},
		outputs: map[string]string{"zfs get": "123456\n"}}
	z := &ZFS{Runner: r, Datasets: map[string]string{"namespaces": "tank/ns"}}
	q := &Quota{Area: blobstore.AreaNamespaces, Path: "acme/ci/ns/repo", LimitBytes: 1 << 30}
	dir := filepath.Join(t.TempDir(), "repo")
	if err := z.Prepare(context.Background(), q, dir); err != nil {
		t.Fatal(err)
	}
	if err := z.Apply(context.Background(), q, dir); err != nil {
		t.Fatal(err)
	}
	used, err := z.Used(context.Background(), q, dir)
	if err != nil || used != 123456 || q.Dataset != "tank/ns/acme/ci/ns/repo" {
		t.Fatalf("unexpected used %d %v %+v", used, err, q)
	}
	want := []string{
		"zfs list -H -o name tank/ns/acme/ci/ns/repo",
		"zfs create -p tank/ns/acme/ci/ns/repo",
		"zfs set quota=1073741824 tank/ns/acme/ci/ns/repo",
		"zfs get -Hp -o value used tank/ns/acme/ci/ns/repo",
	}
	if strings.Join(r.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unexpected commands %v", r.calls)
	}

	// A directory with data can't become a dataset.
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0644)
	if err := z.Prepare(context.Background(), &Quota{Area: blobstore.AreaNamespaces, Path: "x"}, dir); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("expected ErrNotEmpty, got %v", err)
	}
}

func TestBtrfsAndXFSProviders(t *testing.T) {
	r := &fakeRunner{fail: map[string]bool{"btrfs subvolume show": true},
		outputs: map[string]string{
			"btrfs qgroup show":      "qgroupid rfer excl max_rfer\n-------- ---- ---- --------\n0/257 4096 4096 1073741824\n",
			"xfs_quota -x -c report": "#0 100 0 0 00 [--------]\n#42 2048 0 1048576 00 [--------]\n",
		}}
	b := &Btrfs{Runner: r}
	dir := filepath.Join(t.TempDir(), "org")
	q := &Quota{Area: blobstore.AreaNamespaces, Path: "acme", LimitBytes: 1 << 30}
	if err := b.Prepare(context.Background(), q, dir); err != nil {
		t.Fatal(err)
	}
	b.Apply(context.Background(), q, dir)
	if used, err := b.Used(context.Background(), q, dir); err != nil || used != 4096 {
		t.Fatalf("btrfs used %d %v", used, err)
	}
	if r.calls[1] != "btrfs subvolume create "+dir || r.calls[2] != "btrfs qgroup limit 1073741824 "+dir {
		t.Fatalf("unexpected btrfs commands %v", r.calls)
	}

	r.calls = nil
	x := &XFS{Runner: r, Mountpoints: map[string]string{"namespaces": "/srv"}}
	xq := &Quota{Area: blobstore.AreaNamespaces, Path: "acme", ProjectID: 42, LimitBytes: 1 << 20}
	if err := x.Prepare(context.Background(), xq, dir); err != nil {
		t.Fatal(err)
	}
	x.Apply(context.Background(), xq, dir)
	if used, err := x.Used(context.Background(), xq, dir); err != nil || used != 2048*1024 {
		t.Fatalf("xfs used %d %v", used, err)
	}
	if r.calls[0] != "xfs_quota -x -c project -s -p "+dir+" 42 /srv" ||
		r.calls[1] != "xfs_quota -x -c limit -p bhard=1048576 42 /srv" {
		t.Fatalf("unexpected xfs commands %v", r.calls)
	}
	if ProjectID(&Quota{Area: "namespaces", Path: "a"}) == 0 {
		t.Fatal("project id 0 is reserved")
	}
}

func TestAppQuota(t *testing.T) {
	ctx := context.Background()
	inner := blobstore.NewDirBackend(map[blobstore.Area]string{
		blobstore.AreaNamespaces: t.TempDir(),
		blobstore.AreaArtefacts:  t.TempDir(),
	})
	m := &Manager{Store: newMemDocs(), Provider: &App{Store: inner},
		Roots: map[blobstore.Area]string{}, RescanTTL: time.Hour,
		used: map[string]int64{}, scanned: map[string]time.Time{}}
	store := WrapBackend(inner, m)

	if err := m.Set(ctx, &Quota{Kind: KindOrg, Ref: "o1", OrgID: "o1",
		Area: blobstore.AreaNamespaces, Path: "acme", LimitBytes: 10}); err != nil {
		t.Fatal(err)
	}
	put := func(key, data string, size int64) error {
		return store.Put(ctx, blobstore.AreaNamespaces, key, strings.NewReader(data), size)
	}
	if err := put("acme/ci/ns/a/f1", "123456", 6); err != nil {
		t.Fatal(err)
	}
	if err := put("acme/ci/ns/a/f2", "123456", 6); !errors.Is(err, ErrExceeded) {
		t.Fatalf("expected quota exceeded, got %v", err)
	}
	// Unknown size: written and refused at the end.
	if err := put("acme/ci/ns/a/f3", "12345678", -1); !errors.Is(err, ErrExceeded) {
		t.Fatalf("expected quota exceeded with unknown size, got %v", err)
	}
	if _, err := inner.Stat(ctx, blobstore.AreaNamespaces, "acme/ci/ns/a/f3"); err == nil {
		t.Fatal("the file over the quota must be removed")
	}
	// Outside of the quota.
	if err := put("other/x", "123456789012", 12); err != nil {
		t.Fatal(err)
	}
	// After the delete the space is available again.
	if err := store.Delete(ctx, blobstore.AreaNamespaces, "acme/ci/ns/a/f1"); err != nil {
		t.Fatal(err)
	}
	if err := put("acme/ci/ns/a/f2", "1234567890", 10); err != nil {
		t.Fatal(err)
	}

	// Sync (tag) of the artefacts: the copy is refused over the quota.
	inner.Put(ctx, blobstore.AreaArtefacts, "t1/big", strings.NewReader("123456789012"), 12)
	_, err := blobstore.Sync(ctx, store, blobstore.Location{Area: blobstore.AreaArtefacts, Prefix: "t1"},
		blobstore.Location{Area: blobstore.AreaNamespaces, Prefix: "acme/ci/ns/b"}, blobstore.SyncOptions{})
	if !IsExceeded(err) {
		t.Fatalf("expected quota exceeded on sync, got %v", err)
	}

	list := m.List(ctx, "o1")
	if len(list) != 1 || list[0].UsedBytes != 10 || list[0].AvailableBytes != 0 {
		t.Fatalf("unexpected usage %+v", list)
	}
	if err := m.Remove(ctx, blobstore.AreaNamespaces, "acme"); err != nil {
		t.Fatal(err)
	}
	if err := put("acme/ci/ns/a/f4", "123456", 6); err != nil {
		t.Fatalf("no quota after the remove: %v", err)
	}
}
