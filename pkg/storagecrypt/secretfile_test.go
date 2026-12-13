/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storagecrypt

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	helpers_security "github.com/MottainaiCI/lxd-compose/pkg/helpers/security"
)

// fastDKA keeps the tests fast.
var fastDKA = DKAOptions{TimeIterations: 1, MemoryUsage: 1024, KeyLength: 32, Parallelism: 1}

func writeEncrypted(t *testing.T, plain, key []byte, opts DKAOptions) string {
	t.Helper()
	// Same steps of lxd-compose security encrypt --secrets-file.
	enc, err := helpers_security.Encrypt(plain, key, opts.DKAOpts())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "admin.pass")
	if err := os.WriteFile(p, []byte(base64.StdEncoding.EncodeToString(enc)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDecryptSecretFile(t *testing.T) {
	key, _ := GenerateKey(DefaultKeyLength)
	b64 := base64.StdEncoding.EncodeToString(key)
	p := writeEncrypted(t, []byte("s3cr3t!\n"), key, fastDKA)

	got, err := DecryptSecretFile(p, b64, fastDKA)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "s3cr3t!" {
		t.Fatalf("unexpected secret %q", got)
	}

	other, _ := GenerateKey(DefaultKeyLength)
	if _, err := DecryptSecretFile(p, base64.StdEncoding.EncodeToString(other), fastDKA); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error with a wrong key, got %v", err)
	}
	opts := fastDKA
	opts.TimeIterations = 2
	if _, err := DecryptSecretFile(p, b64, opts); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected auth error with other DKA options, got %v", err)
	}
	if _, err := DecryptSecretFile(p, "short", fastDKA); err == nil {
		t.Fatal("expected error with an invalid key")
	}
	if _, err := DecryptSecretFile(filepath.Join(t.TempDir(), "none"), b64, fastDKA); err == nil {
		t.Fatal("expected error with a missing file")
	}

	plain := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(plain, []byte("not encrypted"), 0600)
	if _, err := DecryptSecretFile(plain, b64, fastDKA); err == nil {
		t.Fatal("expected error with a plain file")
	}

	empty := writeEncrypted(t, []byte("\n"), key, fastDKA)
	if _, err := DecryptSecretFile(empty, b64, fastDKA); err == nil {
		t.Fatal("expected error with an empty secret")
	}
}
