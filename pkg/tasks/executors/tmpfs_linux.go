//go:build linux

/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import "syscall"

// tmpfsMagic is the TMPFS_MAGIC of statfs(2).
const tmpfsMagic = 0x01021994

// isTmpfs returns true if the directory is on a tmpfs (memory) filesystem.
func isTmpfs(dir string) bool {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return false
	}
	return int64(st.Type) == tmpfsMagic
}
