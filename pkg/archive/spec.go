/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package archive

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	tfspecs "github.com/geaaru/tar-formers/pkg/specs"

	"gopkg.in/yaml.v3"
)

// MaxSpecSize is the max size of a specfile received by the server.
const MaxSpecSize = 1 << 20

// The specfiles of tar-formers (tfspecs.SpecFile, same YAML/JSON format)
// select and rename the entries of the tar streams:
//
//   - match_prefix: only the paths with one of the prefixes;
//   - ignore_files: paths to skip;
//   - ignore_regexes: regexes of the paths to skip;
//   - rename: renames of single files ({source, dest});
//   - rename_paths: renames of prefixes ({source, dest});
//   - writer.dirs / writer.files (only exports): subtrees and files of
//     the resource to send (default: the whole resource).
//
// The paths are relative to the root of the resource with a leading
// '/' (e.g. /repo/amd64/Packages). The options of the extraction on a
// filesystem (owners, permissions, xattrs, ...) are ignored by the
// server: the objects of the store have no owner.

// ExportRequest is the body of the export of a tree as tar stream
// (POST .../archive/export).
type ExportRequest struct {
	// none|gz|zstd|xz|bz2 (default: ?compression= or none).
	Compression string `json:"compression,omitempty" yaml:"compression,omitempty"`
	// Regexes of the paths to include (applied before the specfile).
	Filters []string `json:"filters,omitempty" yaml:"filters,omitempty"`
	// Specfile of tar-formers: filters, renames and writer section.
	Spec *tfspecs.SpecFile `json:"spec,omitempty" yaml:"spec,omitempty"`
}

// ParseSpec parses and checks a specfile in YAML or JSON (an empty
// input is nil).
func ParseSpec(data []byte) (*tfspecs.SpecFile, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	s := tfspecs.NewSpecFile()
	if err := yaml.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("invalid specfile: %w", err)
	}
	if err := CheckSpec(s); err != nil {
		return nil, err
	}
	return s, nil
}

// SpecString returns the specfile as JSON ("" for nil): the value of
// the forms and of the database documents.
func SpecString(s *tfspecs.SpecFile) string {
	if s == nil {
		return ""
	}
	data, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(data)
}

// CheckSpec checks the regexes and the renames of the specfile (nil is
// valid).
func CheckSpec(s *tfspecs.SpecFile) error {
	if s == nil {
		return nil
	}
	if err := s.Prepare(); err != nil {
		return fmt.Errorf("invalid specfile: %w", err)
	}
	for _, r := range append(append([]tfspecs.RenameRule{}, s.Rename...), s.RenamePath...) {
		if r.Source == "" {
			return fmt.Errorf("invalid specfile: rename with empty source")
		}
		if _, err := entryName(r.Dest); err != nil {
			return fmt.Errorf("invalid specfile: rename destination %q escapes the tree", r.Dest)
		}
	}
	return nil
}

// rules applies a specfile to the names of the entries.
type rules struct {
	spec *tfspecs.SpecFile
}

// newRules prepares a copy of the specfile (nil: no rules).
func newRules(s *tfspecs.SpecFile) (*rules, error) {
	if s == nil {
		return nil, nil
	}
	c := *s
	if err := CheckSpec(&c); err != nil {
		return nil, err
	}
	return &rules{spec: &c}, nil
}

// apply returns the new name of the entry name (relative, without the
// leading '/') or false if the entry is filtered out.
func (r *rules) apply(name string) (string, bool) {
	if r == nil {
		return name, true
	}
	p := "/" + name
	if r.spec.IsPath2Skip(p) {
		return "", false
	}
	n := r.spec.GetRename(p)
	if n == p {
		// Rules written without the leading '/'.
		if alt := r.spec.GetRename(name); alt != name {
			n = alt
		}
	}
	n, err := entryName(n)
	if err != nil || n == "" {
		return "", false
	}
	return n, true
}

// roots returns the subtrees (dirs) and the files of the resource
// selected by the writer section (nil: the whole resource).
func (r *rules) roots() (dirs []string, files []string) {
	if r == nil || r.spec.Writer == nil ||
		(len(r.spec.Writer.ArchiveDirs) == 0 && len(r.spec.Writer.ArchiveFiles) == 0) {
		return nil, nil
	}
	clean := func(p string) string {
		return strings.Trim(path.Clean("/"+p), "/")
	}
	for _, d := range r.spec.Writer.ArchiveDirs {
		dirs = append(dirs, clean(d))
	}
	for _, f := range r.spec.Writer.ArchiveFiles {
		if c := clean(f); c != "" {
			files = append(files, c)
		}
	}
	return dirs, files
}
