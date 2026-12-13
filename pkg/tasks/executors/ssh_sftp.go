/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	"github.com/pkg/sftp"
)

// sftpPerms forces the permissions of the files copied on the remote
// (used for the secret files).
type sftpPerms struct {
	Dir  os.FileMode
	File os.FileMode
}

type reporter interface {
	Report(...interface{})
}

// remoteFS is the file transfer API of the ssh-compose executor.
type remoteFS interface {
	RecursiveMkdir(dir string, mode *os.FileMode, uid int, gid int, ensurePerms bool) error
	RecursivePushFile(nodeName, source, target string, ensurePerms bool) error
	RecursivePullFile(nodeName, sourcePath, targetPath string, localAsTarget, ensurePerms bool) error
	GetSftpClient() *sftp.Client
}

// sshPushDir copies the content of the local directory src in the remote
// directory dst (created if missing). The tree is walked here without
// following the symlinks (lstat) and every entry is transferred with
// the push API of ssh-compose: directories, regular files and symlinks
// (as links, the content of the target is never read). With perms the
// modes of directories and files are forced (secret files).
func sshPushDir(ex remoteFS, node, src, dst string, perms *sftpPerms, r reporter) error {
	c := ex.GetSftpClient()
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := dst
		if rel != "." {
			target = path.Join(dst, filepath.ToSlash(rel))
		}
		info, err := d.Info()
		if err != nil {
			return err
		}

		switch {
		case d.IsDir():
			mode := info.Mode().Perm()
			if perms != nil {
				mode = perms.Dir
			}
			if err := ex.RecursiveMkdir(target, &mode, 0, 0, false); err != nil {
				return fmt.Errorf("mkdir %s: %w", target, err)
			}
			if err := c.Chmod(target, mode); err != nil {
				return fmt.Errorf("chmod %s: %w", target, err)
			}

		case info.Mode()&os.ModeSymlink != 0:
			// A link replaces the existing remote entry.
			c.Remove(target)
			if err := ex.RecursivePushFile(node, p, target, false); err != nil {
				return fmt.Errorf("symlink %s: %w", target, err)
			}

		case info.Mode().IsRegular():
			mode := info.Mode().Perm()
			if perms != nil {
				mode = perms.File
			}
			if err := ex.RecursivePushFile(node, p, target, false); err != nil {
				return fmt.Errorf("push %s: %w", target, err)
			}
			if err := c.Chmod(target, mode); err != nil {
				return fmt.Errorf("chmod %s: %w", target, err)
			}

		default:
			if r != nil {
				r.Report("Warn: skipping " + p + ": not a regular file")
			}
		}
		return nil
	})
}

// sshPullDir copies the content of the remote directory src in the local
// directory dst. The remote tree is walked without following the
// symlinks (lstat): the regular files are transferred with the pull API
// of ssh-compose, the symlinks are recreated as links only when their
// target is relative and stays inside src (the content of the target is
// never read), the other files are skipped. A missing src isn't an
// error.
func sshPullDir(ex remoteFS, node, src, dst string, r reporter) error {
	c := ex.GetSftpClient()
	src = path.Clean(src)
	if _, err := c.Lstat(src); err != nil {
		if os.IsNotExist(err) {
			if r != nil {
				r.Report("Warn: directory " + src + " not found on the remote")
			}
			return nil
		}
		return err
	}
	dst = filepath.Clean(dst)

	w := c.Walk(src)
	for w.Step() {
		if err := w.Err(); err != nil {
			return err
		}
		p := path.Clean(w.Path())
		rel := strings.TrimPrefix(strings.TrimPrefix(p, src), "/")
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if target != dst && !strings.HasPrefix(target, dst+string(filepath.Separator)) {
			return fmt.Errorf("invalid remote path %s", p)
		}
		info := w.Stat()

		switch {
		case info.IsDir():
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case info.Mode()&os.ModeSymlink != 0:
			link, err := c.ReadLink(p)
			if err != nil {
				return err
			}
			if err := blobstore.ValidateSymlink("src", "src/"+rel, link); err != nil {
				if r != nil {
					r.Report("Warn: skipping symlink " + p + ": " + err.Error())
				}
				continue
			}
			os.Remove(target)
			if err := os.Symlink(link, target); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := ex.RecursivePullFile(node, p, target, true, false); err != nil {
				return fmt.Errorf("pull %s: %w", p, err)
			}
		default:
			if r != nil {
				r.Report("Warn: skipping " + p + ": not a regular file")
			}
		}
	}
	return nil
}
