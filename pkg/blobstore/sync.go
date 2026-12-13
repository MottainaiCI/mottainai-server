/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// Location is a tree inside an area of the backend.
type Location struct {
	Area   Area
	Prefix string
}

func (l Location) String() string { return string(l.Area) + ":" + l.Prefix }

// SyncOptions defines how two trees are synchronized.
type SyncOptions struct {
	// Delete the files of the destination not present in the source
	// (mirror mode).
	Delete bool `json:"delete,omitempty" form:"delete"`
	// Calculate the changes without applying them.
	DryRun bool `json:"dry_run,omitempty" form:"dry_run"`
	// Regexes of the files (relative path with a leading '/') to
	// synchronize. Empty means all files. Filtered files are never
	// deleted from the destination.
	Filters []string `json:"filters,omitempty" form:"filters"`
}

// SyncReport describes the changes done (or to do with DryRun).
type SyncReport struct {
	Source      string   `json:"source"`
	Destination string   `json:"destination"`
	DryRun      bool     `json:"dry_run"`
	Copied      []string `json:"copied"`
	Deleted     []string `json:"deleted"`
	Unchanged   int      `json:"unchanged"`
	Skipped     int      `json:"skipped"`
}

func compileFilters(filters []string) ([]*regexp.Regexp, error) {
	ans := make([]*regexp.Regexp, 0, len(filters))
	for _, f := range filters {
		r, err := regexp.Compile(f)
		if err != nil {
			return nil, fmt.Errorf("invalid filter %q: %w", f, err)
		}
		ans = append(ans, r)
	}
	return ans, nil
}

func matchFilters(filters []*regexp.Regexp, file string) bool {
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

// Unchanged returns true if the destination object has the same content
// of the source object. The comparison is in order:
//
//  1. size: different size means changed;
//  2. sha256 of the metadata (S3 objects uploaded by Mottainai);
//  3. ETag (S3 server side copies keep the ETag);
//  4. modification time: the copies of the dir backend keep the
//     modification time of the source;
//  5. sha256 of the content.
func Unchanged(ctx context.Context, store Backend, src Location, srcInfo *ObjectInfo,
	dst Location, dstInfo *ObjectInfo) (bool, error) {
	if dstInfo == nil {
		return false, nil
	}
	if srcInfo.Size != dstInfo.Size {
		return false, nil
	}
	if srcInfo.SHA256 != "" && dstInfo.SHA256 != "" {
		return srcInfo.SHA256 == dstInfo.SHA256, nil
	}
	if srcInfo.ETag != "" && srcInfo.ETag == dstInfo.ETag {
		return true, nil
	}
	if !srcInfo.ModTime.IsZero() && srcInfo.ModTime.Equal(dstInfo.ModTime) {
		return true, nil
	}
	srcSum, err := store.Checksum(ctx, src.Area, srcInfo.Key)
	if err != nil {
		return false, err
	}
	dstSum, err := store.Checksum(ctx, dst.Area, dstInfo.Key)
	if err != nil {
		return false, err
	}
	return srcSum == dstSum, nil
}

// Sync synchronizes the tree src into the tree dst: only the new or
// changed files are copied (server side), with Delete the files not
// present in the source are removed. It's used by the sync and the
// clone of namespaces and storages and by the tag of a namespace with
// the artefacts of a task.
func Sync(ctx context.Context, store Backend, src, dst Location, opts SyncOptions) (*SyncReport, error) {
	srcPrefix := strings.Trim(src.Prefix, "/")
	dstPrefix := strings.Trim(dst.Prefix, "/")
	if srcPrefix == "" || dstPrefix == "" {
		return nil, fmt.Errorf("invalid source or destination")
	}
	if src.Area == dst.Area && (srcPrefix == dstPrefix ||
		strings.HasPrefix(dstPrefix+"/", srcPrefix+"/") ||
		strings.HasPrefix(srcPrefix+"/", dstPrefix+"/")) {
		return nil, fmt.Errorf("source and destination overlap")
	}

	filters, err := compileFilters(opts.Filters)
	if err != nil {
		return nil, err
	}

	report := &SyncReport{
		Source:      src.String(),
		Destination: dst.String(),
		DryRun:      opts.DryRun,
		Copied:      []string{},
		Deleted:     []string{},
	}

	srcFiles, err := store.List(ctx, src.Area, srcPrefix)
	if err != nil {
		return nil, fmt.Errorf("error on list %s: %w", src, err)
	}
	dstFiles, err := store.List(ctx, dst.Area, dstPrefix)
	if err != nil {
		return nil, fmt.Errorf("error on list %s: %w", dst, err)
	}
	inDst := make(map[string]bool, len(dstFiles))
	for _, f := range dstFiles {
		inDst[f] = true
	}
	inSrc := make(map[string]bool, len(srcFiles))

	if !opts.DryRun {
		if err := store.EnsureDir(ctx, dst.Area, dstPrefix); err != nil {
			return nil, err
		}
	}

	for _, f := range srcFiles {
		inSrc[f] = true
		if !matchFilters(filters, f) {
			report.Skipped++
			continue
		}

		srcKey, err := CleanKey(srcPrefix, f)
		if err != nil {
			return report, err
		}
		dstKey, err := CleanKey(dstPrefix, f)
		if err != nil {
			return report, err
		}

		srcInfo, err := store.Stat(ctx, src.Area, srcKey)
		if err != nil {
			return report, fmt.Errorf("error on stat %s: %w", srcKey, err)
		}
		var dstInfo *ObjectInfo
		if inDst[f] {
			dstInfo, err = store.Stat(ctx, dst.Area, dstKey)
			if err != nil && err != ErrNotFound {
				return report, fmt.Errorf("error on stat %s: %w", dstKey, err)
			}
		}

		same, err := Unchanged(ctx, store, src, srcInfo, dst, dstInfo)
		if err != nil {
			return report, err
		}
		if same {
			report.Unchanged++
			continue
		}

		if !opts.DryRun {
			if err := store.Copy(ctx, src.Area, srcKey, dst.Area, dstKey); err != nil {
				return report, fmt.Errorf("error on copy %s: %w", f, err)
			}
		}
		report.Copied = append(report.Copied, f)
	}

	if opts.Delete {
		for _, f := range dstFiles {
			if inSrc[f] || !matchFilters(filters, f) {
				continue
			}
			key, err := CleanKey(dstPrefix, f)
			if err != nil {
				return report, err
			}
			if !opts.DryRun {
				if err := store.Delete(ctx, dst.Area, key); err != nil {
					return report, fmt.Errorf("error on delete %s: %w", f, err)
				}
			}
			report.Deleted = append(report.Deleted, f)
		}
	}

	return report, nil
}
