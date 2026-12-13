/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"bytes"
	"encoding/base64"
	"io"
	"testing"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	logrus "github.com/sirupsen/logrus"
)

func testStorageConfig(key string) *setting.StorageConfig {
	return &setting.StorageConfig{
		EncryptionKey: key,
		EncryptionDKA: setting.StorageEncryptionDKA{
			TimeIterations: 1, MemoryUsage: 64, KeyLength: 32, Parallelism: 1,
		},
	}
}

func TestStorageKeyring(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)

	master, _ := storagecrypt.GenerateKey(storagecrypt.DefaultKeyLength)
	c := testStorageConfig(base64.StdEncoding.EncodeToString(master))
	kr := newStorageKeyring(c, 0, log)
	if kr.err != nil || !bytes.Equal(kr.master, master) {
		t.Fatal(kr.err)
	}
	if kr.ttl != 6*time.Hour {
		t.Fatalf("unexpected default ttl %v", kr.ttl)
	}
	if kr := newStorageKeyring(c, 3600, log); kr.ttl != time.Hour {
		t.Fatalf("task deadline not used: %v", kr.ttl)
	}
	c.EncryptionTicketTTL = 60
	if kr := newStorageKeyring(c, 3600, log); kr.ttl != time.Minute {
		t.Fatalf("ticket ttl not used: %v", kr.ttl)
	}

	// Ticket sealed by a server instance is opened by another one with
	// the same configured key (stateless server).
	sealed, err := storagecrypt.SealTicket(kr.master, kr.dka, &storagecrypt.Ticket{
		TaskID: "task1", Key: master, Expires: time.Now().Add(kr.ttl).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	kr2 := newStorageKeyring(testStorageConfig(base64.StdEncoding.EncodeToString(master)), 0, log)
	if _, err := storagecrypt.OpenTicket(kr2.master, kr2.dka, sealed, "task1", time.Now()); err != nil {
		t.Fatal(err)
	}

	// Generated master key when not configured.
	gen := newStorageKeyring(testStorageConfig(""), 0, log)
	if gen.err != nil || len(gen.master) != storagecrypt.DefaultKeyLength {
		t.Fatalf("generated master key: %v", gen.err)
	}
	if _, err := storagecrypt.OpenTicket(gen.master, gen.dka, sealed, "task1", time.Now()); err == nil {
		t.Fatal("ticket opened with another master key")
	}

	// Invalid configuration.
	if kr := newStorageKeyring(testStorageConfig("c2hvcnQ="), 0, log); kr.err == nil {
		t.Fatal("short master key accepted")
	}
	c = testStorageConfig("")
	c.EncryptionDKA.KeyLength = 0
	if kr := newStorageKeyring(c, 0, log); kr.err == nil {
		t.Fatal("invalid DKA options accepted")
	}
}
