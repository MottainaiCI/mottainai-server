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
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// tmpUploadPrefix is the prefix of the temporary files used by Put.
// They are hidden by List.
const tmpUploadPrefix = ".mottainai-upload-"

// DirBackend stores the objects on the local filesystem.
//
// The symlinks are stored as symlinks (PutSymlink) and they are never
// followed by the server: the content of their target is never read.
//   - a path with a symlink in an intermediate component is refused;
//   - Get of a symlink returns ErrSymlink with the info of the link,
//     Stat returns the link (ObjectInfo.Symlink is the target, the
//     checksum is the hash of the target string);
//   - the files are opened with O_NOFOLLOW (no race between the check
//     and the open);
//   - List and the tar streams report the link, Copy copies the link;
//   - Put replaces a symlink instead of writing through it and Delete
//     removes the link and not its target.
type DirBackend struct {
	Roots map[Area]string
}

func NewDirBackend(roots map[Area]string) *DirBackend {
	return &DirBackend{Roots: roots}
}

func (d *DirBackend) Type() string { return BackendDir }

func (d *DirBackend) root(area Area) (string, error) {
	root, ok := d.Roots[area]
	if !ok || root == "" {
		return "", fmt.Errorf("area %s not configured", area)
	}
	return filepath.Clean(root), nil
}

// resolve returns the root of the area and the cleaned key.
func (d *DirBackend) resolve(area Area, key string) (string, string, error) {
	root, err := d.root(area)
	if err != nil {
		return "", "", err
	}
	_, k, err := SafeJoin(root, key)
	if err != nil {
		return "", "", err
	}
	return root, k, nil
}

func (d *DirBackend) Put(ctx context.Context, area Area, key string, r io.Reader, size int64) error {
	root, k, err := d.resolve(area, key)
	if err != nil {
		return err
	}
	if k == "" {
		return fmt.Errorf("invalid empty key")
	}
	return writeFileNoFollow(root, k, r, size, time.Time{})
}

// writeFileNoFollow writes the file atomically: the content is written
// on a temporary file in the same directory and then renamed on the
// target path. An existing file or symlink is replaced (the target of
// the symlink is never touched), an existing directory is an error.
func writeFileNoFollow(root, k string, r io.Reader, size int64, mtime time.Time) error {
	dir, err := MkdirAllNoFollow(root, path.Dir(k))
	if err != nil {
		return err
	}
	p := filepath.Join(dir, path.Base(k))

	if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
		return fmt.Errorf("%w: unable to replace the directory %s with a file", ErrIsDir, k)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	tmp, err := os.CreateTemp(dir, tmpUploadPrefix+"*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			os.Remove(tmpName)
		}
	}()

	n, err := io.Copy(tmp, r)
	if err == nil && size >= 0 && n != size {
		err = fmt.Errorf("incomplete upload of %s: received %d bytes of %d", k, n, size)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err = os.Chmod(tmpName, 0644); err != nil {
		return err
	}
	if !mtime.IsZero() {
		if err = os.Chtimes(tmpName, mtime, mtime); err != nil {
			return err
		}
	}

	// rename(2) replaces atomically a file or a symlink (not its target).
	if err = os.Rename(tmpName, p); err != nil {
		if fi, lerr := os.Lstat(p); lerr == nil && fi.IsDir() {
			return fmt.Errorf("%w: unable to replace the directory %s with a file", ErrIsDir, k)
		}
		return err
	}
	renamed = true
	return nil
}

// PutSymlink creates (or replaces atomically) the symlink key with the
// target. The target is never resolved.
func (d *DirBackend) PutSymlink(ctx context.Context, area Area, key, target string) error {
	root, k, err := d.resolve(area, key)
	if err != nil {
		return err
	}
	if k == "" {
		return fmt.Errorf("invalid empty key")
	}
	dir, err := MkdirAllNoFollow(root, path.Dir(k))
	if err != nil {
		return err
	}
	p := filepath.Join(dir, path.Base(k))
	if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
		return fmt.Errorf("%w: unable to replace the directory %s with a symlink", ErrIsDir, k)
	}
	tmp := filepath.Join(dir, tmpUploadPrefix+"link-"+path.Base(k))
	os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// statSymlink returns the info of the symlink of the key (nil if the
