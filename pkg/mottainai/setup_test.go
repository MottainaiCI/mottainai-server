/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	helpers_security "github.com/MottainaiCI/lxd-compose/pkg/helpers/security"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

// bootstrapStore is an in memory BootstrapStore with an atomic lock.
type bootstrapStore struct {
	mu      sync.Mutex
	users   []user.User
	locks   map[string]string
	failIns bool
}

func newBootstrapStore() *bootstrapStore {
	return &bootstrapStore{locks: map[string]string{}}
}

func (s *bootstrapStore) AllUsers() []user.User {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]user.User(nil), s.users...)
}

func (s *bootstrapStore) find(match func(u user.User) bool) (user.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if match(u) {
			return u, nil
		}
	}
	return user.User{}, errors.New("not found")
}

func (s *bootstrapStore) GetUserByName(n string) (user.User, error) {
	return s.find(func(u user.User) bool { return u.Name == n })
}

func (s *bootstrapStore) GetUserByEmail(e string) (user.User, error) {
	return s.find(func(u user.User) bool { return u.Email == e })
}

func (s *bootstrapStore) InsertAndSaltUser(u *user.User) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failIns {
		return "", errors.New("insert failed")
	}
	c := *u
	c.ID = string(rune('a' + len(s.users)))
	s.users = append(s.users, c)
	return c.ID, nil
}

func (s *bootstrapStore) AcquireBootstrapLock(name, owner string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.locks[name]; ok {
		return false, nil
	}
	s.locks[name] = owner
	return true, nil
}

func (s *bootstrapStore) ReleaseBootstrapLock(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.locks, name)
	return nil
}

func spec() *AdminSpec {
	return &AdminSpec{Name: "root", Email: "root@example.org", Password: []byte("pass")}
}

func TestBootstrapSuperAdmin(t *testing.T) {
	s := newBootstrapStore()
	// A simple user registered before the bootstrap.
	s.users = append(s.users, user.User{ID: "u", Name: "first", Email: "first@example.org"})

	id, err := BootstrapSuperAdmin(s, spec(), "i1")
	if err != nil || id == "" {
		t.Fatalf("bootstrap failed: %v", err)
	}
	u, _ := s.GetUserByName("root")
	if !u.IsAdmin() || u.IsManager() {
		t.Fatalf("the superadmin must have only the superadmin profile: %+v", u)
	}
	if s.locks[SuperAdminBootstrapLock] != "i1" {
		t.Fatal("lock not taken")
	}

	// A second run (restart or other instance) is skipped.
	if _, err := BootstrapSuperAdmin(s, spec(), "i2"); !errors.Is(err, ErrBootstrapDone) {
		t.Fatalf("expected ErrBootstrapDone, got %v", err)
	}
}

func TestSuperAdminExists(t *testing.T) {
	s := newBootstrapStore()
	s.users = append(s.users, user.User{ID: "u", Name: "first"})
	if superAdminExists(s) {
		t.Fatal("no superadmin expected")
	}
	s.users = append(s.users, user.User{ID: "a", Name: "root", Admin: "yes"})
	if !superAdminExists(s) {
		t.Fatal("superadmin expected")
	}
}

