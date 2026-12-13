/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"io"
)

// Transfer operations reported to the progress trackers.
const (
	ProgressUpload   = "upload"
	ProgressDownload = "download"
)

// Progress tracks a single transfer (file or tar stream).
type Progress interface {
	// Add reports n bytes transferred.
	Add(n int64)
	// Done ends the transfer (err nil on success).
	Done(err error)
}

// ProgressFactory creates the tracker of a transfer: op is upload or
// download, name the file (or the directory of a tar stream) and total
// the size in bytes (-1 when unknown).
type ProgressFactory func(op, name string, total int64) Progress

type noProgress struct{}

func (noProgress) Add(int64)  {}
func (noProgress) Done(error) {}

// SetProgress sets the factory of the progress trackers of the
// transfers (nil disables them). Used by the CLI.
func (f *Fetcher) SetProgress(p ProgressFactory) { f.progress = p }

// SetLogger sets the function that receives the messages of the
// transfers when the client isn't used by a task (CLI).
func (f *Fetcher) SetLogger(l func(string)) { f.logger = l }

func (f *Fetcher) startProgress(op, name string, total int64) Progress {
	if f.progress == nil {
		return noProgress{}
	}
	if p := f.progress(op, name, total); p != nil {
		return p
	}
	return noProgress{}
}

// progressReader reports the bytes read.
type progressReader struct {
	r io.Reader
	p Progress
}

func (r *progressReader) Read(b []byte) (int, error) {
	n, err := r.r.Read(b)
	if n > 0 {
		r.p.Add(int64(n))
	}
	return n, err
}

// progressReadCloser reports the bytes read of a ReadCloser.
type progressReadCloser struct {
	progressReader
	c io.Closer
}

func (r *progressReadCloser) Close() error { return r.c.Close() }
