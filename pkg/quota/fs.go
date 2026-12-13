/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package quota

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// emptyDir returns true if the directory doesn't exist or it's empty.
func emptyDir(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
		return false, err
	}
	return len(entries) == 0, nil
}

// ---------------------------------------------------------------------
// ZFS
// ---------------------------------------------------------------------

// ZFS creates a dataset for every directory with quota. The root
// dataset of every area must be mounted on the path of the area: the
// child datasets inherit the mountpoint (<root dataset>/<key> is
// mounted on <area path>/<key>).
type ZFS struct {
	Runner Runner
	// Root dataset of every area.
	Datasets map[string]string
}

func (z *ZFS) Name() string { return "zfs" }

func (z *ZFS) dataset(q *Quota) (string, error) {
	if q.Dataset != "" {
		return q.Dataset, nil
	}
	root := z.Datasets[string(q.Area)]
	if root == "" {
		return "", fmt.Errorf("zfs: no dataset configured for the area %s", q.Area)
	}
	return path.Join(root, strings.Trim(q.Path, "/")), nil
}

func (z *ZFS) Prepare(ctx context.Context, q *Quota, dir string) error {
	ds, err := z.dataset(q)
	if err != nil {
		return err
	}
	q.Dataset = ds
	// Already a dataset (e.g. quota set again).
	if _, err := z.Runner.Run(ctx, "zfs", "list", "-H", "-o", "name", ds); err == nil {
		return nil
	}
	empty, err := emptyDir(dir)
	if err != nil {
		return err
	}
	if !empty {
		return fmt.Errorf("%w: %s (move the data on the new dataset)", ErrNotEmpty, dir)
	}
	// The empty directory is replaced by the mountpoint of the dataset.
	os.Remove(dir)
	if _, err := z.Runner.Run(ctx, "zfs", "create", "-p", ds); err != nil {
		return err
	}
	q.Prepared = true
	return nil
}

func (z *ZFS) Apply(ctx context.Context, q *Quota, dir string) error {
	ds, err := z.dataset(q)
	if err != nil {
		return err
	}
	value := "none"
	if q.LimitBytes > 0 {
		value = strconv.FormatInt(q.LimitBytes, 10)
	}
	_, err = z.Runner.Run(ctx, "zfs", "set", "quota="+value, ds)
	return err
}

func (z *ZFS) Used(ctx context.Context, q *Quota, dir string) (int64, error) {
	ds, err := z.dataset(q)
	if err != nil {
		return 0, err
	}
	out, err := z.Runner.Run(ctx, "zfs", "get", "-Hp", "-o", "value", "used", ds)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(out), 10, 64)
}

func (z *ZFS) Release(ctx context.Context, q *Quota, dir string) error {
	q.LimitBytes = 0
	return z.Apply(ctx, q, dir)
}

// ---------------------------------------------------------------------
// Btrfs
// ---------------------------------------------------------------------

// Btrfs creates a subvolume for every directory with quota and limits
// its qgroup. The quotas must be enabled on the filesystem (btrfs quota
// enable <mountpoint>). The data of a nested subvolume (e.g. a namespace
// with quota inside an organization with quota) isn't counted by the
// qgroup of the parent subvolume.
type Btrfs struct {
	Runner Runner
}

func (b *Btrfs) Name() string { return "btrfs" }

func (b *Btrfs) Prepare(ctx context.Context, q *Quota, dir string) error {
	if _, err := b.Runner.Run(ctx, "btrfs", "subvolume", "show", dir); err == nil {
		return nil
	}
	empty, err := emptyDir(dir)
	if err != nil {
		return err
	}
	if !empty {
		return fmt.Errorf("%w: %s (move the data on the new subvolume)", ErrNotEmpty, dir)
	}
	os.Remove(dir)
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		return err
	}
	if _, err := b.Runner.Run(ctx, "btrfs", "subvolume", "create", dir); err != nil {
		return err
	}
	q.Prepared = true
	return nil
}

func (b *Btrfs) Apply(ctx context.Context, q *Quota, dir string) error {
	value := "none"
	if q.LimitBytes > 0 {
		value = strconv.FormatInt(q.LimitBytes, 10)
	}
	_, err := b.Runner.Run(ctx, "btrfs", "qgroup", "limit", value, dir)
	return err
}

