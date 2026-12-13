//go:build !unix

/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"fmt"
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
		return nil, fmt.Errorf("%s is a symlink", p)
	}
	return os.Open(p)
}
