/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/MottainaiCI/mottainai-server/pkg/blobstore"
)

// ErrUploadSymlink is returned when the file to upload is a symlink.
// Symlinks are never followed on upload.
var ErrUploadSymlink = errors.New("symlinks are not uploaded")

// openRegularNoFollow opens a regular file without following symlinks.
func openRegularNoFollow(p string) (*os.File, fs.FileInfo, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("%w: %s", ErrUploadSymlink, p)
	}
	f, err := openNoFollow(p)
	if err != nil {
		return nil, nil, err
	}
	fi, err = f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, fmt.Errorf("%s is not a regular file", p)
	}
	return f, fi, nil
}

// uploadErrorDetail returns the server message of a failed upload.
func uploadErrorDetail(body []byte) string {
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		return ""
	}
	if len(msg) > 512 {
		msg = msg[:512] + "..."
	}
	return " (" + msg + ")"
}

// UploadFunc uploads the local file fullpath on the remote directory
// relativepath (e.g. Fetcher.UploadNamespaceFile).
type UploadFunc func(fullpath, relativepath string) error

// UploadLinkFunc uploads a symlink: remote directory, name and target.
type UploadLinkFunc func(relativepath, name, target string) error

type UploadTreeOptions struct {
	// Excludes are matched against the path relative to the source
	// directory (slash separated, e.g. "sub/file.txt"). A matched
	// directory is skipped with all its content.
	Excludes []*regexp.Regexp
	// DryRun prints the files without uploading them.
	DryRun bool
	// Output receives the progress messages. Nil to disable them.
	Output io.Writer
}

func NewUploadTreeOptions() *UploadTreeOptions {
	return &UploadTreeOptions{Excludes: []*regexp.Regexp{}}
}

func (o *UploadTreeOptions) AddExclude(expr string) error {
	r, err := regexp.Compile(expr)
	if err != nil {
		return fmt.Errorf("invalid exclude regex %s: %w", expr, err)
	}
	o.Excludes = append(o.Excludes, r)
	return nil
}

func (o *UploadTreeOptions) excluded(rel string) bool {
	for _, r := range o.Excludes {
		if r.MatchString(rel) {
			return true
		}
	}
	return false
}

// UploadTreeFile is a local file to upload.
type UploadTreeFile struct {
	// Source is the local path of the file.
	Source string
	// Path is the remote directory.
	Path string
	// Name is the remote file name.
	Name string
	Size int64
	// Target of the symlink (the link is uploaded, never its target).
	Symlink string
}

func (f *UploadTreeFile) Remote() string {
	return path.Join(f.Path, f.Name)
}

// UploadTreeEntry is a skipped or failed path.
type UploadTreeEntry struct {
	Source string
	Reason string
}

type UploadTreeReport struct {
	Uploaded []UploadTreeFile
	Failed   []UploadTreeEntry
	Skipped  []UploadTreeEntry
	Bytes    int64
	DryRun   bool
}

func (r *UploadTreeReport) HasErrors() bool { return len(r.Failed) > 0 }

func (r *UploadTreeReport) Summary() string {
	verb := "uploaded"
	if r.DryRun {
		verb = "to upload (dry-run)"
	}
	return fmt.Sprintf("%d files %s (%d bytes), %d skipped, %d failed",
		len(r.Uploaded), verb, r.Bytes, len(r.Skipped), len(r.Failed))
}

// UploadTree uploads a file or a whole directory (recursively) under a
// remote target path preserving the relative paths.
//
// Symlinks are never followed: a symlink as source is refused, the
// symlinks found inside a directory are uploaded as links when their
// target is relative and stays inside the directory (UploadLink),
// otherwise they are skipped with a warning.
type UploadTree struct {
	Source  string
	Target  string
	Options *UploadTreeOptions
	// UploadLink uploads the symlinks (nil: the symlinks are skipped).
	UploadLink UploadLinkFunc

	Files   []UploadTreeFile
	Skipped []UploadTreeEntry
	// Failed contains the paths that couldn't be read on scan.
	Failed []UploadTreeEntry
}

func NewUploadTree(source, target string, opts *UploadTreeOptions) *UploadTree {
	if opts == nil {
		opts = NewUploadTreeOptions()
	}
	return &UploadTree{
		Source:  source,
		Target:  CleanRemotePath(target),
		Options: opts,
		Files:   []UploadTreeFile{},
		Skipped: []UploadTreeEntry{},
		Failed:  []UploadTreeEntry{},
	}
}

// CleanRemotePath returns the remote path with a leading slash.
func CleanRemotePath(p string) string {
	return path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))
}

func (t *UploadTree) printf(format string, args ...interface{}) {
	if t.Options.Output != nil {
		fmt.Fprintf(t.Options.Output, format, args...)
	}
}