func TestBootstrapConcurrentInstances(t *testing.T) {
	s := newBootstrapStore()
	var wg sync.WaitGroup
	created := make(chan string, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sp := spec()
			id, err := BootstrapSuperAdmin(s, sp, "instance")
			if err == nil {
				created <- id
			} else if !errors.Is(err, ErrBootstrapDone) {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	close(created)
	if n := len(created); n != 1 {
		t.Fatalf("expected one superadmin, created %d", n)
	}
	if len(s.AllUsers()) != 1 {
		t.Fatalf("expected one user, got %d", len(s.AllUsers()))
	}
}

func TestBootstrapErrors(t *testing.T) {
	// The lock is released on failure: a new bootstrap is possible.
	s := newBootstrapStore()
	s.failIns = true
	if _, err := BootstrapSuperAdmin(s, spec(), "i1"); err == nil {
		t.Fatal("expected error")
	}
	if _, ok := s.locks[SuperAdminBootstrapLock]; ok {
		t.Fatal("the lock must be released on failure")
	}
	s.failIns = false

	// Name already used by a simple user: no promotion.
	s.users = append(s.users, user.User{ID: "u", Name: "root", Email: "x@example.org"})
	if _, err := BootstrapSuperAdmin(s, spec(), "i1"); err == nil {
		t.Fatal("expected error with an existing user name")
	}
	if u, _ := s.GetUserByName("root"); u.IsAdmin() {
		t.Fatal("an existing user must not be promoted")
	}
	if _, ok := s.locks[SuperAdminBootstrapLock]; ok {
		t.Fatal("the lock must be released on failure")
	}
}

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestAdminSpecFromEnv(t *testing.T) {
	dka := setting.StorageEncryptionDKA{TimeIterations: 1, MemoryUsage: 1024, KeyLength: 32, Parallelism: 1}

	sp, err := AdminSpecFromEnv(env(map[string]string{
		EnvAdminUser: "root", EnvAdminEmail: "root@example.org", EnvAdminPass: "plain",
	}), dka)
	if err != nil || string(sp.Password) != "plain" {
		t.Fatalf("plain password: %v %+v", err, sp)
	}

	// Encrypted file (lxd-compose security encrypt --secrets-file).
	key, _ := storagecrypt.GenerateKey(storagecrypt.DefaultKeyLength)
	b64 := base64.StdEncoding.EncodeToString(key)
	opts := storagecrypt.DKAOptions{TimeIterations: 1, MemoryUsage: 1024, KeyLength: 32, Parallelism: 1}
	enc, err := helpers_security.Encrypt([]byte("from-file\n"), key, opts.DKAOpts())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	passFile := filepath.Join(dir, "admin.pass")
	os.WriteFile(passFile, []byte(base64.StdEncoding.EncodeToString(enc)), 0600)
	keyFile := filepath.Join(dir, "admin.key")
	os.WriteFile(keyFile, []byte(b64+"\n"), 0600)

	base := map[string]string{EnvAdminUser: "root", EnvAdminEmail: "root@example.org", EnvAdminPassFile: passFile}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}

	for _, m := range []map[string]string{with(EnvAdminPassKey, b64), with(EnvAdminPassKeyFile, keyFile)} {
		sp, err := AdminSpecFromEnv(env(m), dka)
		if err != nil || string(sp.Password) != "from-file" {
			t.Fatalf("encrypted file: %v %+v", err, sp)
		}
		sp.Wipe()
		if sp.Password != nil {
			t.Fatal("password not wiped")
		}
	}

	other, _ := storagecrypt.GenerateKey(storagecrypt.DefaultKeyLength)
	bad := []map[string]string{
		{EnvAdminEmail: "root@example.org", EnvAdminPass: "x"},          // missing user
		{EnvAdminUser: "root", EnvAdminPass: "x"},                       // missing email
		{EnvAdminUser: "root", EnvAdminEmail: "root@example.org"},       // missing password
		with(EnvAdminPass, "x"),                                         // pass and pass file
		base,                                                            // missing key
		with(EnvAdminPassKey, base64.StdEncoding.EncodeToString(other)), // wrong key
	}
	both := with(EnvAdminPassKey, b64)
	both[EnvAdminPassKeyFile] = keyFile
	bad = append(bad, both)
	for i, m := range bad {
		if _, err := AdminSpecFromEnv(env(m), dka); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
	// DKA options different from the encryption ones.
	dka2 := dka
	dka2.TimeIterations = 2
	if _, err := AdminSpecFromEnv(env(with(EnvAdminPassKey, b64)), dka2); err == nil {
		t.Error("expected error with different DKA options")
	}
}
