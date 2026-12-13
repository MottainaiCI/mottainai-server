/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package storagecrypt encrypts the storage files downloaded by the
// agents and saved on the agent disk until the inject phase. The
// encryption follows the mechanisms of lxd-compose
// (github.com/MottainaiCI/lxd-compose/pkg/helpers/security): Argon2id
// key derivation with a random 16-byte salt per message and
// configurable DKA options, AES-256-GCM; the server master key is a
// base64 key like `lxd-compose security genkey`.
//
// # Key exchange (handshake)
//
// The key is a throw-away session key negotiated at task bootstrap,
// similar to a TLS handshake (see handshake.go), and is never stored:
//
//  1. the agent generates an ephemeral X25519 key pair and a random
//     nonce and sends public key + nonce (POST /api/tasks/:id/storage_key);
//
//  2. the server generates its own ephemeral X25519 pair and nonce,
//     computes the shared secret and derives the session key
//
//     key = HKDF-SHA256(ikm = ECDH shared secret,
//     salt = client nonce | server nonce,
//     info = "mottainai-storage-v1|" + task id)  (64 bytes)
//
//     then discards its private key and returns public key, nonce, DKA
//     options and a ticket;
//
//  3. the agent derives the same key: the key never travels on the wire.
//
// The server is stateless: the ticket is the JSON {task id, session key,
// expiry} sealed with the server master key using the lxd-compose
// helpers (Argon2id + AES-256-GCM, salt | nonce | ciphertext, base64).
// The agent sends it on every encrypted download and keeps key and
// ticket only in memory until the task ends.
//
// # Stream format (version 1)
//
// Files can be large, so they are encrypted as a stream of chunks:
//
//	header: magic "MSCS" (4) | version 0x01 (1) | chunk size uint32 BE (4) |
//	        salt (16) | base nonce (12)                          = 37 bytes
//	chunks: AES-256-GCM(dkey, nonce_i, plain_i, aad_i)  (chunk size + 16 bytes;
//	        only the last chunk can be shorter)
//
// with
//
//	dkey    = Argon2id(key, salt, time, memory, parallelism, key_length)
//	nonce_i = base nonce XOR (uint64 BE i in the last 8 bytes)
//	aad_i   = header | uint64 BE i | final flag (1 byte: 0x01 last chunk, 0x00 otherwise)
//
// The salt and the base nonce are random for every file. The last chunk
// is always present (empty only for an empty file) and is the only one
// sealed with the final flag: a stream without it is truncated. Since
// the counter and the flag are authenticated, truncation, reordering,
// tampering and a wrong key or wrong DKA options are detected on
// decrypt. The writer flushes the final chunk only on Close: on a read
// error the server must not call Close, so the agent detects the
// truncation.
//
// Small buffers can be encrypted with EncryptBytes/DecryptBytes that use
// the lxd-compose format as is (salt | nonce | ciphertext).
package storagecrypt

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	helpers_security "github.com/MottainaiCI/lxd-compose/pkg/helpers/security"
	"golang.org/x/crypto/argon2"
)

const (
	// Header returned by the server with encrypted content.
	HeaderEncryption = "X-Mottainai-Encryption"
	// Value of HeaderEncryption and scheme of the key exchange.
	Scheme = "argon2id-aes256gcm-stream-v1"

	// DefaultChunkSize is the size of the plain chunks.
	DefaultChunkSize = 64 * 1024
	// MaxChunkSize is the max chunk size accepted on decrypt.
	MaxChunkSize = 16 * 1024 * 1024

	// DefaultKeyLength is the length of the keys generated (like
	// lxd-compose genkey).
	DefaultKeyLength = 64
	// MinKeyLength is the minimal length of a key.
	MinKeyLength = 32

	SaltSize   = 16
	NonceSize  = 12
	HeaderSize = 4 + 1 + 4 + SaltSize + NonceSize

	version byte = 1
	tagSize      = 16
)

