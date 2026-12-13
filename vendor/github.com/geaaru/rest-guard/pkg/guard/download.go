/*
Copyright © 2024-2026 Macaroni OS Linux
See AUTHORS and LICENSE for the license details and contributors.
*/
package guard

import (
	"crypto/md5"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"hash"
	"io"
	"os"

	"github.com/geaaru/rest-guard/pkg/specs"

	"golang.org/x/crypto/blake2b"
)

type ArtefactWriter struct {
	fd     *os.File
	path   string
	hashes map[string]hash.Hash

	count int64
}

// newHash returns the hash implementation of the algorithm.
func newHash(algo string) (hash.Hash, error) {
	switch algo {
	case specs.HashMd5:
		return md5.New(), nil
	case specs.HashSha256:
		return sha256.New(), nil
	case specs.HashSha512:
		return sha512.New(), nil
	case specs.HashBlake2b:
		return blake2b.New512([]byte{})
	default:
		return nil, fmt.Errorf("unsupported hash algorithm %s", algo)
	}
}

func newHashes(algos []string) (map[string]hash.Hash, error) {
	ans := make(map[string]hash.Hash, len(algos))
	for _, algo := range algos {
		h, err := newHash(algo)
		if err != nil {
			return nil, err
		}
		ans[algo] = h
	}
	return ans, nil
}

// NewArtefactWriter creates the writer with the default hash
// algorithms (md5, sha512, blake2b).
func NewArtefactWriter(file string) (*ArtefactWriter, error) {
	return NewArtefactWriterWithHashes(file, specs.DefaultDownloadHashes())
}

// NewArtefactWriterWithHashes creates the writer that calculates
// the hashes of the algorithms in input.
func NewArtefactWriterWithHashes(file string, algos []string) (*ArtefactWriter, error) {
	hashes, err := newHashes(algos)
	if err != nil {
		return nil, err
	}

	fd, err := os.Create(file)
	if err != nil {
		return nil, fmt.Errorf("error on create file %s: %s",
			file, err.Error())
	}

	return &ArtefactWriter{
		fd:     fd,
		path:   file,
		hashes: hashes,

		count: 0,
	}, nil
}

func (a *ArtefactWriter) Write(p []byte) (int, error) {
	// Write incoming bytes to file
	n, err := a.fd.Write(p)
	if err != nil {
		return n, err
	}

	// Increment byte counter
	a.count += int64(len(p))

	// Update hashes
	for _, h := range a.hashes {
		_, err = h.Write(p)
		if err != nil {
			return n, err
		}
	}

	return n, nil
}

func (a *ArtefactWriter) Close() error {
	return a.fd.Close()
}

// Sum returns the hex sum of the algorithm or an empty
// string if the algorithm is not calculated.
func (a *ArtefactWriter) Sum(algo string) string {
	h, ok := a.hashes[algo]
	if !ok {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Checksums returns the hex sum of all calculated algorithms.
func (a *ArtefactWriter) Checksums() map[string]string {
	ans := make(map[string]string, len(a.hashes))
	for algo := range a.hashes {
		ans[algo] = a.Sum(algo)
	}
	return ans
}

func (a *ArtefactWriter) MD5() string     { return a.Sum(specs.HashMd5) }
func (a *ArtefactWriter) Sha256() string  { return a.Sum(specs.HashSha256) }
func (a *ArtefactWriter) Sha512() string  { return a.Sum(specs.HashSha512) }
func (a *ArtefactWriter) Blake2b() string { return a.Sum(specs.HashBlake2b) }

func (a *ArtefactWriter) GetPath() string { return a.path }
func (a *ArtefactWriter) GetCount() int64 { return a.count }

// DoDownload downloads the artefact calculating the default hashes.
func (g *RestGuard) DoDownload(t *specs.RestTicket, artefactPath string) (*specs.RestArtefact, error) {
	return g.DoDownloadWithOpts(t, artefactPath, specs.NewDownloadOpts())
}

// DoDownloadWithOpts downloads the artefact calculating the hashes
// defined in the options and writing the received bytes also to the
// writer returned by the WriterCb callback (if defined).
func (g *RestGuard) DoDownloadWithOpts(t *specs.RestTicket, artefactPath string,
	opts *specs.DownloadOpts) (*specs.RestArtefact, error) {

	if opts == nil {
		opts = specs.NewDownloadOpts()
	}

	algos := opts.Hashes
	if len(algos) == 0 {
		algos = specs.DefaultDownloadHashes()
	}

	artefactWriter, err := NewArtefactWriterWithHashes(artefactPath, algos)
	if err != nil {
		return nil, err
	}
	defer artefactWriter.Close()

	err = g.doClient(g.Client, t)
	if err != nil {
		defer os.Remove(artefactPath)
		return nil, err
	}

	if t.Response == nil {
		defer os.Remove(artefactPath)
		return nil, fmt.Errorf("invalid response received")
	}

	if t.Response.StatusCode != 200 {
		defer os.Remove(artefactPath)
		return nil, fmt.Errorf("received response code %d", t.Response.StatusCode)
	}

	var writer io.Writer = artefactWriter
	if opts.WriterCb != nil {
		extraWriter, err := opts.WriterCb(t)
		if err != nil {
			defer os.Remove(artefactPath)
			return nil, err
		}
		if extraWriter != nil {
			writer = io.MultiWriter(artefactWriter, extraWriter)
		}
	}

	// Read response and write file
	_, err = io.Copy(writer, t.Response.Body)
	if err != nil {
		defer os.Remove(artefactPath)
		return nil, fmt.Errorf("error on writing file %s: %s",
			artefactPath, err.Error())
	}

	ans := &specs.RestArtefact{
		Path:      artefactPath,
		Size:      artefactWriter.GetCount(),
		Md5:       artefactWriter.MD5(),
		Sha512:    artefactWriter.Sha512(),
		Blake2b:   artefactWriter.Blake2b(),
		Checksums: artefactWriter.Checksums(),
	}

	return ans, nil
}
