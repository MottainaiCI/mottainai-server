/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package archive

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"

	tfspecs "github.com/geaaru/tar-formers/pkg/specs"
)

// Report summarizes an extraction.
type Report struct {
	Files    int   `json:"files"`
	Symlinks int   `json:"symlinks"`
	Bytes    int64 `json:"bytes"`
	// Entries excluded by the specfile.
	Filtered int      `json:"filtered,omitempty"`
	Skipped  []string `json:"skipped"`
}

// Options of WriteFromStore.
type Options struct {
	// Regexes of the paths (with a leading '/') to include (empty: all).
	Filters []string
	// Specfile of tar-formers with the filters and the renames.
	Spec *tfspecs.SpecFile
}

// entryName returns the clean relative name of a tar entry ("" for the
// root, error for the names that escape the tree).
func entryName(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	for _, p := range strings.Split(name, "/") {
		if p == ".." {
			return "", fmt.Errorf("invalid entry %q", name)
		}
	}
	return strings.Trim(path.Clean("/"+name), "/"), nil
}

func compileFilters(filters []string) ([]*regexp.Regexp, error) {
	ans := []*regexp.Regexp{}
	for _, f := range filters {
		r, err := regexp.Compile(f)
		if err != nil {
			return nil, fmt.Errorf("invalid filter %q: %w", f, err)
		}
		ans = append(ans, r)
	}
	return ans, nil
}

func match(filters []*regexp.Regexp, file string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, r := range filters {
		if r.MatchString(file) {
			return true
		}
	}
	return false
}

// WriteFromStore writes the tree prefix of the area as tar stream on w
// (the names are relative to the prefix). The symlinks are symlink
// entries: their target is never read. The filters and then the
// specfile of opts select and rename the entries.
func WriteFromStore(ctx context.Context, w io.Writer, store blobstore.Backend,
	area blobstore.Area, prefix string, opts Options) error {
	re, err := compileFilters(opts.Filters)
	if err != nil {
		return err
	}
	rl, err := newRules(opts.Spec)
	if err != nil {
		return err
	}
	files, err := specFiles(ctx, store, area, prefix, rl)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	dirs := map[string]bool{}
	written := map[string]bool{}
	for _, f := range files {
		if !match(re, f) {
			continue
		}
		name, ok := rl.apply(strings.TrimPrefix(f, "/"))
		if !ok || written[name] {
			continue
		}
		key, err := blobstore.CleanKey(prefix, f)
		if err != nil {
			return err
		}
		// Stat never follows the symlinks: a link is reported with its
		// target and the content of the target is never read.
		info, err := store.Stat(ctx, area, key)
		if err != nil {
			if errors.Is(err, blobstore.ErrNotFound) {
				continue
			}
			return err
		}
		written[name] = true
		// Parent directories.
		for d := path.Dir(name); d != "." && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d + "/",
				Mode: 0755, ModTime: info.ModTime}); err != nil {
				return err
			}
		}
		if info.Symlink != "" {
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: name,
				Linkname: info.Symlink, Mode: 0777, ModTime: info.ModTime}); err != nil {
				return err
			}
			continue
		}
		r, _, err := store.Get(ctx, area, key)
		if err != nil {
			if errors.Is(err, blobstore.ErrNotFound) || errors.Is(err, blobstore.ErrSymlink) {
				continue
			}
			return err
		}
		err = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: info.Size,
			Mode: 0644, ModTime: info.ModTime})
		if err == nil {
			_, err = io.CopyN(tw, r, info.Size)
		}
		r.Close()
		if err != nil {
			return err
		}
	}
	return tw.Close()
}

// specFiles returns the files of the tree (paths relative to prefix
// with a leading '/'): the whole tree or the subtrees and the files of
// the writer section of the specfile.
func specFiles(ctx context.Context, store blobstore.Backend, area blobstore.Area,
	prefix string, rl *rules) ([]string, error) {
	dirs, files := rl.roots()
	if dirs == nil && files == nil {
		return store.List(ctx, area, prefix)
	}
	ans := []string{}
	seen := map[string]bool{}
	add := func(f string) {
		if !seen[f] {
			seen[f] = true
			ans = append(ans, f)
		}
	}
	for _, d := range dirs {
		key, err := blobstore.CleanKey(prefix, d)
		if err != nil {
			return nil, err
		}
		list, err := store.List(ctx, area, key)
		if err != nil {
			return nil, err
		}
		for _, f := range list {
			add(path.Join("/", d, f))
		}
	}
	for _, f := range files {
		add("/" + f)
	}
	sort.Strings(ans)
	return ans, nil
}

// ExtractToStore reads the tar stream r and writes its regular files
// and its symlinks under the tree root of the area. The entries that
// escape the tree are skipped (absolute names are relative to root,
// "..", symlinks/hardlinks with targets outside); the hardlinks are
// copies of the linked file. The specfile (optional) filters and
// renames the entries before the checks.
func ExtractToStore(ctx context.Context, r io.Reader, store blobstore.Backend,
	area blobstore.Area, root string, spec *tfspecs.SpecFile) (*Report, error) {
	root = strings.Trim(root, "/")
	if root == "" {
		return nil, errors.New("invalid root")
	}
	rl, err := newRules(spec)
	if err != nil {
		return nil, err
	}
	report := &Report{Skipped: []string{}}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return report, err
		}
		name, err := entryName(h.Name)
		if err != nil || name == "" {
			if err != nil {
				report.Skipped = append(report.Skipped, h.Name)
			}
			continue
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		var keep bool
		if name, keep = rl.apply(name); !keep {
			report.Filtered++
			continue
		}
		key := path.Join(root, name)

		switch h.Typeflag {
		case tar.TypeDir:
			// Directories are implicit.
		case tar.TypeReg, tar.TypeRegA:
			if err := store.Put(ctx, area, key, tr, h.Size); err != nil {
				return report, fmt.Errorf("%s: %w", name, err)
			}
			report.Files++
			report.Bytes += h.Size
		case tar.TypeSymlink:
			if err := blobstore.ValidateSymlink(root, key, h.Linkname); err != nil {
				report.Skipped = append(report.Skipped, name)
				continue
			}
			if err := store.PutSymlink(ctx, area, key, h.Linkname); err != nil {
				return report, fmt.Errorf("%s: %w", name, err)
			}
			report.Symlinks++
		case tar.TypeLink:
			// Hardlink: copy of a file of the same archive.
			target, err := entryName(h.Linkname)
			if err == nil && target != "" {
				// The target is an entry of the same archive: same rules.
				if target, keep = rl.apply(target); !keep {
					target = ""
				}
			}
			if err != nil || target == "" {
				report.Skipped = append(report.Skipped, name)
				continue
			}
			if err := store.Copy(ctx, area, path.Join(root, target), area, key); err != nil {
				return report, fmt.Errorf("%s: %w", name, err)
			}
			report.Files++
		default:
			// Devices, fifos, ...
			report.Skipped = append(report.Skipped, name)
		}
	}
	return report, nil
}