var (
	magic = []byte("MSCS")

	ErrTruncated = errors.New("storagecrypt: truncated stream")
	ErrAuth      = errors.New("storagecrypt: message authentication failed (wrong key/options or corrupted data)")
	ErrHeader    = errors.New("storagecrypt: invalid header")
)

// DKAOptions are the Argon2id options (lxd-compose DKA_Opts) as sent
// to the agent.
type DKAOptions struct {
	TimeIterations uint32 `json:"time_iterations"`
	MemoryUsage    uint32 `json:"memory_usage"`
	KeyLength      uint32 `json:"key_length"`
	Parallelism    uint8  `json:"parallelism"`
}

// DefaultDKAOptions returns the lxd-compose defaults.
func DefaultDKAOptions() DKAOptions {
	return FromDKAOpts(helpers_security.NewDKAOptsDefault())
}

func FromDKAOpts(o *helpers_security.DKA_Opts) DKAOptions {
	return DKAOptions{
		TimeIterations: o.TimeIterations,
		MemoryUsage:    o.MemoryUsage,
		KeyLength:      o.KeyLength,
		Parallelism:    o.Parallelism,
	}
}

func (o DKAOptions) DKAOpts() *helpers_security.DKA_Opts {
	return helpers_security.NewDKAOpts(o.TimeIterations, o.MemoryUsage, o.KeyLength, o.Parallelism)
}

// Validate checks the options: the derived key must be a valid AES key
// (AES-256 with the default 32).
func (o DKAOptions) Validate() error {
	switch {
	case o.TimeIterations == 0:
		return errors.New("invalid DKA options: time_iterations must be > 0")
	case o.Parallelism == 0:
		return errors.New("invalid DKA options: parallelism must be > 0")
	case o.MemoryUsage < 8*uint32(o.Parallelism):
		return errors.New("invalid DKA options: memory_usage too small")
	case o.KeyLength != 16 && o.KeyLength != 24 && o.KeyLength != 32:
		return errors.New("invalid DKA options: key_length must be 16, 24 or 32")
	}
	return nil
}

// GenerateKey returns a random key of n bytes (lxd-compose genkey).
func GenerateKey(n int) ([]byte, error) {
	if n < MinKeyLength {
		return nil, fmt.Errorf("key too short: minimal %d bytes", MinKeyLength)
	}
	k := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	return k, nil
}

// ParseKey decodes a base64 key of at least MinKeyLength bytes.
func ParseKey(b64 string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("invalid key: %w", err)
	}
	if len(k) < MinKeyLength {
		return nil, fmt.Errorf("invalid key: minimal %d bytes", MinKeyLength)
	}
	return k, nil
}

// Key is the session key of a task with the DKA options and the
// ticket (sealed by the server) sent on the encrypted downloads.
type Key struct {
	secret []byte
	opts   DKAOptions
	ticket string
}

