//go:build !unix

/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"io/fs"
	"os"
)

// openNoFollow on platforms without O_NOFOLLOW: best effort check.
func openNoFollow(p string) (*os.File, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil, ErrSymlink
	}
	return os.Open(p)
}

// OpenFileNoFollow opens the file p with the flags refusing a symlink
// on the last component (best effort without O_NOFOLLOW).
func OpenFileNoFollow(p string, flag int, perm os.FileMode) (*os.File, error) {
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return nil, ErrSymlink
	}
	return os.OpenFile(p, flag, perm)
}
