/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package ui

import (
	"io"
	"os"

	lipgloss "charm.land/lipgloss/v2"
	ltable "charm.land/lipgloss/v2/table"
)

// Table is a table rendered with lipgloss: rounded borders, styled
// header and footer and colored status values.
type Table struct {
	headers []string
	rows    [][]string
	footer  []string
	// ColorStatus colors the known status values (default true).
	ColorStatus bool
}

// NewTable creates a table with the headers in input.
func NewTable(headers ...string) *Table {
	return &Table{headers: headers, ColorStatus: true}
}

// SetHeader replaces the headers.
func (t *Table) SetHeader(headers ...string) *Table {
	t.headers = headers
	return t
}

// Append adds a row.
func (t *Table) Append(row ...string) *Table {
	t.rows = append(t.rows, row)
	return t
}

// AppendBulk adds the rows.
func (t *Table) AppendBulk(rows [][]string) *Table {
	t.rows = append(t.rows, rows...)
	return t
}

// SetFooter sets the footer row (e.g. the totals).
func (t *Table) SetFooter(footer ...string) *Table {
	t.footer = footer
	return t
}

// Len returns the number of rows.
func (t *Table) Len() int { return len(t.rows) }

// String renders the table.
func (t *Table) String() string {
	rows := t.rows
	footerRow := -1
	if len(t.footer) > 0 {
		footerRow = len(rows)
		rows = append(append([][]string{}, rows...), t.footer)
	}
	tbl := ltable.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(BorderStyle).
		Headers(t.headers...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			switch {
			case row == ltable.HeaderRow:
				return HeaderStyle
			case row == footerRow:
				return FooterStyle
			}
			if t.ColorStatus && row >= 0 && row < len(rows) && col < len(rows[row]) {
				if s, ok := StatusStyle(rows[row][col]); ok {
					return s.Padding(0, 1)
				}
			}
			return CellStyle
		})
	return tbl.String()
}

// Fprint writes the table in w (colors downsampled to the terminal).
func (t *Table) Fprint(w io.Writer) {
	lipgloss.Fprintln(w, t.String())
}

// Render writes the table on the stdout.
func (t *Table) Render() {
	t.Fprint(os.Stdout)
}