// NewKey returns the key. The secret is copied.
func NewKey(secret []byte, opts DKAOptions) (*Key, error) {
	if len(secret) < MinKeyLength {
		return nil, fmt.Errorf("invalid key: minimal %d bytes", MinKeyLength)
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	return &Key{secret: append([]byte(nil), secret...), opts: opts}, nil
}

func (k *Key) Options() DKAOptions { return k.opts }

// Ticket returns the ticket to send on the encrypted downloads.
func (k *Key) Ticket() string { return k.ticket }

// SetTicket sets the ticket received with the handshake.
func (k *Key) SetTicket(t string) { k.ticket = t }

// Wipe zeroes the secret. The key can't be used after.
func (k *Key) Wipe() {
	if k != nil {
		wipe(k.secret)
		k.secret = nil
		k.ticket = ""
	}
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func (k *Key) aead(salt []byte) (cipher.AEAD, error) {
	if len(k.secret) == 0 {
		return nil, errors.New("storagecrypt: key wiped")
	}
	o := k.opts
	dk := argon2.IDKey(k.secret, salt, o.TimeIterations, o.MemoryUsage, o.Parallelism, o.KeyLength)
	defer wipe(dk)
	block, err := aes.NewCipher(dk)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// EncryptBytes encrypts a buffer with the lxd-compose format
// (salt | nonce | ciphertext).
func (k *Key) EncryptBytes(plain []byte) ([]byte, error) {
	return helpers_security.Encrypt(plain, k.secret, k.opts.DKAOpts())
}

// DecryptBytes decrypts a buffer encrypted with EncryptBytes (or
// lxd-compose with the same key and options).
func (k *Key) DecryptBytes(data []byte) ([]byte, error) {
	return helpers_security.Decrypt(data, k.secret, k.opts.DKAOpts())
}

func chunkNonce(base []byte, counter uint64, dst []byte) {
	copy(dst, base)
	var c [8]byte
	binary.BigEndian.PutUint64(c[:], counter)
	for i := 0; i < 8; i++ {
		dst[NonceSize-8+i] ^= c[i]
	}
}

func chunkAAD(header []byte, counter uint64, final bool) []byte {
	aad := make([]byte, 0, len(header)+9)
	aad = append(aad, header...)
	aad = binary.BigEndian.AppendUint64(aad, counter)
	if final {
		return append(aad, 1)
	}
	return append(aad, 0)
}

type writer struct {
	dst     io.Writer
	aead    cipher.AEAD
	header  []byte
	nonce   []byte
	buf     []byte
	out     []byte
	size    int
	counter uint64
	closed  bool
	err     error
}

// NewWriter returns a writer that encrypts in dst with the default
// chunk size. The header is written immediately. Close writes the final
// chunk and must be called only when all the content is written.
func (k *Key) NewWriter(dst io.Writer) (io.WriteCloser, error) {
	return k.NewWriterSize(dst, DefaultChunkSize)
}

// NewWriterSize is NewWriter with a custom chunk size.
func (k *Key) NewWriterSize(dst io.Writer, chunkSize int) (io.WriteCloser, error) {
	if chunkSize <= 0 || chunkSize > MaxChunkSize {
		return nil, fmt.Errorf("invalid chunk size %d", chunkSize)
	}
	header := make([]byte, HeaderSize)
	copy(header, magic)
	header[4] = version
	binary.BigEndian.PutUint32(header[5:9], uint32(chunkSize))
	if _, err := io.ReadFull(rand.Reader, header[9:]); err != nil {
		return nil, err
	}
	aead, err := k.aead(header[9 : 9+SaltSize])
	if err != nil {
		return nil, err
	}
	if _, err := dst.Write(header); err != nil {
		return nil, err
	}
	return &writer{
		dst:    dst,
		aead:   aead,
		header: header,
		nonce:  make([]byte, NonceSize),
		buf:    make([]byte, 0, chunkSize),
		out:    make([]byte, 0, chunkSize+tagSize),
		size:   chunkSize,
	}, nil
}

func (w *writer) flush(final bool) error {
	chunkNonce(w.header[9+SaltSize:], w.counter, w.nonce)
	w.out = w.aead.Seal(w.out[:0], w.nonce, w.buf, chunkAAD(w.header, w.counter, final))
	w.counter++
	w.buf = w.buf[:0]
	if _, err := w.dst.Write(w.out); err != nil {
		w.err = err
		return err
	}
	return nil
}

func (w *writer) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.closed {
		return 0, errors.New("storagecrypt: write on closed writer")
	}
	n := 0
	for len(p) > 0 {
		// A full chunk is flushed only when more data arrives: the
		// last chunk is written by Close with the final flag.
		if len(w.buf) == w.size {
			if err := w.flush(false); err != nil {
				return n, err
			}
		}
		c := copy(w.buf[len(w.buf):w.size], p)
		w.buf = w.buf[:len(w.buf)+c]
		p = p[c:]
		n += c
	}
	return n, nil
}

func (w *writer) Close() error {
	if w.err != nil {
		return w.err
	}
	if w.closed {
		return nil
	}
	w.closed = true
	return w.flush(true)
}

type reader struct {
	src     *bufio.Reader
	aead    cipher.AEAD
	header  []byte
	nonce   []byte
	in      []byte
	plain   []byte
	pos     int
	size    int
	counter uint64
	done    bool
	err     error
}

// NewReader reads the header from src and returns the reader of the
// plain content. Read returns ErrTruncated if the final chunk is
// missing and ErrAuth on a wrong key/options or on corrupted data.
func (k *Key) NewReader(src io.Reader) (io.Reader, error) {
	header := make([]byte, HeaderSize)
	if _, err := io.ReadFull(src, header); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, ErrTruncated
		}
		return nil, err
	}
	if !bytes.Equal(header[:4], magic) || header[4] != version {
		return nil, ErrHeader
	}
	size := int(binary.BigEndian.Uint32(header[5:9]))
	if size <= 0 || size > MaxChunkSize {
		return nil, ErrHeader
	}
	aead, err := k.aead(header[9 : 9+SaltSize])
	if err != nil {
		return nil, err
	}
	return &reader{
		src:    bufio.NewReader(src),
		aead:   aead,
		header: header,
		nonce:  make([]byte, NonceSize),
		in:     make([]byte, size+tagSize),
		size:   size,
	}, nil
}

