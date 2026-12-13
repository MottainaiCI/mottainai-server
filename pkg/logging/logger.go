/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package logging

import (
	"os"
	"strings"

	"log"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	logrus "github.com/sirupsen/logrus"
)

type Logger struct{ *logrus.Logger }

func New() *Logger { return &Logger{Logger: logrus.New()} }

// SetupWithConfig configures the logger: the level is general.loglevel
// (debug, info, warn, error; case insensitive, info by default) and
// general.debug forces the debug level. The requests are logged at the
// info level.
func (l *Logger) SetupWithConfig(defaultLogger bool, config *setting.Config) {
	l.Setup(defaultLogger)
	l.SetLevel(LevelFromConfig(config.GetGeneral()))
}

// LevelFromConfig returns the log level of the configuration.
func LevelFromConfig(g *setting.GeneralConfig) logrus.Level {
	if g.Debug {
		return logrus.DebugLevel
	}
	switch strings.ToLower(strings.TrimSpace(g.LogLevel)) {
	case "debug", "trace":
		return logrus.DebugLevel
	case "warn", "warning":
		return logrus.WarnLevel
	case "error":
		return logrus.ErrorLevel
	}
	return logrus.InfoLevel
}

func (l *Logger) Setup(defaultLogger bool) {
	l.Out = os.Stdout

	// Redirect other singletons from standard log and other logrus
	// to this one.
	if defaultLogger {
		log.SetOutput(l.Writer())
		logrus.SetOutput(l.Writer())
	}
	//TODO:   log.SetLevel(log.WarnLevel)
	// TODO: Format
}
