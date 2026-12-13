/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	fakes "github.com/MottainaiCI/mottainai-server/tests/fakes"
)

var testDKA = storagecrypt.DKAOptions{TimeIterations: 1, MemoryUsage: 64, KeyLength: 32, Parallelism: 1}

func newCryptExecutor(t *testing.T) (*TaskExecutor, *fakes.FakeHttpClient) {
	config := setting.NewConfig(nil)
	config.Unmarshal()

	ctx := NewExecutorContext()
	ctx.DocID = "task1"
	f := &fakes.FakeHttpClient{}
	return &TaskExecutor{Context: ctx, Config: config, MottainaiClient: f}, f
}

// serverKey simulates the handshake: the server and the agent derive
// the same session key.
func serverKey(t *testing.T) ([]byte, *storagecrypt.Key) {
	secret, _ := storagecrypt.GenerateKey(storagecrypt.SessionKeyLength)
	k, err := storagecrypt.NewKey(secret, testDKA)
	if err != nil {
		t.Fatal(err)
	}
	return secret, k
}

func agentKey(secret []byte) (*storagecrypt.Key, error) {
	k, err := storagecrypt.NewKey(secret, testDKA)
	if err == nil {
		k.SetTicket("sealed-ticket")
	}
	return k, err
}

func encryptFile(t *testing.T, k *storagecrypt.Key, path, data string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0755)
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w, err := k.NewWriter(out)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(data))
	w.Close()
}

func TestStorageEncryption(t *testing.T) {
	e, f := newCryptExecutor(t)
	secret, serverSide := serverKey(t)
	f.TaskStorageKeyCalls(func(id string) (*storagecrypt.Key, error) {
		if id != "task1" {
			t.Fatalf("unexpected task %s", id)
		}
		return agentKey(secret)
	})

	storage := filepath.Join(t.TempDir(), "storage")
	os.MkdirAll(storage, 0755)
	target, err := e.prepareStorageEncryption(storage)
	if err != nil {
		t.Fatal(err)
	}
	if target != storage+".enc" || e.Context.StorageKey == nil || f.SetStorageKeyCallCount() != 1 {
		t.Fatalf("encryption not enabled: %s", target)
	}
	key := e.Context.StorageKey
	if key.Ticket() != "sealed-ticket" || f.SetStorageKeyArgsForCall(0) != key {
		t.Fatal("ticket/key not kept")
	}

	// Simulate the server download: encrypt with the task key.
	encryptFile(t, serverSide, filepath.Join(target, "secret.txt"), "token")
	encryptFile(t, serverSide, filepath.Join(target, "sub", "big.bin"), string(bytes.Repeat([]byte("x"), 3*storagecrypt.DefaultChunkSize+7)))

	if err := e.InjectStorage(storage); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(storage, "secret.txt")); string(b) != "token" {
		t.Fatalf("unexpected content %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(storage, "sub", "big.bin")); len(b) != 3*storagecrypt.DefaultChunkSize+7 {
		t.Fatalf("unexpected size %d", len(b))
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("encrypted dir not removed")
	}
	if e.Context.StorageKey != nil || f.SetStorageKeyArgsForCall(1) != nil {
		t.Fatal("key not cleared")
	}
	// Key and ticket are wiped: no more usable.
	if _, err := key.NewWriter(&bytes.Buffer{}); err == nil || key.Ticket() != "" {
		t.Fatal("key not wiped")
	}
	// Second inject is a no-op
	if err := e.InjectStorage(storage); err != nil {
		t.Fatal(err)
	}
}

func TestStorageEncryptionTampered(t *testing.T) {
	e, f := newCryptExecutor(t)
	secret, _ := serverKey(t)
	f.TaskStorageKeyCalls(func(string) (*storagecrypt.Key, error) {
		return agentKey(secret)
	})
	storage := filepath.Join(t.TempDir(), "storage")
	target, err := e.prepareStorageEncryption(storage)
	if err != nil {
		t.Fatal(err)
	}
	// Encrypted with another key (e.g. another handshake).
	_, other := serverKey(t)
	encryptFile(t, other, filepath.Join(target, "secret.txt"), "token")
	if err := e.InjectStorage(storage); err == nil {
		t.Fatal("expected decrypt error")
	}
	if _, err := os.Stat(filepath.Join(storage, "secret.txt")); !os.IsNotExist(err) {
		t.Fatal("plain file must not exist")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) || e.Context.StorageKey != nil {
		t.Fatal("encrypted dir/key not cleared on error")
	}
}

func TestStorageEncryptionClean(t *testing.T) {
	e, f := newCryptExecutor(t)
	secret, _ := serverKey(t)
	f.TaskStorageKeyCalls(func(string) (*storagecrypt.Key, error) {
		return agentKey(secret)
	})
	storage := filepath.Join(t.TempDir(), "storage")
	e.Context.StorageDir = storage
	target, err := e.prepareStorageEncryption(storage)
	if err != nil {
		t.Fatal(err)
	}
	key := e.Context.StorageKey
	// Task ended before the inject: Clean wipes key, ticket and .enc dir.
	e.Clean()
	if e.Context.StorageKey != nil || key.Ticket() != "" || f.SetStorageKeyArgsForCall(1) != nil {
		t.Fatal("key not wiped on clean")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("encrypted dir not removed on clean")
	}
}

func TestStorageEncryptionMandatory(t *testing.T) {
	storage := t.TempDir()

	// Without the session key the download is refused: no plain fallback.
	e, f := newCryptExecutor(t)
	f.TaskStorageKeyReturns(nil, errors.New("not supported"))
	if _, err := e.prepareStorageEncryption(storage); err == nil {
		t.Fatal("expected error without the session key")
	}
	if e.Context.StorageKey != nil {
		t.Fatal("unexpected storage key")
	}
}
