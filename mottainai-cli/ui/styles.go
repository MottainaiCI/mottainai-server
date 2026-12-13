/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package ui contains the terminal components of mottainai-cli built
// on lipgloss and bubbletea: tables, transfer progress bars and the
// helpers shared with the TUI.
package ui

import (
	"fmt"
	"os"
	"strings"
	"time"

	lipgloss "charm.land/lipgloss/v2"
	term "github.com/charmbracelet/x/term"
)

// Palette of the CLI. The colors are downsampled by lipgloss to the
// profile of the terminal (no colors when the output isn't a TTY).
var (
	ColorAccent  = lipgloss.Color("#7D56F4")
	ColorAccent2 = lipgloss.Color("#00B4D8")
	ColorMuted   = lipgloss.Color("#808080")
	ColorBorder  = lipgloss.Color("#5C5C7A")
	ColorOK      = lipgloss.Color("#3FB950")
	ColorWarn    = lipgloss.Color("#D29922")
	ColorError   = lipgloss.Color("#F85149")
	ColorInfo    = lipgloss.Color("#58A6FF")
)

var (
	HeaderStyle = lipgloss.NewStyle().Bold(true).Foreground(ColorAccent).Padding(0, 1)
	CellStyle   = lipgloss.NewStyle().Padding(0, 1)
	FooterStyle = lipgloss.NewStyle().Bold(true).Foreground(ColorAccent2).Padding(0, 1)
	BorderStyle = lipgloss.NewStyle().Foreground(ColorBorder)
	MutedStyle  = lipgloss.NewStyle().Foreground(ColorMuted)
	OKStyle     = lipgloss.NewStyle().Foreground(ColorOK)
	WarnStyle   = lipgloss.NewStyle().Foreground(ColorWarn)
	ErrorStyle  = lipgloss.NewStyle().Foreground(ColorError)
	InfoStyle   = lipgloss.NewStyle().Foreground(ColorInfo)
	TitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(ColorAccent)
)

// StatusStyle returns the style of a status value (task status and
// result, node and instance status, booleans).
func StatusStyle(v string) (lipgloss.Style, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "success", "done", "ok", "online", "alive", "running", "active", "enabled", "true", "yes":
		if strings.EqualFold(v, "running") {
			return InfoStyle, true
		}
		return OKStyle, true
	case "failed", "error", "errored", "ko", "offline", "unreachable", "revoked", "expired":
		return ErrorStyle, true
	case "waiting", "setup", "stop", "stopped", "stopping", "queued", "pending", "disabled":
		return WarnStyle, true
	}
	return lipgloss.Style{}, false
}

// IsTerminal returns true if the stdout is a terminal.
func IsTerminal() bool {
	return term.IsTerminal(os.Stdout.Fd())
}

// TerminalWidth returns the width of the terminal (0 if unknown).
func TerminalWidth() int {
	w, _, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return 0
	}
	return w
}

// Bytes formats a size in bytes (IEC units).
func Bytes(n int64) string {
	if n < 0 {
		return "?"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// Rate formats a transfer rate.
func Rate(n int64, d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	return Bytes(int64(float64(n)/d.Seconds())) + "/s"
}

// Duration formats a duration rounded for humans.
func Duration(d time.Duration) string {
	switch {
	case d < time.Second:
		return d.Round(time.Millisecond).String()
	case d < time.Minute:
		return d.Round(100 * time.Millisecond).String()
	default:
		return d.Round(time.Second).String()
	}
}

// Age formats the time elapsed since t (RFC3339 or the formats of the
// server) like kubectl: 45s, 12m, 3h, 5d.
func Age(ts string) string {
	if ts == "" {
		return ""
	}
	var t time.Time
	var err error
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "20060102150405", "2006-01-02 15:04:05"} {
		if t, err = time.Parse(layout, ts); err == nil {
			break
		}
	}
	if err != nil {
		return ts
	}
	d := time.Since(t)
	switch {
	case d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
