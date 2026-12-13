/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package quota

import (
	"context"
	"fmt"
	"io"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
)

// Backend wraps a storage backend enforcing the quotas: with the app
// provider the writes over the limit are refused before writing, with
// the kernel providers the EDQUOT errors are reported as ErrExceeded.
type Backend struct {
	blobstore.Backend
	Quotas *Manager
}

// WrapBackend returns the backend with the quotas (the backend as is
// without quotas).
func WrapBackend(b blobstore.Backend, m *Manager) blobstore.Backend {
	if m == nil {
		return b
	}
	return &Backend{Backend: b, Quotas: m}
}

func mapError(err error) error {
	if err != nil && isEDQUOT(err) {
		return fmt.Errorf("%w: %s", ErrExceeded, err.Error())
	}
	return err
}

// countingReader refuses the content over max bytes.
type countingReader struct {
	r   io.Reader
	n   int64
	max int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.max >= 0 && c.n > c.max {
		return n, ErrExceeded
	}
	return n, err
}

func (b *Backend) Put(ctx context.Context, area blobstore.Area, key string, r io.Reader, size int64) error {
	if b.Quotas.IsApp() && len(b.Quotas.Covering(area, key)) > 0 {
		if size >= 0 {
			if err := b.Quotas.Reserve(ctx, area, key, size); err != nil {
				return err
			}
		} else {
			// Unknown size: the content is checked while reading and
			// accounted at the end.
			cr := &countingReader{r: r, max: -1}
			if err := b.Backend.Put(ctx, area, key, cr, size); err != nil {
				return mapError(err)
			}
			if err := b.Quotas.Reserve(ctx, area, key, cr.n); err != nil {
				b.Backend.Delete(ctx, area, key)
				b.Quotas.Invalidate(area, key)
				return err
			}
			return nil
		}
	}
	return mapError(b.Backend.Put(ctx, area, key, r, size))
}

func (b *Backend) Copy(ctx context.Context, srcArea blobstore.Area, srcPrefix string, dstArea blobstore.Area, dstPrefix string) error {
	if b.Quotas.IsApp() && len(b.Quotas.Covering(dstArea, dstPrefix)) > 0 {
		var size int64
		if info, err := b.Backend.Stat(ctx, srcArea, srcPrefix); err == nil {
			size = info.Size
			// A replaced file counts only the difference.
			if dst, err := b.Backend.Stat(ctx, dstArea, dstPrefix); err == nil {
				size -= dst.Size
			}
		} else if entries, err := blobstore.ListEntries(ctx, b.Backend, srcArea, srcPrefix); err == nil {
			for _, e := range entries {
				size += e.Size
			}
		}
		if err := b.Quotas.Reserve(ctx, dstArea, dstPrefix, size); err != nil {
			return err
		}
	}
	return mapError(b.Backend.Copy(ctx, srcArea, srcPrefix, dstArea, dstPrefix))
}

func (b *Backend) PutSymlink(ctx context.Context, area blobstore.Area, key, target string) error {
	return mapError(b.Backend.PutSymlink(ctx, area, key, target))
}

func (b *Backend) Delete(ctx context.Context, area blobstore.Area, prefix string) error {
	err := b.Backend.Delete(ctx, area, prefix)
	b.Quotas.Invalidate(area, prefix)
	return err
}

func (b *Backend) EnsureDir(ctx context.Context, area blobstore.Area, prefix string) error {
	return mapError(b.Backend.EnsureDir(ctx, area, prefix))
}

// Checksum must use the wrapper for the interface: delegate.
func (b *Backend) Checksum(ctx context.Context, area blobstore.Area, key string) (string, error) {
	return b.Backend.Checksum(ctx, area, key)
}
