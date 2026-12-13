/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	// ErrSymlink is returned when a path managed by the dir backend
	// contains a symbolic link. Symlinks are never followed to avoid
	// reading or writing the content of other namespaces/storages.
	ErrSymlink = errors.New("symbolic links are not allowed")
	// ErrIsDir is returned when a file is written over a directory.
	ErrIsDir = errors.New("the path is a directory")
	// ErrNotDir is returned when a parent of the path is not a directory.
	ErrNotDir = errors.New("a parent of the path is not a directory")
)

// SafeJoin joins the key to the root directory. The key is cleaned
// with CleanKey so the result is always inside the root.
func SafeJoin(root, key string) (string, string, error) {
	k, err := CleanKey(key)
	if err != nil {
		return "", "", err
	}
	p := filepath.Join(root, filepath.FromSlash(k))
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("invalid key %s", key)
	}
	return p, k, nil
}

// LstatNoFollow resolves the key under root without following symlinks.
//
// Every intermediate component under root must be an existing directory
// and not a symlink (ErrSymlink, ErrNotDir otherwise). The root itself is
// defined by the administrator and could be a symlink.
//
// It returns the absolute path and the Lstat info of the final component,
// that could be a symlink: the caller decides how to manage it. The info
// is nil if the path (or one of its parents) doesn't exist.
func LstatNoFollow(root, key string) (string, fs.FileInfo, error) {
	p, k, err := SafeJoin(root, key)
	if err != nil {
		return "", nil, err
	}

	if k == "" {
		fi, err := os.Stat(root)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return p, nil, nil
			}
			return "", nil, err
		}
		return p, fi, nil
	}

	parts := strings.Split(k, "/")
	current := root
	var fi fs.FileInfo
	for i, part := range parts {
		current = filepath.Join(current, part)
		fi, err = os.Lstat(current)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return p, nil, nil
			}
			return "", nil, err
		}
		if i == len(parts)-1 {
			break
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return "", nil, fmt.Errorf("%w: %s", ErrSymlink, path.Join(parts[:i+1]...))
		}
		if !fi.IsDir() {
			return "", nil, fmt.Errorf("%w: %s", ErrNotDir, path.Join(parts[:i+1]...))
		}
	}
	return p, fi, nil
}

// MkdirAllNoFollow creates the directory key (and its parents) under root
// refusing to traverse symlinks. The root is created if missing.
func MkdirAllNoFollow(root, key string) (string, error) {
	p, k, err := SafeJoin(root, key)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, os.ModePerm); err != nil {
		return "", err
	}
	if k == "" {
		return p, nil
	}

	parts := strings.Split(k, "/")
	current := root
	for i, part := range parts {
		current = filepath.Join(current, part)
		fi, err := os.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			if err = os.Mkdir(current, os.ModePerm); err != nil && !errors.Is(err, fs.ErrExist) {
				return "", err
			}
			// Check again: it could be created concurrently.
			fi, err = os.Lstat(current)
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %s", ErrSymlink, path.Join(parts[:i+1]...))
		}
		if !fi.IsDir() {
			return "", fmt.Errorf("%w: %s", ErrNotDir, path.Join(parts[:i+1]...))
		}
	}
	return p, nil
}

// OpenNoFollow opens a regular file for reading without following
// a symlink on the final component (O_NOFOLLOW where available).
// It returns ErrSymlink if the path is a symlink and ErrNotFound if
// it isn't a regular file.
func OpenNoFollow(p string) (*os.File, fs.FileInfo, error) {
	f, err := openNoFollow(p)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		if fi.IsDir() {
			return nil, nil, ErrIsDir
		}
		return nil, nil, ErrNotFound
	}
	return f, fi, nil
}
