/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnmarshalConfigFile(t *testing.T) {
	dir := t.TempDir()

	valid := filepath.Join(dir, "valid.yaml")
	os.WriteFile(valid, []byte("web:\n  listenaddress: 0.0.0.0\n  port: '19999'\n"), 0644)
	c := NewConfig(nil)
	c.Viper.SetConfigFile(valid)
	if err := c.Unmarshal(); err != nil {
		t.Fatal(err)
	}
	if c.ConfigNotFound || c.GetWeb().HTTPAddr != "0.0.0.0" || c.GetWeb().HTTPPort != "19999" {
		t.Fatalf("configuration not read: %+v", c.GetWeb())
	}

	// Missing file: defaults and environment, no error.
	c = NewConfig(nil)
	c.Viper.SetConfigFile(filepath.Join(dir, "missing.yaml"))
	if err := c.Unmarshal(); err != nil {
		t.Fatal(err)
	}
	if !c.ConfigNotFound || c.GetWeb().HTTPAddr != "127.0.0.1" {
		t.Fatalf("expected defaults for a missing file: %v %+v", c.ConfigNotFound, c.GetWeb())
	}

	// Invalid file: error (not the defaults).
	invalid := filepath.Join(dir, "invalid.yaml")
	os.WriteFile(invalid, []byte("web:\n\t listenaddress: [\n"), 0644)
	c = NewConfig(nil)
	c.Viper.SetConfigFile(invalid)
	if err := c.Unmarshal(); err == nil {
		t.Fatal("expected error with an invalid file")
	}
}
