/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
)

// Symbolic links
//
// The symlinks of artefacts, namespaces and storages are stored as links
// (the dir backend creates a symlink, the S3 backend an empty object
// with the target in the metadata x-amz-meta-symlink) and they are never
// followed: Get/Copy never read the content of the target. The target
// must be relative and it must stay inside the root of the resource (the
// namespace, the storage or the artefacts of the task), so a link can't
// expose the files of another resource.

// MetadataSymlink is the user metadata of the S3 objects that are
// symlinks (the value is the target).
const MetadataSymlink = "Symlink"

// SymlinkChecksum returns the checksum of a symlink: the hash of its
// target (the content of the target is never read).
func SymlinkChecksum(target string) string {
	h := sha256.Sum256([]byte("symlink:" + target))
	return hex.EncodeToString(h[:])
}

// ValidateSymlink checks that the symlink key (inside the area) with
// the target stays inside the tree root (the key of the resource).
func ValidateSymlink(root, key, target string) error {
	if target == "" {
		return fmt.Errorf("empty symlink target")
	}
	if strings.HasPrefix(target, "/") || strings.Contains(target, "\\") || strings.ContainsRune(target, 0) {
		return fmt.Errorf("invalid symlink target %q: only relative targets are admitted", target)
	}
	root = strings.Trim(root, "/")
	key = strings.Trim(key, "/")
	if root == "" || !strings.HasPrefix(key+"/", root+"/") || key == root {
		return fmt.Errorf("invalid symlink %s outside of %s", key, root)
	}
	resolved := path.Clean(path.Join(path.Dir(key), target))
	if resolved != root && !strings.HasPrefix(resolved, root+"/") {
		return fmt.Errorf("the symlink target %q escapes from the resource", target)
	}
	return nil
}

// ResolveSymlink returns the key of the target of the symlink (only if
// it's inside the root).
func ResolveSymlink(root, key, target string) (string, error) {
	if err := ValidateSymlink(root, key, target); err != nil {
		return "", err
	}
	return path.Clean(path.Join(path.Dir(strings.Trim(key, "/")), target)), nil
}

// SymlinkWriter is implemented by the backends that store symlinks.
type SymlinkWriter interface {
	PutSymlink(ctx context.Context, area Area, key, target string) error
}

// Entry is a file (or a symlink) of a tree.
type Entry struct {
	// Path relative to the root of the tree, with a leading '/'.
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Symlink string `json:"symlink,omitempty"`
}

// ListEntries returns the files of the tree with their size and, for the
// symlinks, the target.
func ListEntries(ctx context.Context, store Backend, area Area, prefix string) ([]Entry, error) {
	files, err := store.List(ctx, area, prefix)
	if err != nil {
		return nil, err
	}
	ans := make([]Entry, 0, len(files))
	for _, f := range files {
		key, err := CleanKey(prefix, f)
		if err != nil {
			return nil, err
		}
		info, err := store.Stat(ctx, area, key)
		if err != nil {
			if err == ErrNotFound {
				continue
			}
			return nil, err
		}
		ans = append(ans, Entry{Path: f, Size: info.Size, Symlink: info.Symlink})
	}
	return ans, nil
}
