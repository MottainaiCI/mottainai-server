/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"strings"
	"testing"
)

func TestSshAgentConfig(t *testing.T) {
	t.Setenv("MOTTAINAI_AGENT__SSH_CONFIG_KEY", "sshc-key")
	t.Setenv("MOTTAINAI_AGENT__TOKEN", "mta_x_y")

	config := NewConfig(nil)
	config.Viper.SetEnvPrefix(MOTTAINAI_ENV_PREFIX)
	config.Viper.AutomaticEnv()
	config.Viper.SetEnvKeyReplacer(strings.NewReplacer(".", "__"))
	config.Viper.SetTypeByDefaultValue(true)
	if err := config.Unmarshal(); err != nil {
		t.Fatal(err)
	}

	a := config.GetAgent()
	if a.SshConfigKey != "sshc-key" || a.SshBuildPath != "/var/tmp/mottainai" ||
		a.SshShell != "/bin/sh" || a.SshConfigDir != "/srv/mottainai/ssh-compose/" || a.SshKeepWorkdir {
		t.Fatalf("unexpected ssh config %+v", a)
	}

	// The credentials are never printed.
	for _, out := range []string{a.String(), config.String()} {
		if strings.Contains(out, "sshc-key") || strings.Contains(out, "mta_x_y") {
			t.Fatalf("credentials printed:\n%s", out)
		}
	}
	// The original config isn't changed.
	if a.SshConfigKey != "sshc-key" || a.Token != "mta_x_y" {
		t.Fatal("config changed by String()")
	}
}
