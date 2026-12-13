/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
)

type colorT = color.Color

// Bar is a value of a bar chart.
type Bar struct {
	Label string
	Value int
	Color color.Color
}

// HBars renders an horizontal bar chart of width columns.
func HBars(bars []Bar, width int) string {
	if len(bars) == 0 {
		return ui.MutedStyle.Render("no data")
	}
	labelW, max := 0, 0
	for _, b := range bars {
		if w := lipgloss.Width(b.Label); w > labelW {
			labelW = w
		}
		if b.Value > max {
			max = b.Value
		}
	}
	valW := len(fmt.Sprint(max))
	barW := width - labelW - valW - 3
	if barW < 4 {
		barW = 4
	}
	var sb strings.Builder
	for i, b := range bars {
		n := 0
		if max > 0 {
			n = b.Value * barW / max
		}
		if b.Value > 0 && n == 0 {
			n = 1
		}
		c := b.Color
		if c == nil {
			c = ui.ColorAccent
		}
		fmt.Fprintf(&sb, "%-*s %s%s %*d", labelW, b.Label,
			lipgloss.NewStyle().Foreground(c).Render(strings.Repeat("█", n)),
			ui.MutedStyle.Render(strings.Repeat("·", barW-n)), valW, b.Value)
		if i < len(bars)-1 {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// MapBars converts a map in bars sorted by value (max n bars).
func MapBars(m map[string]int, n int, colorOf func(string) color.Color) []Bar {
	bars := make([]Bar, 0, len(m))
	for k, v := range m {
		if k == "" {
			k = "-"
		}
		var c color.Color
		if colorOf != nil {
			c = colorOf(k)
		}
		bars = append(bars, Bar{Label: k, Value: v, Color: c})
	}
	sort.Slice(bars, func(i, j int) bool {
		if bars[i].Value == bars[j].Value {
			return bars[i].Label < bars[j].Label
		}
		return bars[i].Value > bars[j].Value
	})
	if n > 0 && len(bars) > n {
		bars = bars[:n]
	}
	return bars
}

// statusColor returns the color of a status value.
func statusColor(v string) color.Color {
	if s, ok := ui.StatusStyle(v); ok {
		return s.GetForeground()
	}
	return ui.ColorAccent
}

// Segment is a part of a stacked column.
type Segment struct {
	Value int
	Color color.Color
}

// Column is a column of a stacked column chart.
type Column struct {
	Label    string
	Segments []Segment
}

// StackedColumns renders a vertical stacked column chart of height rows
// (plus the axis); every column is a character wide with a space.
func StackedColumns(cols []Column, height, width int) string {
	if len(cols) == 0 {
		return ui.MutedStyle.Render("no data")
	}
	if height < 3 {
		height = 3
	}
	// Keep the last columns that fit.
	axisW := 5
	fit := (width - axisW) / 2
	if fit < 1 {
		fit = 1
	}
	if len(cols) > fit {
		cols = cols[len(cols)-fit:]
	}
	max := 0
	for _, c := range cols {
		t := 0
		for _, s := range c.Segments {
			t += s.Value
		}
		if t > max {
			max = t
		}
	}
	// cells[col][row from bottom] = color (nil empty).
	cells := make([][]color.Color, len(cols))
	for i, c := range cols {
		cells[i] = make([]color.Color, height)
		row := 0
		for _, s := range c.Segments {
			if max == 0 || s.Value == 0 {
				continue
			}
			n := (s.Value*height + max/2) / max
			if n == 0 {
				n = 1
			}
			for k := 0; k < n && row < height; k++ {
				cells[i][row] = s.Color
				row++
			}
		}
	}
	var sb strings.Builder
	for r := height - 1; r >= 0; r-- {
		label := "    "
		switch r {
		case height - 1:
			label = fmt.Sprintf("%4d", max)
		case 0:
			label = fmt.Sprintf("%4d", 0)
		}
		sb.WriteString(ui.MutedStyle.Render(label + "┤"))
		for i := range cols {
			if c := cells[i][r]; c != nil {
				sb.WriteString(lipgloss.NewStyle().Foreground(c).Render("█"))
			} else {
				sb.WriteString(" ")
			}
			sb.WriteString(" ")
		}
		sb.WriteString("\n")
	}
	sb.WriteString(ui.MutedStyle.Render("    └" + strings.Repeat("─", len(cols)*2)))
	// Labels of the first and last column.
	first, last := cols[0].Label, cols[len(cols)-1].Label
	pad := len(cols)*2 - len(first) - len(last)
	if pad > 0 {
		sb.WriteString("\n" + ui.MutedStyle.Render("     "+first+strings.Repeat(" ", pad)+last))
	}
	return sb.String()
}

var sparkChars = []rune("▁▂▃▄▅▆▇█")

// Sparkline renders the values (the last width values).
func Sparkline(values []int, width int, c color.Color) string {
	if len(values) > width && width > 0 {
		values = values[len(values)-width:]
	}
	max := 0
	for _, v := range values {
		if v > max {
			max = v
		}
	}
	var sb strings.Builder
	for _, v := range values {
		idx := 0
		if max > 0 {
			idx = v * (len(sparkChars) - 1) / max
		}
		sb.WriteRune(sparkChars[idx])
	}
	return lipgloss.NewStyle().Foreground(c).Render(sb.String())
}

// Gauge renders a percentage bar.
func Gauge(pct float64, width int, c color.Color) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	n := int(pct * float64(width))
	return lipgloss.NewStyle().Foreground(c).Render(strings.Repeat("█", n)) +
		ui.MutedStyle.Render(strings.Repeat("░", width-n)) + fmt.Sprintf(" %3.0f%%", pct*100)
}

// Panel renders a box with title.
func Panel(title, body string, width int) string {
	style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.ColorBorder).
		Padding(0, 1).Width(width)
	return style.Render(ui.TitleStyle.Render(title) + "\n" + body)
}