// key isn't a symlink).
func (d *DirBackend) statSymlink(area Area, key string) (*ObjectInfo, error) {
	root, k, err := d.resolve(area, key)
	if err != nil || k == "" {
		return nil, err
	}
	p, fi, err := LstatNoFollow(root, k)
	if err != nil || fi == nil || fi.Mode()&fs.ModeSymlink == 0 {
		return nil, nil
	}
	target, err := os.Readlink(p)
	if err != nil {
		return nil, err
	}
	return &ObjectInfo{Key: key, Size: int64(len(target)), ModTime: fi.ModTime(),
		Symlink: target, SHA256: SymlinkChecksum(target)}, nil
}

// lookupFile returns the path and the info of a regular file.
// Symlinks, directories and paths with symlinks are reported as ErrNotFound.
func (d *DirBackend) lookupFile(area Area, key string) (string, fs.FileInfo, error) {
	root, k, err := d.resolve(area, key)
	if err != nil {
		return "", nil, err
	}
	p, fi, err := LstatNoFollow(root, k)
	if err != nil {
		if errors.Is(err, ErrSymlink) || errors.Is(err, ErrNotDir) {
			return "", nil, ErrNotFound
		}
		return "", nil, err
	}
	if k == "" || fi == nil || !fi.Mode().IsRegular() {
		return "", nil, ErrNotFound
	}
	return p, fi, nil
}

func newObjectInfo(key, p string, fi fs.FileInfo) *ObjectInfo {
	return &ObjectInfo{
		Key:         key,
		Size:        fi.Size(),
		ModTime:     fi.ModTime(),
		ContentType: mime.TypeByExtension(filepath.Ext(p)),
	}
}

func (d *DirBackend) Get(ctx context.Context, area Area, key string) (io.ReadCloser, *ObjectInfo, error) {
	p, _, err := d.lookupFile(area, key)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if li, _ := d.statSymlink(area, key); li != nil {
				return nil, li, ErrSymlink
			}
		}
		return nil, nil, err
	}
	f, fi, err := OpenNoFollow(p)
	if err != nil {
		if errors.Is(err, ErrSymlink) || errors.Is(err, ErrIsDir) ||
			errors.Is(err, fs.ErrNotExist) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	return f, newObjectInfo(key, p, fi), nil
}

func (d *DirBackend) Stat(ctx context.Context, area Area, key string) (*ObjectInfo, error) {
	p, fi, err := d.lookupFile(area, key)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if li, lerr := d.statSymlink(area, key); li != nil || lerr != nil {
				return li, lerr
			}
		}
		return nil, err
	}
	return newObjectInfo(key, p, fi), nil
}

// lookupDir returns the path of a directory without symlinks or an
// empty string if it doesn't exist.
func (d *DirBackend) lookupDir(area Area, key string) (string, error) {
	root, k, err := d.resolve(area, key)
	if err != nil {
		return "", err
	}
	p, fi, err := LstatNoFollow(root, k)
	if err != nil {
		if errors.Is(err, ErrSymlink) || errors.Is(err, ErrNotDir) {
			return "", nil
		}
		return "", err
	}
	if fi == nil || !fi.IsDir() {
		return "", nil
	}
	if k == "" {
		// The root of the area could be a symlink defined by the admin.
		if p, err = filepath.EvalSymlinks(p); err != nil {
			return "", err
		}
	}
	return p, nil
}

