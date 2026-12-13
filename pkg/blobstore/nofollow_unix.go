//go:build unix

/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"errors"
	"os"
	"syscall"
)

func openNoFollow(p string) (*os.File, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil && errors.Is(err, syscall.ELOOP) {
		return nil, ErrSymlink
	}
	return f, err
}

// OpenFileNoFollow opens the file p with the flags without following a
// symlink on the last component (ErrSymlink).
func OpenFileNoFollow(p string, flag int, perm os.FileMode) (*os.File, error) {
	f, err := os.OpenFile(p, flag|syscall.O_NOFOLLOW, perm)
	if err != nil && errors.Is(err, syscall.ELOOP) {
		return nil, ErrSymlink
	}
	return f, err
}
