/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package quota implements the quotas of the directories of
// organizations and namespaces.
//
// A quota limits the bytes of a directory of an area of the storage
// backend (e.g. <namespace_path>/<org> for an organization,
// <namespace_path>/<org>/<project>/ns/<name> for a namespace). The
// quotas are enforced by a Provider:
//
//   - zfs: every directory with quota is a dataset (zfs create, zfs set
//     quota);
//   - btrfs: every directory with quota is a subvolume (btrfs subvolume
//     create, btrfs qgroup limit);
//   - xfs: project quotas (xfs_quota project/limit);
//   - app: accounting of the application (filesystem independent, also
//     for the S3 backend): the writes over the limit are refused.
//
// The kernel providers (zfs, btrfs, xfs) refuse the writes over the
// limit with EDQUOT: the backend maps it to ErrExceeded.
package quota

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
)

var (
	// ErrExceeded is returned by the writes over the quota.
	ErrExceeded = errors.New("quota exceeded")
	// ErrNotEmpty is returned when a quota requires a new dataset or
	// subvolume on a directory with data.
	ErrNotEmpty = errors.New("the directory already contains data")
)

// Kinds of the quotas.
const (
	KindOrg       = "org"
	KindNamespace = "namespace"
)

// Quota is the quota of a directory.
type Quota struct {
	ID string `json:"id"`
	// org or namespace
	Kind string `json:"kind"`
	// Id of the organization or of the namespace.
	Ref   string         `json:"ref"`
	OrgID string         `json:"organization_id"`
	Area  blobstore.Area `json:"area"`
	// Key of the directory inside the area.
	Path string `json:"path"`
	// Max bytes (0: no limit, only accounting).
	LimitBytes int64  `json:"limit_bytes"`
	Provider   string `json:"provider"`

	// Data of the providers: zfs dataset, btrfs subvolume, xfs project id.
	Dataset   string `json:"dataset,omitempty"`
	ProjectID uint32 `json:"project_id,omitempty"`
	// The provider created the dataset/subvolume of the directory.
	Prepared bool `json:"prepared,omitempty"`

	UpdatedBy   string `json:"updated_by,omitempty"`
	UpdatedTime string `json:"updated_time,omitempty"`
}

// DocID returns the id of the quota of a directory.
func DocID(area blobstore.Area, key string) string {
	h := sha256.Sum256([]byte(string(area) + "\x00" + strings.Trim(key, "/")))
	return hex.EncodeToString(h[:16])
}

// Covers returns true if the key is inside the directory of the quota.
func (q *Quota) Covers(area blobstore.Area, key string) bool {
	if area != q.Area {
		return false
	}
	key = strings.Trim(key, "/")
	p := strings.Trim(q.Path, "/")
	return key == p || strings.HasPrefix(key, p+"/")
}

// Usage is the usage of a quota.
type Usage struct {
	Quota
	UsedBytes int64 `json:"used_bytes"`
	// Bytes still available (-1 without limit).
	AvailableBytes int64  `json:"available_bytes"`
	Error          string `json:"error,omitempty"`
}

// Provider enforces the quotas on a filesystem (or in the application).
type Provider interface {
	Name() string
	// Prepare creates what the quota needs on the directory before its
	// first use (dataset, subvolume, project). The directory must not
	// contain data for the providers that create datasets or
	// subvolumes (ErrNotEmpty).
	Prepare(ctx context.Context, q *Quota, dir string) error
	// Apply sets the limit (LimitBytes 0 removes the limit).
	Apply(ctx context.Context, q *Quota, dir string) error
	// Used returns the bytes used by the directory.
	Used(ctx context.Context, q *Quota, dir string) (int64, error)
	// Release removes the quota. The data isn't removed: the datasets
	// and subvolumes are kept (they are removed with the directory by
	// the delete of the resource).
	Release(ctx context.Context, q *Quota, dir string) error
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// ParseSize parses a size: bytes or with the suffixes K, M, G, T (powers
// of 1024, optionally with "i" and "B", e.g. 10G, 512MiB).
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" || s == "0" || s == "NONE" {
		return 0, nil
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "B"), "I")
	mult := int64(1)
	switch {
	case strings.HasSuffix(s, "K"):
		mult = 1 << 10
	case strings.HasSuffix(s, "M"):
		mult = 1 << 20
	case strings.HasSuffix(s, "G"):
		mult = 1 << 30
	case strings.HasSuffix(s, "T"):
		mult = 1 << 40
	}
	if mult != 1 {
		s = s[:len(s)-1]
	}
	var n int64
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil || n < 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	return n * mult, nil
}
