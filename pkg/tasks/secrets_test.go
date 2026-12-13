/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"encoding/json"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSecretRefValidate(t *testing.T) {
	valid := []SecretRef{
		{Name: "token", Env: "API_TOKEN"},
		{Name: "token", Env: "_x1"},
		{Name: "key", File: "id_rsa"},
		{Name: "key", File: "ssh/keys/id_rsa"},
		{Name: "key", File: ".netrc"},
	}
	for _, r := range valid {
		if err := r.Validate(); err != nil {
			t.Errorf("%v: unexpected error %v", r, err)
		}
	}
	invalid := []SecretRef{
		{Name: "", Env: "A"},
		{Name: "  ", Env: "A"},
		{Name: "a\nb", Env: "A"},
		{Name: "x"},
		{Name: "x", Env: "A", File: "f"},
		{Name: "x", Env: "1A"},
		{Name: "x", Env: "A-B"},
		{Name: "x", Env: "A=B"},
		{Name: "x", File: "/etc/passwd"},
		{Name: "x", File: "../x"},
		{Name: "x", File: "a/../../x"},
		{Name: "x", File: "a//b"},
		{Name: "x", File: "a/"},
		{Name: "x", File: "./a"},
		{Name: "x", File: "."},
		{Name: "x", File: "a\\b"},
		{Name: "x", File: "a\x00b"},
	}
	for _, r := range invalid {
		if err := r.Validate(); err == nil {
			t.Errorf("%#v: expected error", r)
		}
	}
}

func TestValidateSecrets(t *testing.T) {
	if err := ValidateSecrets(nil); err != nil {
		t.Fatal(err)
	}
	ok := []SecretRef{{Name: "a", Env: "A"}, {Name: "a", File: "a"}, {Name: "b", File: "d/b"}}
	if err := ValidateSecrets(ok); err != nil {
		t.Fatal(err)
	}
	dups := [][]SecretRef{
		{{Name: "a", Env: "A"}, {Name: "b", Env: "A"}},
		{{Name: "a", File: "f"}, {Name: "b", File: "f"}},
		{{Name: "a", File: "d"}, {Name: "b", File: "d/f"}},
		{{Name: "a", Env: "1"}},
	}
	for _, d := range dups {
		if err := ValidateSecrets(d); err == nil {
			t.Errorf("%v: expected error", d)
		}
	}
	many := make([]SecretRef, MaxTaskSecrets+1)
	if err := ValidateSecrets(many); err == nil {
		t.Fatal("expected too many secrets error")
	}
}

func TestTaskSecretsFromMapAndYaml(t *testing.T) {
	// JSON-like document from the drivers.
	var doc map[string]interface{}
	json.Unmarshal([]byte(`{"name":"t","secrets":[{"name":"tok","env":"TOKEN"},{"name":"k","file":"ssh/id"}]}`), &doc)
	tk := NewTaskFromMap(doc)
	if len(tk.Secrets) != 2 || tk.Secrets[0] != (SecretRef{Name: "tok", Env: "TOKEN"}) ||
		tk.Secrets[1] != (SecretRef{Name: "k", File: "ssh/id"}) {
		t.Fatalf("unexpected secrets %#v", tk.Secrets)
	}
	// In memory map (ToMap).
	tk2 := NewTaskFromMap(tk.ToMap())
	if len(tk2.Secrets) != 2 || tk2.Secrets[1].File != "ssh/id" {
		t.Fatalf("unexpected secrets from ToMap %#v", tk2.Secrets)
	}
	// Task yaml.
	var ty Task
	if err := yaml.Unmarshal([]byte("name: t\nsecrets:\n  - name: tok\n    env: TOKEN\n"), &ty); err != nil {
		t.Fatal(err)
	}
	if len(ty.Secrets) != 1 || ty.Secrets[0].Env != "TOKEN" || ty.ValidateSecrets() != nil {
		t.Fatalf("unexpected yaml secrets %#v", ty.Secrets)
	}
}
