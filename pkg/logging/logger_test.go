/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package logging

import (
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	logrus "github.com/sirupsen/logrus"
)

func TestLevelFromConfig(t *testing.T) {
	cases := []struct {
		debug bool
		level string
		exp   logrus.Level
	}{
		{false, "", logrus.InfoLevel},
		{false, "info", logrus.InfoLevel},
		{false, "INFO", logrus.InfoLevel},
		{false, "DEBUG", logrus.DebugLevel},
		{false, "Warn", logrus.WarnLevel},
		{false, "warning", logrus.WarnLevel},
		{false, "error", logrus.ErrorLevel},
		{false, "other", logrus.InfoLevel},
		// general.debug forces the debug level.
		{true, "error", logrus.DebugLevel},
		{true, "", logrus.DebugLevel},
	}
	for _, c := range cases {
		g := &setting.GeneralConfig{Debug: c.debug, LogLevel: c.level}
		if got := LevelFromConfig(g); got != c.exp {
			t.Errorf("debug=%v loglevel=%q: expected %s got %s", c.debug, c.level, c.exp, got)
		}
	}
}
