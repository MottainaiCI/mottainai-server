/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package archive

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"

	tfexecutor "github.com/geaaru/tar-formers/pkg/executor"
	tfspecs "github.com/geaaru/tar-formers/pkg/specs"
)

// newTarFormers returns a tar-formers instance without log files.
func newTarFormers() *tfexecutor.TarFormers {
	cfg := tfspecs.NewConfig(nil)
	cfg.GetLogging().Level = "warning"
	return tfexecutor.NewTarFormers(cfg)
}

// WriteDir writes the content of the local directory dir as tar stream
// on w with tar-formers (the names are relative to dir). The symlinks
// are written as symlink entries (their target is never read).
// ignore are regexes of the paths to skip.
func WriteDir(w io.Writer, dir string, ignore []string) error {
	dir = filepath.Clean(dir)
	if _, err := os.Lstat(dir); err != nil {
		return err
	}
	t := newTarFormers()
	t.SetWriter(w)
	spec := tfspecs.NewSpecFile()
	spec.Writer = tfspecs.NewWriter()
	spec.Writer.ArchiveDirs = []string{dir}
	spec.IgnoreRegexes = ignore
	// Names relative to the directory: <dir>/a/b -> a/b.
	spec.RenamePath = []tfspecs.RenameRule{{Source: dir + "/", Dest: ""}}
	// The root directory itself isn't written.
	spec.IgnoreFiles = []string{dir}
	return t.RunTaskWriter(spec)
}

// safeEntry returns true when the entry stays inside the directory: the
// names with "..", the symlinks with absolute targets or with targets
// outside of the tree and the hardlinks outside of the tree are skipped.
func safeEntry(h *tar.Header) bool {
	name, err := entryName(h.Name)
	if err != nil || name == "" {
		return false
	}
	switch h.Typeflag {
	case tar.TypeSymlink:
		return blobstore.ValidateSymlink("root", path.Join("root", name), h.Linkname) == nil
	case tar.TypeLink:
		target, err := entryName(h.Linkname)
		return err == nil && target != ""
	case tar.TypeDir, tar.TypeReg, tar.TypeRegA:
		return true
	}
	// Devices and fifos are never created.
	return false
}

// ExtractToDir extracts the tar stream r in the local directory dir
// with tar-formers. Every entry is checked before the extraction: the
// entries that could escape the directory are skipped (and reported).
func ExtractToDir(r io.Reader, dir string) (*Report, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	report := &Report{Skipped: []string{}}
	t := newTarFormers()
	t.SetReader(r)
	t.SetFileHandler(func(p, dst string, h *tar.Header, content io.Reader,
		opts *tfexecutor.TarFileOperation, _ *tfexecutor.TarFormers) error {
		if !safeEntry(h) {
			if strings.Trim(h.Name, "/.") != "" {
				report.Skipped = append(report.Skipped, h.Name)
			}
			opts.Skip = true
			return nil
		}
		name, _ := entryName(h.Name)
		opts.Rename, opts.NewName = true, name
		if h.Typeflag == tar.TypeLink {
			opts.NewLinkname, _ = entryName(h.Linkname)
		}
		switch h.Typeflag {
		case tar.TypeReg, tar.TypeRegA:
			report.Files++
			report.Bytes += h.Size
		case tar.TypeSymlink:
			report.Symlinks++
		}
		return nil
	})
	spec := tfspecs.NewSpecFile()
	// The owner of the files is the user of the process.
	spec.SameOwner = false
	if err := t.RunTask(spec, dir); err != nil {
		return report, fmt.Errorf("extraction failed: %w", err)
	}
	return report, nil
}
