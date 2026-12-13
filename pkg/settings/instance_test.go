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

func TestResolveInstanceID(t *testing.T) {
	dir := t.TempDir()
	c := &WebConfig{InstanceIDFile: filepath.Join(dir, "sub", "mottainai-server.id")}

	id, created, err := c.ResolveInstanceID()
	if err != nil || !created || len(id) != 36 {
		t.Fatalf("first resolve: %q %v %v", id, created, err)
	}
	data, _ := os.ReadFile(c.InstanceIDFile)
	if strings.TrimSpace(string(data)) != id {
		t.Fatalf("id not stored: %q", data)
	}

	// Stable across restarts.
	id2, created, err := c.ResolveInstanceID()
	if err != nil || created || id2 != id {
		t.Fatalf("second resolve: %q %v %v", id2, created, err)
	}

	// Invalid content.
	os.WriteFile(c.InstanceIDFile, []byte("bad id/\n"), 0644)
	if _, _, err := c.ResolveInstanceID(); err == nil {
		t.Fatal("expected error for an invalid id")
	}

	if (&WebConfig{}).GetInstanceIDFile() != DefaultInstanceIDFile {
		t.Fatal("unexpected default file")
	}
}
