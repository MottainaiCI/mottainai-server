/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package archive implements the transfer of artefacts, namespaces and
// storages as tar streams (optionally compressed).
//
// The server builds and reads the streams over the storage backend
// (dir and s3), the agents and the CLI over the local directories with
// tar-formers. In both directions the symlinks are tar symlink entries:
// the content of their target is never read, and the entries that could
// escape the destination (absolute paths, "..", symlinks or hardlinks
// with targets outside of the tree) are skipped.
package archive

import (
	"fmt"
	"io"
	"strings"

	tftools "github.com/geaaru/tar-formers/pkg/tools"

	bzip2 "github.com/dsnet/compress/bzip2"
	zstd "github.com/klauspost/compress/zstd"
	gzip "github.com/klauspost/pgzip"
	xz "github.com/ulikunitz/xz"
)

// Compression modes of the streams (tar-formers names).
const (
	None  = string(tftools.None)
	Gzip  = string(tftools.Gzip)
	Zstd  = string(tftools.Zstd)
	Xz    = string(tftools.Xz)
	Bzip2 = string(tftools.Bzip2)

	// ContentType of the streams.
	ContentType = "application/x-tar"
	// HeaderCompression is the header with the compression of the
	// stream.
	HeaderCompression = "X-Mottainai-Compression"
)

// ParseCompression normalizes a compression mode (none, gz, zstd, xz,
// bz2 and their aliases).
func ParseCompression(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "none", "tar":
		return None, nil
	}
	m := string(tftools.ParseCompressionMode(s))
	if m == None {
		return "", fmt.Errorf("invalid compression %q (none, gz, zstd, xz, bz2)", s)
	}
	return m, nil
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// NewWriter returns the writer that compresses on w. Close flushes the
// compression (it doesn't close w).
func NewWriter(w io.Writer, mode string) (io.WriteCloser, error) {
	switch mode {
	case None, "":
		return nopWriteCloser{w}, nil
	case Gzip:
		return gzip.NewWriter(w), nil
	case Zstd:
		return zstd.NewWriter(w)
	case Xz:
		return xz.NewWriter(w)
	case Bzip2:
		return bzip2.NewWriter(w, nil)
	}
	return nil, fmt.Errorf("invalid compression %q", mode)
}

// NewReader returns the reader that decompresses r.
func NewReader(r io.Reader, mode string) (io.ReadCloser, error) {
	switch mode {
	case None, "":
		return io.NopCloser(r), nil
	case Gzip:
		return gzip.NewReader(r)
	case Zstd:
		d, err := zstd.NewReader(r)
		if err != nil {
			return nil, err
		}
		return d.IOReadCloser(), nil
	case Xz:
		x, err := xz.NewReader(r)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(x), nil
	case Bzip2:
		return bzip2.NewReader(r, nil)
	}
	return nil, fmt.Errorf("invalid compression %q", mode)
}
