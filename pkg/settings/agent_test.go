/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentResolveNodeID(t *testing.T) {
	dir := t.TempDir()
	a := &AgentConfig{BuildPath: filepath.Join(dir, "build")}

	if f := a.GetNodeIDFile(); f != filepath.Join(dir, defaultNodeIDFile) {
		t.Fatalf("unexpected node id file %s", f)
	}
	if _, err := a.ResolveNodeID(false); err == nil {
		t.Fatal("expected error without node id file")
	}
	id, err := a.ResolveNodeID(true)
	if err != nil || id == "" {
		t.Fatalf("unexpected id %q: %v", id, err)
	}
	// Stable across restarts.
	id2, err := a.ResolveNodeID(false)
	if err != nil || id2 != id {
		t.Fatalf("node id changed: %q -> %q (%v)", id, id2, err)
	}

	a.ForceAgentId = "forced"
	if id, _ := a.ResolveNodeID(true); id != "forced" {
		t.Fatalf("expected forced id, got %s", id)
	}

	b := &AgentConfig{NodeIDFile: filepath.Join(dir, "bad")}
	os.WriteFile(b.NodeIDFile, []byte("bad id/"), 0644)
	if _, err := b.ResolveNodeID(true); err == nil {
		t.Fatal("expected error with invalid node id")
	}
}

func TestAgentGetToken(t *testing.T) {
	a := &AgentConfig{}
	if _, err := a.GetToken(); err == nil {
		t.Fatal("expected error without token")
	}
	a.TokenFile = filepath.Join(t.TempDir(), "token")
	os.WriteFile(a.TokenFile, []byte(" mta_00_secret\n"), 0600)
	if tok, err := a.GetToken(); err != nil || tok != "mta_00_secret" {
		t.Fatalf("unexpected token %q (%v)", tok, err)
	}
	a.Token = "mta_11_other"
	if tok, _ := a.GetToken(); !strings.HasPrefix(tok, "mta_11") {
		t.Fatalf("agent.token must win over the file: %s", tok)
	}
}
