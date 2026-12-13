/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storagecrypt

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	helpers_security "github.com/MottainaiCI/lxd-compose/pkg/helpers/security"
)

// Cheap options to keep the tests fast.
var fastOpts = DKAOptions{TimeIterations: 1, MemoryUsage: 64, KeyLength: 32, Parallelism: 1}

func newTestKey(t *testing.T, opts DKAOptions) *Key {
	t.Helper()
	secret, err := GenerateKey(DefaultKeyLength)
	if err != nil {
		t.Fatal(err)
	}
	k, err := NewKey(secret, opts)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func seal(t *testing.T, k *Key, data []byte, chunk int) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := k.NewWriterSize(&buf, chunk)
	if err != nil {
		t.Fatal(err)
	}
	// Write in odd pieces to exercise the buffering.
	for len(data) > 0 {
		n := 7
		if n > len(data) {
			n = len(data)
		}
		if _, err := w.Write(data[:n]); err != nil {
			t.Fatal(err)
		}
		data = data[n:]
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func open(k *Key, data []byte) ([]byte, error) {
	r, err := k.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func TestRoundTrip(t *testing.T) {
	k := newTestKey(t, fastOpts)
	const chunk = 64
	for _, size := range []int{0, 1, chunk - 1, chunk, chunk + 1, 3 * chunk, 5*chunk + 13} {
		plain := random(size)
		enc := seal(t, k, plain, chunk)
		nChunks := size / chunk
		if size%chunk != 0 || size == 0 {
			nChunks++
		}
		if want := HeaderSize + size + nChunks*tagSize; len(enc) != want {
			t.Fatalf("size %d: encrypted len %d, want %d", size, len(enc), want)
		}
		got, err := open(k, enc)
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if !bytes.Equal(got, plain) {
			t.Fatalf("size %d: content mismatch", size)
		}
	}
}

func TestDefaultOptionsAndChunkSize(t *testing.T) {
	k := newTestKey(t, DefaultDKAOptions())
	plain := random(2*DefaultChunkSize + 100)
	var buf bytes.Buffer
	w, _ := k.NewWriter(&buf)
	w.Write(plain)
	w.Close()
	got, err := open(k, buf.Bytes())
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip with defaults failed: %v", err)
	}
}

func TestEmptyFile(t *testing.T) {
	k := newTestKey(t, fastOpts)
	enc := seal(t, k, nil, 64)
	if len(enc) != HeaderSize+tagSize {
		t.Fatalf("unexpected len %d", len(enc))
	}
	got, err := open(k, enc)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty file: %v %d", err, len(got))
	}
	// Header only: final chunk missing.
	if _, err := open(k, enc[:HeaderSize]); !errors.Is(err, ErrTruncated) {
		t.Fatalf("expected truncated, got %v", err)
	}
}

func TestWrongKey(t *testing.T) {
	k := newTestKey(t, fastOpts)
	enc := seal(t, k, random(200), 64)
	if _, err := open(newTestKey(t, fastOpts), enc); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error, got %v", err)
	}
}

func TestDKAOptionsMismatch(t *testing.T) {
	k := newTestKey(t, fastOpts)
	enc := seal(t, k, random(200), 64)
	other := fastOpts
	other.TimeIterations = 2
	k2, err := NewKey(k.secret, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open(k2, enc); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error, got %v", err)
	}
}

func TestTamperedChunk(t *testing.T) {
	k := newTestKey(t, fastOpts)
	enc := seal(t, k, random(300), 64)
	for _, pos := range []int{HeaderSize + 3, HeaderSize + 64 + tagSize + 5, len(enc) - 1} {
		bad := append([]byte(nil), enc...)
		bad[pos] ^= 0x01
		if _, err := open(k, bad); !errors.Is(err, ErrAuth) {
			t.Fatalf("pos %d: expected auth error, got %v", pos, err)
		}
	}
	// Tampered header (chunk size): authenticated as AAD.
	bad := append([]byte(nil), enc...)
	bad[8] ^= 0x01
	if _, err := open(k, bad); err == nil {
		t.Fatal("tampered header accepted")
	}
}

func TestTruncatedStream(t *testing.T) {
	k := newTestKey(t, fastOpts)
	const chunk = 64
	plain := random(4 * chunk)
	enc := seal(t, k, plain, chunk)
	// Cut on chunk boundary: the final chunk is missing.
	for i := 1; i < 4; i++ {
		cut := HeaderSize + i*(chunk+tagSize)
		if _, err := open(k, enc[:cut]); !errors.Is(err, ErrTruncated) {
			t.Fatalf("cut %d: expected truncated, got %v", i, err)
		}
	}
	// Cut inside a chunk.
	if _, err := open(k, enc[:len(enc)-5]); err == nil {
		t.Fatal("truncated stream accepted")
	}

	// Writer not closed (server read error): no final chunk.
	var buf bytes.Buffer
	w, _ := k.NewWriterSize(&buf, chunk)
	w.Write(plain[:3*chunk+10])
	if _, err := open(k, buf.Bytes()); !errors.Is(err, ErrTruncated) {
		t.Fatalf("unclosed writer: expected truncated, got %v", err)
	}
}