func (d *DirBackend) List(ctx context.Context, area Area, prefix string) ([]string, error) {
	base, err := d.lookupDir(area, prefix)
	if err != nil {
		return nil, err
	}
	ans := []string{}
	if base == "" {
		return ans, nil
	}
	// WalkDir doesn't follow symlinks: they are listed as files (the
	// link, not the target).
	err = filepath.WalkDir(base, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if (!e.Type().IsRegular() && e.Type()&fs.ModeSymlink == 0) || strings.HasPrefix(e.Name(), tmpUploadPrefix) {
			return nil
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		ans = append(ans, "/"+filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(ans)
	return ans, err
}

func (d *DirBackend) ListDirs(ctx context.Context, area Area) ([]string, error) {
	base, err := d.lookupDir(area, "")
	if err != nil {
		return nil, err
	}
	ans := []string{}
	if base == "" {
		return ans, nil
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ans, nil
		}
		return nil, err
	}
	for _, e := range entries {
		// The type is read with lstat: a symlink to a directory isn't a dir.
		if e.Type()&fs.ModeSymlink == 0 && e.IsDir() {
			ans = append(ans, e.Name())
		}
	}
	return ans, nil
}

func (d *DirBackend) Delete(ctx context.Context, area Area, prefix string) error {
	root, k, err := d.resolve(area, prefix)
	if err != nil {
		return err
	}
	if k == "" {
		return errors.New("refusing to delete the whole area")
	}
	p, fi, err := LstatNoFollow(root, k)
	if err != nil {
		if errors.Is(err, ErrNotDir) {
			return nil
		}
		// A symlink on a parent: refuse to remove something outside the tree.
		return err
	}
	if fi == nil {
		return nil
	}
	// RemoveAll removes a symlink and not its target and it doesn't
	// follow the symlinks inside the tree.
	return os.RemoveAll(p)
}

func (d *DirBackend) Copy(ctx context.Context, srcArea Area, srcPrefix string, dstArea Area, dstPrefix string) error {
	srcRoot, sk, err := d.resolve(srcArea, srcPrefix)
	if err != nil {
		return err
	}
	dstRoot, dk, err := d.resolve(dstArea, dstPrefix)
	if err != nil {
		return err
	}

	src, fi, err := LstatNoFollow(srcRoot, sk)
	if err != nil {
		if errors.Is(err, ErrSymlink) || errors.Is(err, ErrNotDir) {
			// Symlinks are skipped.
			return nil
		}
		return err
	}
	if fi == nil {
		return nil
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		// The link is copied, never its target.
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return d.PutSymlink(ctx, dstArea, dk, target)
	}

	if fi.Mode().IsRegular() {
		return copyFileNoFollow(src, dstRoot, dk)
	}
	if !fi.IsDir() {
		return nil
	}
	if sk == "" {
		if src, err = filepath.EvalSymlinks(src); err != nil {
			return err
		}
	}

	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := path.Join(dk, filepath.ToSlash(rel))
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			// The link is copied, never its target.
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return d.PutSymlink(ctx, dstArea, target, linkTarget)
		case e.IsDir():
			_, err = MkdirAllNoFollow(dstRoot, target)
			return err
		case e.Type().IsRegular():
			if strings.HasPrefix(e.Name(), tmpUploadPrefix) {
				return nil
			}
			return copyFileNoFollow(p, dstRoot, target)
		}
		// Devices, sockets, pipes, ...
		return nil
	})
}

func copyFileNoFollow(src, dstRoot, dstKey string) error {
	f, fi, err := OpenNoFollow(src)
	if err != nil {
		if errors.Is(err, ErrSymlink) {
			return nil
		}
		return err
	}
	defer f.Close()
	return writeFileNoFollow(dstRoot, dstKey, f, fi.Size(), fi.ModTime())
}

func (d *DirBackend) EnsureDir(ctx context.Context, area Area, prefix string) error {
	root, k, err := d.resolve(area, prefix)
	if err != nil {
		return err
	}
	_, err = MkdirAllNoFollow(root, k)
	return err
}

// Checksum calculates the sha256 of the file. For a symlink it's the
// hash of the target string (the target is never read).
func (d *DirBackend) Checksum(ctx context.Context, area Area, key string) (string, error) {
	if li, err := d.statSymlink(area, key); err != nil || li != nil {
		if li != nil {
			return li.SHA256, nil
		}
		return "", err
	}
	return readCloserChecksum(ctx, d, area, key)
}

func (d *DirBackend) PresignGet(ctx context.Context, area Area, key string, ttl time.Duration) (string, error) {
	return "", nil
}
