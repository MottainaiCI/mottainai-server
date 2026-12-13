/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tasksapi

import (
	"bytes"
	"encoding/gob"
	"errors"
	"strings"
	"testing"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

type fakeSecretStore struct {
	secrets []secret.Secret
	acls    map[string]*acl.ResourceACL
}

func (f *fakeSecretStore) GetSecret(id string) (secret.Secret, error) {
	for _, s := range f.secrets {
		if s.ID == id {
			return s, nil
		}
	}
	return secret.Secret{}, errors.New("not found")
}

func (f *fakeSecretStore) GetSecretsByName(name string) ([]secret.Secret, error) {
	ans := []secret.Secret{}
	for _, s := range f.secrets {
		if s.Name == name {
			ans = append(ans, s)
		}
	}
	return ans, nil
}

func (f *fakeSecretStore) GetResourceACL(kind acl.Kind, id string) (*acl.ResourceACL, error) {
	if kind != acl.KindSecret {
		return nil, errors.New("unexpected kind")
	}
	return f.acls[id], nil
}

func projectACL(org, project string) *acl.ResourceACL {
	a := acl.New(acl.KindSecret, "x", org)
	a.Entries = []acl.Entry{{Subject: acl.SubjectProject, ID: project, Perm: "read"}}
	return a
}

func testStore() *fakeSecretStore {
	return &fakeSecretStore{
		secrets: []secret.Secret{
			{ID: "s1", Name: "token", Secret: "v-token-o1"},
			{ID: "s2", Name: "token", Secret: "v-token-o2"},
			{ID: "s3", Name: "noacl", Secret: "v-noacl"},
			{ID: "s4", Name: "git", Secret: "auth:u:p"},
			{ID: "s5", Name: "dup", Secret: "a"},
			{ID: "s6", Name: "dup", Secret: "b"},
			{ID: "s7", Name: "otherproject", Secret: "c"},
		},
		acls: map[string]*acl.ResourceACL{
			"s1": projectACL("o1", "p1"),
			"s2": projectACL("o2", "p9"),
			"s4": projectACL("o1", "p1"),
			"s5": projectACL("o1", "p1"),
			"s6": {OrgID: "o1", Visibility: acl.VisibilityInternal},
			"s7": projectACL("o1", "p2"),
		},
	}
}

func TestFindTaskSecret(t *testing.T) {
	st := testStore()
	s, err := findTaskSecret(st, "token", "o1", "p1")
	if err != nil || s.ID != "s1" {
		t.Fatalf("expected s1 of o1: %v %v", s, err)
	}
	// By id.
	if s, err := findTaskSecret(st, "s1", "o1", "p1"); err != nil || s.ID != "s1" {
		t.Fatalf("expected s1 by id: %v", err)
	}
	// Secret of another org with the same name.
	if _, err := findTaskSecret(st, "s2", "o1", "p1"); err == nil {
		t.Fatal("secret of another org delivered")
	}
	for _, name := range []string{"noacl", "otherproject", "missing"} {
		if _, err := findTaskSecret(st, name, "o1", "p1"); err == nil {
			t.Fatalf("secret %s must not be delivered", name)
		}
	}
	if _, err := findTaskSecret(st, "dup", "o1", "p1"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous error: %v", err)
	}
}

func TestResolveTaskSecrets(t *testing.T) {
	st := testStore()
	task := &agenttasks.Task{ID: "t1", ProjectID: "p1", PrivKey: "git",
		Secrets: []agenttasks.SecretRef{{Name: "token", Env: "TOKEN"}}}
	values, warnings, err := resolveTaskSecrets(st, task, "o1", nil)
	if err != nil || len(warnings) != 0 || len(values) != 2 {
		t.Fatalf("unexpected result %v %v %v", values, warnings, err)
	}
	if values[0].Env != "TOKEN" || string(values[0].Value) != "v-token-o1" ||
		!values[1].GitAuth || string(values[1].Value) != "auth:u:p" {
		t.Fatalf("unexpected values %+v", values)
	}

	// Undelivered declared secret: error.
	task.Secrets = append(task.Secrets, agenttasks.SecretRef{Name: "noacl", File: "f"})
	if _, _, err := resolveTaskSecrets(st, task, "o1", nil); err == nil {
		t.Fatal("expected error for secret without ACL")
	}

	// Privkey not resolvable: error (no credentials in clear).
	task = &agenttasks.Task{ID: "t1", ProjectID: "p1", PrivKey: "noacl"}
	if _, _, err := resolveTaskSecrets(st, task, "o1", nil); err == nil {
		t.Fatal("expected error for unresolvable source credentials")
	}
	task.PrivKey = "auth:user:pass"
	if _, _, err := resolveTaskSecrets(st, task, "o1", nil); err == nil {
		t.Fatal("expected error for credentials in clear")
	}

	// Task without project/org.
	if _, _, err := resolveTaskSecrets(st, &agenttasks.Task{ID: "t"}, "o1", nil); err == nil {
		t.Fatal("expected error without project")
	}
	if _, _, err := resolveTaskSecrets(st, &agenttasks.Task{ID: "t", ProjectID: "p1"}, "", nil); err == nil {
		t.Fatal("expected error without org")
	}
	// Invalid declaration.
	task = &agenttasks.Task{ID: "t", ProjectID: "p1", Secrets: []agenttasks.SecretRef{{Name: "token", Env: "1X"}}}
	if _, _, err := resolveTaskSecrets(st, task, "o1", nil); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestSecretsSealedForAgent(t *testing.T) {
	// The payload sealed by the server is opened only with the session
	// key of the agent and the task id.
	secretKey, _ := storagecrypt.GenerateKey(storagecrypt.SessionKeyLength)
	dka := storagecrypt.DKAOptions{TimeIterations: 1, MemoryUsage: 64, KeyLength: 32, Parallelism: 1}
	server, _ := storagecrypt.NewKey(secretKey, dka)
	agent, _ := storagecrypt.NewKey(secretKey, dka)
	values, _, err := resolveTaskSecrets(testStore(), &agenttasks.Task{ID: "t1", ProjectID: "p1",
		Secrets: []agenttasks.SecretRef{{Name: "token", Env: "TOKEN"}}}, "o1", nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := server.SealSecrets("t1", values)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("v-token-o1")) {
		t.Fatal("value in clear")
	}
	out, err := agent.OpenSecrets("t1", sealed)
	if err != nil || string(out[0].Value) != "v-token-o1" {
		t.Fatalf("unexpected open %v %v", out, err)
	}
	if _, err := agent.OpenSecrets("t2", sealed); err == nil {
		t.Fatal("payload opened for another task")
	}
}

func TestDecodeSecretRefs(t *testing.T) {
	var b bytes.Buffer
	gob.NewEncoder(&b).Encode([]agenttasks.SecretRef{{Name: "a", Env: "A"}})
	refs, err := decodeSecretRefs([]string{b.String(), "b:file:x/y", "c:env:C"})
	if err != nil || len(refs) != 3 || refs[0].Env != "A" || refs[1].File != "x/y" || refs[2].Env != "C" {
		t.Fatalf("unexpected refs %v %v", refs, err)
	}
	for _, bad := range []string{"a", "a:b:c", "a:env"} {
		if _, err := decodeSecretRefs([]string{bad}); err == nil {
			t.Fatalf("%s: expected error", bad)
		}
	}
}

func TestLooksLikeCredentials(t *testing.T) {
	if !agenttasks.LooksLikeCredentials("auth:u:p") ||
		!agenttasks.LooksLikeCredentials("-----BEGIN OPENSSH PRIVATE KEY-----") ||
		agenttasks.LooksLikeCredentials("my-secret") || agenttasks.LooksLikeCredentials("auth") {
		t.Fatal("unexpected LooksLikeCredentials")
	}
}

func TestResolveTaskSecretsIntegration(t *testing.T) {
	st := testStore()
	task := &agenttasks.Task{ID: "t", ProjectID: "p1", PrivKey: "integration:github-app:a1:42:acme/repo"}
	// Without the resolver the reference is refused.
	if _, _, err := resolveTaskSecrets(st, task, "o1", nil); err == nil {
		t.Fatal("expected error without the GitHub Apps")
	}
	var got []string
	values, _, err := resolveTaskSecrets(st, task, "o1", func(ref, orgID, projectID string) ([]byte, error) {
		got = []string{ref, orgID, projectID}
		return []byte("auth:x-access-token:tok"), nil
	})
	if err != nil || len(values) != 1 || !values[0].GitAuth || string(values[0].Value) != "auth:x-access-token:tok" {
		t.Fatalf("unexpected values %+v %v", values, err)
	}
	if got[0] != task.PrivKey || got[1] != "o1" || got[2] != "p1" {
		t.Fatalf("unexpected resolver args %v", got)
	}
}