func TestReorderedChunks(t *testing.T) {
	k := newTestKey(t, fastOpts)
	const chunk = 64
	enc := seal(t, k, random(3*chunk+10), chunk)
	cs := chunk + tagSize
	c0 := enc[HeaderSize : HeaderSize+cs]
	c1 := enc[HeaderSize+cs : HeaderSize+2*cs]
	bad := append([]byte(nil), enc[:HeaderSize]...)
	bad = append(bad, c1...)
	bad = append(bad, c0...)
	bad = append(bad, enc[HeaderSize+2*cs:]...)
	if _, err := open(k, bad); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error, got %v", err)
	}
	// Chunk removed in the middle.
	bad = append(append([]byte(nil), enc[:HeaderSize+cs]...), enc[HeaderSize+2*cs:]...)
	if _, err := open(k, bad); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error, got %v", err)
	}
}

func TestInvalidHeader(t *testing.T) {
	k := newTestKey(t, fastOpts)
	enc := seal(t, k, random(10), 64)
	bad := append([]byte(nil), enc...)
	bad[0] = 'X'
	if _, err := open(k, bad); !errors.Is(err, ErrHeader) {
		t.Fatalf("expected header error, got %v", err)
	}
}

func TestBytesLxdComposeCompat(t *testing.T) {
	k := newTestKey(t, fastOpts)
	enc, err := k.EncryptBytes([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	// Decrypted by the lxd-compose helper with the same key/options.
	plain, err := helpers_security.Decrypt(enc, k.secret, fastOpts.DKAOpts())
	if err != nil || string(plain) != "secret" {
		t.Fatalf("lxd-compose decrypt: %v %q", err, plain)
	}
	if plain, err = k.DecryptBytes(enc); err != nil || string(plain) != "secret" {
		t.Fatalf("decrypt: %v", err)
	}
}

func TestKeyValidation(t *testing.T) {
	secret, _ := GenerateKey(DefaultKeyLength)
	k, err := NewKey(secret, fastOpts)
	if err != nil {
		t.Fatal(err)
	}
	k.SetTicket("ticket")
	k.Wipe()
	if _, err := k.NewWriter(io.Discard); err == nil || k.Ticket() != "" {
		t.Fatal("wiped key must not be usable")
	}
	if _, err := NewKey(secret[:16], fastOpts); err == nil {
		t.Fatal("short key accepted")
	}
	bad := fastOpts
	bad.KeyLength = 20
	if _, err := NewKey(secret, bad); err == nil {
		t.Fatal("invalid DKA options accepted")
	}
	if _, err := GenerateKey(16); err == nil {
		t.Fatal("short key generated")
	}
	if _, err := ParseKey(base64.StdEncoding.EncodeToString(secret)); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseKey("c2hvcnQ="); err == nil {
		t.Fatal("short key parsed")
	}
}

func TestDecryptTree(t *testing.T) {
	k := newTestKey(t, fastOpts)
	src := t.TempDir()
	dst := t.TempDir()
	files := map[string]string{"a.txt": "alpha", "sub/dir/b.bin": "beta", "empty": ""}
	for name, data := range files {
		p := filepath.Join(src, name)
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, seal(t, k, []byte(data), 4), 0640); err != nil {
			t.Fatal(err)
		}
	}
	n, err := k.DecryptTree(src, dst, true)
	if err != nil || n != len(files) {
		t.Fatalf("decrypt tree: %d %v", n, err)
	}
	for name, data := range files {
		b, err := os.ReadFile(filepath.Join(dst, name))
		if err != nil || string(b) != data {
			t.Fatalf("%s: %q %v", name, b, err)
		}
		if _, err := os.Stat(filepath.Join(src, name)); !os.IsNotExist(err) {
			t.Fatalf("%s: encrypted file not removed", name)
		}
	}
	if st, _ := os.Stat(filepath.Join(dst, "a.txt")); st.Mode().Perm() != 0640 {
		t.Fatalf("unexpected mode %v", st.Mode())
	}

	// A corrupted file fails and the partial plain file is removed.
	p := filepath.Join(src, "bad")
	enc := seal(t, k, []byte("data"), 4)
	os.WriteFile(p, enc[:len(enc)-tagSize-1], 0600)
	if _, err := k.DecryptTree(src, dst, false); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(filepath.Join(dst, "bad")); !os.IsNotExist(err) {
		t.Fatal("partial file not removed")
	}
}