// Used returns the referenced bytes of the qgroup of the subvolume
// (btrfs qgroup show -rF --raw <dir>: qgroupid rfer excl max_rfer).
func (b *Btrfs) Used(ctx context.Context, q *Quota, dir string) (int64, error) {
	out, err := b.Runner.Run(ctx, "btrfs", "qgroup", "show", "-rF", "--raw", dir)
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.HasPrefix(f[0], "0/") {
			return strconv.ParseInt(f[1], 10, 64)
		}
	}
	return 0, fmt.Errorf("btrfs: qgroup of %s not found", dir)
}

func (b *Btrfs) Release(ctx context.Context, q *Quota, dir string) error {
	q.LimitBytes = 0
	return b.Apply(ctx, q, dir)
}

// ---------------------------------------------------------------------
// XFS
// ---------------------------------------------------------------------

// XFS uses the project quotas: every directory with quota is a project
// (the filesystem must be mounted with prjquota). A file belongs to one
// project: the data of a namespace with quota inside an organization
// with quota is counted only by the namespace.
type XFS struct {
	Runner Runner
	// Mountpoint of the filesystem of every area (empty: findmnt).
	Mountpoints map[string]string
}

func (x *XFS) Name() string { return "xfs" }

func (x *XFS) mountpoint(ctx context.Context, q *Quota, dir string) (string, error) {
	if m := x.Mountpoints[string(q.Area)]; m != "" {
		return m, nil
	}
	out, err := x.Runner.Run(ctx, "findmnt", "-n", "-o", "TARGET", "-T", dir)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// ProjectID returns the project id of a quota: an hash of area and
// path (never 0, the default project).
func ProjectID(q *Quota) uint32 {
	h := fnv.New32a()
	h.Write([]byte(string(q.Area) + "\x00" + strings.Trim(q.Path, "/")))
	id := h.Sum32() & 0x7fffffff
	if id == 0 {
		id = 1
	}
	return id
}

func (x *XFS) Prepare(ctx context.Context, q *Quota, dir string) error {
	if q.ProjectID == 0 {
		q.ProjectID = ProjectID(q)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	mnt, err := x.mountpoint(ctx, q, dir)
	if err != nil {
		return err
	}
	// -s sets the project (and the inheritance) on the existing files.
	_, err = x.Runner.Run(ctx, "xfs_quota", "-x", "-c",
		fmt.Sprintf("project -s -p %s %d", dir, q.ProjectID), mnt)
	if err == nil {
		q.Prepared = true
	}
	return err
}

func (x *XFS) Apply(ctx context.Context, q *Quota, dir string) error {
	mnt, err := x.mountpoint(ctx, q, dir)
	if err != nil {
		return err
	}
	_, err = x.Runner.Run(ctx, "xfs_quota", "-x", "-c",
		fmt.Sprintf("limit -p bhard=%d %d", q.LimitBytes, q.ProjectID), mnt)
	return err
}

// Used parses xfs_quota report -p -b -n -N: "#<id> <used KiB> ...".
func (x *XFS) Used(ctx context.Context, q *Quota, dir string) (int64, error) {
	mnt, err := x.mountpoint(ctx, q, dir)
	if err != nil {
		return 0, err
	}
	out, err := x.Runner.Run(ctx, "xfs_quota", "-x", "-c", "report -p -b -n -N", mnt)
	if err != nil {
		return 0, err
	}
	want := fmt.Sprintf("#%d", q.ProjectID)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == want {
			kb, err := strconv.ParseInt(f[1], 10, 64)
			return kb * 1024, err
		}
	}
	return 0, nil
}

func (x *XFS) Release(ctx context.Context, q *Quota, dir string) error {
	q.LimitBytes = 0
	return x.Apply(ctx, q, dir)
}

// Destroy removes the dataset (and its children) of the quota.
func (z *ZFS) Destroy(ctx context.Context, q *Quota, dir string) error {
	ds, err := z.dataset(q)
	if err != nil {
		return err
	}
	_, err = z.Runner.Run(ctx, "zfs", "destroy", "-r", ds)
	return err
}

// Destroy removes the subvolume of the quota.
func (b *Btrfs) Destroy(ctx context.Context, q *Quota, dir string) error {
	_, err := b.Runner.Run(ctx, "btrfs", "subvolume", "delete", dir)
	return err
}
