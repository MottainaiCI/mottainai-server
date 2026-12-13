/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// HashReader returns the sha256 of the content of the reader.
func HashReader(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// readCloserChecksum reads an object and returns its sha256.
func readCloserChecksum(ctx context.Context, b Backend, area Area, key string) (string, error) {
	r, _, err := b.Get(ctx, area, key)
	if err != nil {
		return "", err
	}
	defer r.Close()
	sum, _, err := HashReader(r)
	return sum, err
}

// spool returns a seekable reader of r with its sha256 and size: when r
// isn't seekable the content is written on a temporary file (removed by
// the returned cleanup).
func spool(r io.Reader) (io.ReadSeeker, string, int64, func(), error) {
	noop := func() {}
	if rs, ok := r.(io.ReadSeeker); ok {
		start, err := rs.Seek(0, io.SeekCurrent)
		if err == nil {
			sum, n, err := HashReader(rs)
			if err != nil {
				return nil, "", 0, noop, err
			}
			if _, err := rs.Seek(start, io.SeekStart); err != nil {
				return nil, "", 0, noop, err
			}
			return rs, sum, n, noop, nil
		}
	}

	tmp, err := os.CreateTemp("", "mottainai-spool-*")
	if err != nil {
		return nil, "", 0, noop, err
	}
	cleanup := func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		cleanup()
		return nil, "", 0, noop, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, "", 0, noop, err
	}
	return tmp, hex.EncodeToString(h.Sum(nil)), n, cleanup, nil
}