func (t *UploadTree) skip(source, reason string) {
	t.printf("WARNING: skipping %s: %s\n", source, reason)
	t.Skipped = append(t.Skipped, UploadTreeEntry{Source: source, Reason: reason})
}

// Scan collects the files to upload.
func (t *UploadTree) Scan() error {
	fi, err := os.Lstat(t.Source)
	if err != nil {
		return err
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%w: refusing to upload %s", ErrUploadSymlink, t.Source)
	case fi.Mode().IsRegular():
		t.Files = append(t.Files, UploadTreeFile{
			Source: t.Source,
			Path:   t.Target,
			Name:   filepath.Base(t.Source),
			Size:   fi.Size(),
		})
		return nil
	case fi.IsDir():
		return filepath.WalkDir(t.Source, t.visit)
	}
	return fmt.Errorf("%s is not a regular file or a directory", t.Source)
}

// visit is called by WalkDir that doesn't follow symlinks.
func (t *UploadTree) visit(p string, e fs.DirEntry, err error) error {
	if err != nil {
		if p == t.Source {
			return err
		}
		t.printf("ERROR: %s: %s\n", p, err.Error())
		t.Failed = append(t.Failed, UploadTreeEntry{Source: p, Reason: err.Error()})
		return nil
	}
	if p == t.Source {
		return nil
	}

	rel, err := filepath.Rel(t.Source, p)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)

	if t.Options.excluded(rel) {
		t.Skipped = append(t.Skipped, UploadTreeEntry{Source: p, Reason: "excluded"})
		if e.IsDir() {
			return filepath.SkipDir
		}
		return nil
	}

	switch {
	case e.Type()&fs.ModeSymlink != 0:
		target, err := os.Readlink(p)
		if err != nil {
			t.Failed = append(t.Failed, UploadTreeEntry{Source: p, Reason: err.Error()})
			return nil
		}
		if err := blobstore.ValidateSymlink("src", "src/"+rel, target); err != nil {
			t.skip(p, "symlink not uploaded: "+err.Error())
			return nil
		}
		t.Files = append(t.Files, UploadTreeFile{
			Source:  p,
			Path:    path.Join(t.Target, path.Dir(rel)),
			Name:    path.Base(rel),
			Symlink: target,
		})
	case e.IsDir():
	case e.Type().IsRegular():
		info, err := e.Info()
		if err != nil {
			t.Failed = append(t.Failed, UploadTreeEntry{Source: p, Reason: err.Error()})
			return nil
		}
		t.Files = append(t.Files, UploadTreeFile{
			Source: p,
			Path:   path.Join(t.Target, path.Dir(rel)),
			Name:   path.Base(rel),
			Size:   info.Size(),
		})
	default:
		t.skip(p, "not a regular file")
	}
	return nil
}

// Run uploads the scanned files with the upload function.
// It continues on error: check the report.
func (t *UploadTree) Run(upload UploadFunc) *UploadTreeReport {
	report := &UploadTreeReport{
		Uploaded: []UploadTreeFile{},
		Failed:   append([]UploadTreeEntry{}, t.Failed...),
		Skipped:  append([]UploadTreeEntry{}, t.Skipped...),
		DryRun:   t.Options.DryRun,
	}

	total := len(t.Files)
	for i, f := range t.Files {
		if f.Symlink != "" {
			if t.UploadLink == nil {
				t.skip(f.Source, "symlinks not supported by the target")
				report.Skipped = append(report.Skipped, UploadTreeEntry{Source: f.Source, Reason: "symlink"})
				continue
			}
			if t.Options.DryRun {
				t.printf("[%d/%d] [dry-run] link %s -> %s\n", i+1, total, f.Remote(), f.Symlink)
			} else if err := t.UploadLink(f.Path, f.Name, f.Symlink); err != nil {
				t.printf("[%d/%d] link %s FAILED: %s\n", i+1, total, f.Remote(), err.Error())
				report.Failed = append(report.Failed, UploadTreeEntry{Source: f.Source, Reason: err.Error()})
				continue
			} else {
				t.printf("[%d/%d] link %s -> %s OK\n", i+1, total, f.Remote(), f.Symlink)
			}
			report.Uploaded = append(report.Uploaded, f)
			continue
		}
		if t.Options.DryRun {
			t.printf("[%d/%d] [dry-run] %s -> %s (%d bytes)\n", i+1, total,
				f.Source, f.Remote(), f.Size)
		} else {
			t.printf("[%d/%d] Uploading %s -> %s (%d bytes)... ", i+1, total,
				f.Source, f.Remote(), f.Size)
			if err := upload(f.Source, f.Path); err != nil {
				t.printf("FAILED: %s\n", err.Error())
				report.Failed = append(report.Failed,
					UploadTreeEntry{Source: f.Source, Reason: err.Error()})
				continue
			}
			t.printf("OK\n")
		}
		report.Uploaded = append(report.Uploaded, f)
		report.Bytes += f.Size
	}
	return report
}
