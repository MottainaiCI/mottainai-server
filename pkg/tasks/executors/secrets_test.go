/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	fakes "github.com/MottainaiCI/mottainai-server/tests/fakes"
)

// secretsClient adds the secrets delivery to the fake client.
type secretsClient struct {
	*fakes.FakeHttpClient
	values []storagecrypt.SecretValue
	err    error
	calls  int
}

func (c *secretsClient) TaskSecrets(id string, k *storagecrypt.Key) ([]storagecrypt.SecretValue, []string, error) {
	c.calls++
	if c.err != nil {
		return nil, nil, c.err
	}
	ans := make([]storagecrypt.SecretValue, len(c.values))
	for i, v := range c.values {
		ans[i] = v
		ans[i].Value = append([]byte(nil), v.Value...)
	}
	return ans, []string{"a warning"}, nil
}

func newSecretsExecutor(t *testing.T, sc *secretsClient) *TaskExecutor {
	config := setting.NewConfig(nil)
	config.Unmarshal()
	ctx := NewExecutorContext()
	ctx.DocID = "task1"
	ctx.StandardOutput = false
	sc.FakeHttpClient = &fakes.FakeHttpClient{}
	secret, _ := storagecrypt.GenerateKey(storagecrypt.SessionKeyLength)
	sc.FakeHttpClient.TaskStorageKeyCalls(func(string) (*storagecrypt.Key, error) {
		return agentKey(secret)
	})
	return &TaskExecutor{Context: ctx, Config: config, MottainaiClient: sc}
}

func TestPrepareSecrets(t *testing.T) {
	tmp := t.TempDir()
	if !isTmpfs(tmp) {
		// Use a tmpfs of the host when available.
		old := tmpfsCandidates
		defer func() { tmpfsCandidates = old }()
		found := false
		for _, d := range old() {
			if isTmpfs(d) {
				found = true
			}
		}
		if !found {
			t.Skip("no tmpfs available")
		}
	}

	sc := &secretsClient{values: []storagecrypt.SecretValue{
		{Name: "tok", Env: "API_TOKEN", Value: []byte("s3cr3t-token")},
		{Name: "key", File: "ssh/id", Value: []byte("private-key-data")},
		{Name: "git", GitAuth: true, Value: []byte("auth:u:p4ssw0rd")},
	}}
	e := newSecretsExecutor(t, sc)
	task := &tasks.Task{ID: "task1", PrivKey: "git", Secrets: []tasks.SecretRef{
		{Name: "tok", Env: "API_TOKEN"}, {Name: "key", File: "ssh/id"},
	}}
	if err := e.PrepareSecrets(task); err != nil {
		t.Fatal(err)
	}
	if sc.TaskStorageKeyCallCount() != 1 || sc.calls != 1 || e.Context.SessionKey == nil {
		t.Fatal("handshake/secrets not requested")
	}
	if string(e.gitAuthSecret()) != "auth:u:p4ssw0rd" {
		t.Fatal("git credentials not delivered")
	}

	// File on tmpfs with 0600.
	dir := e.Context.SecretsDir
	if dir == "" || !isTmpfs(dir) {
		t.Fatalf("secrets dir not on tmpfs: %q", dir)
	}
	p := filepath.Join(dir, "ssh", "id")
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("unexpected secret file: %v %v", st, err)
	}
	if b, _ := os.ReadFile(p); string(b) != "private-key-data" {
		t.Fatal("unexpected secret file content")
	}

	// Env injection.
	i := NewInstructionFromTask(tasks.Task{Environment: []string{"A=1"}})
	e.InjectSecretsEnv(i)
	env := i.EnvironmentMap()
	if env["API_TOKEN"] != "s3cr3t-token" || env[SecretsDirEnv] != tasks.SecretsContainerDir || env["A"] != "1" {
		t.Fatalf("unexpected env %v", env)
	}
	if !e.IsSecretEnv("API_TOKEN") || e.IsSecretEnv("A") {
		t.Fatal("unexpected secret env check")
	}

	// Masking of the output sent to the server.
	if got := e.MaskOutput("token s3cr3t-token pass auth:u:p4ssw0rd"); strings.Contains(got, "s3cr3t") ||
		strings.Contains(got, "p4ssw0rd") {
		t.Fatalf("values not masked: %s", got)
	}
	// Clean: files removed, values wiped.
	values := e.Context.Secrets
	key := e.Context.SessionKey
	e.Clean()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("secrets dir not removed")
	}
	for _, v := range values {
		if v.Value != nil {
			t.Fatal("value not wiped")
		}
	}
	if e.Context.Secrets != nil || e.Context.Masker != nil || e.Context.SessionKey != nil || key.Ticket() != "" {
		t.Fatal("secrets not cleared")
	}
	if e.MaskOutput("s3cr3t-token") != "s3cr3t-token" {
		t.Fatal("masker must be removed")
	}
}

func TestPrepareSecretsErrors(t *testing.T) {
	// Declared secrets: the handshake is mandatory.
	sc := &secretsClient{}
	e := newSecretsExecutor(t, sc)
	sc.FakeHttpClient.TaskStorageKeyReturns(nil, errors.New("refused"))
	sc.FakeHttpClient.TaskStorageKeyCalls(nil)
	task := &tasks.Task{ID: "task1", Secrets: []tasks.SecretRef{{Name: "tok", Env: "TOK"}}}
	if err := e.PrepareSecrets(task); err == nil {
		t.Fatal("expected error without handshake")
	}

	// Credentials in clear in privkey are refused.
	task = &tasks.Task{ID: "task1", PrivKey: "auth:u:p"}
	if err := e.PrepareSecrets(task); err == nil {
		t.Fatal("expected error for credentials in clear")
	}

	// Secret not delivered by the server.
	sc = &secretsClient{values: []storagecrypt.SecretValue{}}
	e = newSecretsExecutor(t, sc)
	task = &tasks.Task{ID: "task1", Secrets: []tasks.SecretRef{{Name: "tok", Env: "TOK"}}}
	if err := e.PrepareSecrets(task); err == nil {
		t.Fatal("expected error for missing secret")
	}
	e.Clean()

	// Server error.
	sc = &secretsClient{err: errors.New("not granted")}
	e = newSecretsExecutor(t, sc)
	if err := e.PrepareSecrets(task); err == nil || !strings.Contains(err.Error(), "not granted") {
		t.Fatalf("expected server error: %v", err)
	}

	// Invalid declaration.
	task = &tasks.Task{ID: "task1", Secrets: []tasks.SecretRef{{Name: "x", File: "../x"}}}
	if err := e.PrepareSecrets(task); err == nil {
		t.Fatal("expected validation error")
	}
	e.Clean()
}

func TestWriteSecretFilesRejectsEscape(t *testing.T) {
	dir := t.TempDir()
	err := writeSecretFiles(dir, []storagecrypt.SecretValue{{Name: "x", File: "../escape", Value: []byte("v")}})
	if err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape")); !os.IsNotExist(err) {
		t.Fatal("file written outside the secrets dir")
	}
}