func (r *reader) next() error {
	n, err := io.ReadFull(r.src, r.in)
	final := false
	switch err {
	case nil:
		// Full chunk: it's the last one if nothing follows.
		if _, perr := r.src.Peek(1); perr == io.EOF {
			final = true
		} else if perr != nil {
			return perr
		}
	case io.EOF:
		// No chunk after the previous one without the final flag.
		return ErrTruncated
	case io.ErrUnexpectedEOF:
		final = true
	default:
		return err
	}
	if n < tagSize {
		return ErrTruncated
	}

	chunkNonce(r.header[9+SaltSize:], r.counter, r.nonce)
	p, oerr := r.aead.Open(r.plain[:0], r.nonce, r.in[:n], chunkAAD(r.header, r.counter, final))
	if oerr != nil {
		if final {
			// Valid as intermediate chunk: the stream was cut.
			if _, e := r.aead.Open(r.plain[:0], r.nonce, r.in[:n], chunkAAD(r.header, r.counter, false)); e == nil {
				return ErrTruncated
			}
		}
		return ErrAuth
	}
	r.plain = p
	r.pos = 0
	r.counter++
	r.done = final
	return nil
}

func (r *reader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	for r.pos == len(r.plain) {
		if r.done {
			return 0, io.EOF
		}
		if err := r.next(); err != nil {
			r.err = err
			return 0, err
		}
	}
	n := copy(p, r.plain[r.pos:])
	r.pos += n
	return n, nil
}

// DecryptFile decrypts src in dst. dst is created with the mode in
// input; on error it's removed.
func (k *Key) DecryptFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	r, err := k.NewReader(in)
	if err != nil {
		return fmt.Errorf("error on decrypt %s: %w", src, err)
	}

	if err := os.MkdirAll(filepath.Dir(dst), os.ModePerm); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, r); err != nil {
		out.Close()
		os.Remove(dst)
		return fmt.Errorf("error on decrypt %s: %w", src, err)
	}
	return out.Close()
}

// DecryptTree decrypts all files of srcDir in dstDir preserving the
// relative paths. With removeSrc the encrypted files are removed.
func (k *Key) DecryptTree(srcDir, dstDir string, removeSrc bool) (int, error) {
	n := 0
	err := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := k.DecryptFile(p, filepath.Join(dstDir, rel), info.Mode().Perm()); err != nil {
			return err
		}
		n++
		if removeSrc {
			return os.Remove(p)
		}
		return nil
	})
	return n, err
}
