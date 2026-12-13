/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	textinput "charm.land/bubbles/v2/textinput"
	viewport "charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	yaml "sigs.k8s.io/yaml"

	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
)

// View is a screen of the TUI (the views are a stack, like k9s).
type View interface {
	// Name is the label of the breadcrumbs.
	Name() string
	Init(e *Env) tea.Cmd
	Update(msg tea.Msg, a *App) (View, tea.Cmd)
	Render(width, height int) string
	// Hints are the keys shown in the header.
	Hints() [][2]string
	// Capturing is true when the view reads the keys (input fields).
	Capturing() bool
	// Refresh reloads the data (auto refresh).
	Refresh(e *Env) tea.Cmd
}

var viewSeq int

func nextViewID() int { viewSeq++; return viewSeq }

// --- table of a resource ---

type rowsMsg struct {
	view int
	rows []Row
	err  error
}

// ListView is the table of a resource.
type ListView struct {
	id     int
	res    *Resource
	arg    string
	rows   []Row
	shown  []Row
	cursor int
	offset int
	err    error

	loading bool
	updated time.Time

	sortCol int
	sortAsc bool

	filter    string
	filtering bool
	input     textinput.Model
	height    int
}

// NewListView creates the view of a resource.
func NewListView(res *Resource, arg string) *ListView {
	in := textinput.New()
	in.Prompt = "/"
	in.Placeholder = "regex filter"
	return &ListView{id: nextViewID(), res: res, arg: arg, input: in, sortCol: -1, sortAsc: true}
}

func (v *ListView) Name() string {
	if v.arg != "" {
		return v.res.Name + "(" + v.arg + ")"
	}
	return v.res.Name
}

func (v *ListView) load(e *Env) tea.Cmd {
	v.loading = true
	id, res, arg, env := v.id, v.res, v.arg, *e
	return func() tea.Msg {
		r, err := res.List(&env, arg)
		return rowsMsg{view: id, rows: r, err: err}
	}
}

func (v *ListView) Init(e *Env) tea.Cmd    { return v.load(e) }
func (v *ListView) Refresh(e *Env) tea.Cmd { return v.load(e) }
func (v *ListView) Capturing() bool        { return v.filtering }

func (v *ListView) Hints() [][2]string {
	h := [][2]string{{"enter", "select"}, {"d", "describe"}, {"/", "filter"}, {"< >", "sort"}}
	if v.res.Logs {
		h = append(h, [2]string{"l", "logs"})
	}
	for _, a := range v.res.Actions {
		h = append(h, [2]string{a.Key, a.Name})
	}
	return h
}

// Selected returns the selected row.
func (v *ListView) Selected() (Row, bool) {
	if v.cursor < 0 || v.cursor >= len(v.shown) {
		return Row{}, false
	}
	return v.shown[v.cursor], true
}

func (v *ListView) apply() {
	var re *regexp.Regexp
	if v.filter != "" {
		re, _ = regexp.Compile("(?i)" + v.filter)
	}
	v.shown = v.shown[:0]
	for _, r := range v.rows {
		if v.filter != "" {
			line := strings.Join(r.Cells, " ")
			if re != nil && !re.MatchString(line) || re == nil && !strings.Contains(strings.ToLower(line), strings.ToLower(v.filter)) {
				continue
			}
		}
		v.shown = append(v.shown, r)
	}
	if v.sortCol >= 0 {
		c, asc := v.sortCol, v.sortAsc
		sort.SliceStable(v.shown, func(i, j int) bool {
			a, b := cell(v.shown[i], c), cell(v.shown[j], c)
			if asc {
				return a < b
			}
			return a > b
		})
	}
	if v.cursor >= len(v.shown) {
		v.cursor = len(v.shown) - 1
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
}

func cell(r Row, c int) string {
	if c < len(r.Cells) {
		return r.Cells[c]
	}
	return ""
}

func (v *ListView) Update(msg tea.Msg, a *App) (View, tea.Cmd) {
	switch msg := msg.(type) {
	case rowsMsg:
		if msg.view != v.id {
			return v, nil
		}
		v.loading = false
		v.err = msg.err
		if msg.err == nil {
			sel, _ := v.Selected()
			v.rows = msg.rows
			v.updated = time.Now()
			v.apply()
			// Keep the selection on the same object.
			for i, r := range v.shown {
				if r.ID == sel.ID && sel.ID != "" {
					v.cursor = i
					break
				}
			}
		}
		return v, nil
	case tea.KeyPressMsg:
		if v.filtering {
			switch msg.String() {
			case "enter":
				v.filtering = false
				v.input.Blur()
				return v, nil
			case "esc":
				v.filtering = false
				v.input.Blur()
				v.input.SetValue("")
				v.filter = ""
				v.apply()
				return v, nil
			}
			var cmd tea.Cmd
			v.input, cmd = v.input.Update(msg)
			v.filter = v.input.Value()
			v.apply()
			return v, cmd
		}
		return v.key(msg.String(), a)
	}
	return v, nil
}

func (v *ListView) page() int {
	if v.height > 3 {
		return v.height - 3
	}
	return 10
}

func (v *ListView) key(k string, a *App) (View, tea.Cmd) {
	switch k {
	case "up", "k":
		v.cursor--
	case "down", "j":
		v.cursor++
	case "pgup", "ctrl+b":
		v.cursor -= v.page()
	case "pgdown", "ctrl+f", "space":
		v.cursor += v.page()
	case "home", "g":
		v.cursor = 0
	case "end", "G":
		v.cursor = len(v.shown) - 1
	case "/":
		v.filtering = true
		v.input.SetValue(v.filter)
		return v, v.input.Focus()
	case "esc":
		if v.filter != "" {
			v.filter = ""
			v.input.SetValue("")
			v.apply()
			return v, nil
		}
		return v, a.Pop()
	case ">", "<":
		if k == ">" {
			v.sortCol++
		} else {
			v.sortCol--
		}
		if v.sortCol >= len(v.res.Columns) {
			v.sortCol = -1
		}
		if v.sortCol < -1 {
			v.sortCol = len(v.res.Columns) - 1
		}
		v.apply()
	case "!":
		v.sortAsc = !v.sortAsc
		v.apply()
	case "d", "y":
		if r, ok := v.Selected(); ok {
			return v, a.Push(NewDescribeView(v.res, r))
		}
	case "enter":
		if r, ok := v.Selected(); ok {
			if v.res.Enter != nil {
				return v, a.Exec(v.res.Enter(a.env, r))
			}
			return v, a.Push(NewDescribeView(v.res, r))
		}
	case "l":
		if r, ok := v.Selected(); ok && v.res.Logs {
			return v, a.Push(NewLogView(r))
		}
	default:
		for _, act := range v.res.Actions {
			if act.Key == k {
				if r, ok := v.Selected(); ok {
					return v, a.RunAction(act, r, v)
				}
			}
		}
	}
	if v.cursor >= len(v.shown) {
		v.cursor = len(v.shown) - 1
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
	return v, nil
}

// Render draws the table: column widths fitted to the width, the
// selected row highlighted, the status values colored.
func (v *ListView) Render(width, height int) string {
	v.height = height
	var sb strings.Builder

	title := fmt.Sprintf(" %s", v.res.Name)
	if v.arg != "" {
		title += "(" + v.arg + ")"
	}
	scope := "all"
	if v.res.Scoped && v.scopeOrg() != "" {
		scope = v.scopeOrg()
	}
	if v.res.Scoped {
		title += "[" + scope + "]"
	}
	title += fmt.Sprintf("[%d", len(v.shown))
	if len(v.shown) != len(v.rows) {
		title += fmt.Sprintf("/%d", len(v.rows))
	}
	title += "] "
	if v.filter != "" && !v.filtering {
		title += ui.WarnStyle.Render("</"+v.filter+">") + " "
	}
	if v.loading {
		title += ui.MutedStyle.Render("loading… ")
	} else if !v.updated.IsZero() {
		title += ui.MutedStyle.Render("updated " + v.updated.Format("15:04:05") + " ")
	}
	sb.WriteString(centerTitle(title, width) + "\n")

	if v.filtering {
		sb.WriteString(v.input.View() + "\n")
		height--
	}
	if v.err != nil {
		sb.WriteString(ui.ErrorStyle.Render(" error: "+v.err.Error()) + "\n")
		height--
	}

	cols := v.res.Columns
	widths := make([]int, len(cols))
	for i, c := range cols {
		widths[i] = lipgloss.Width(c) + 1
	}
	for _, r := range v.shown {
		for i := range cols {
			if w := lipgloss.Width(cell(r, i)); w > widths[i] {
				widths[i] = w
			}
		}
	}
	fitWidths(widths, width-2)

	head := make([]string, len(cols))
	for i, c := range cols {
		if i == v.sortCol {
			if v.sortAsc {
				c += "↑"
			} else {
				c += "↓"
			}
		}
		head[i] = pad(c, widths[i])
	}
	sb.WriteString(" " + ui.HeaderStyle.Padding(0).Render(strings.Join(head, " ")) + "\n")

	body := height - 2
	if body < 1 {
		body = 1
	}
	if v.cursor < v.offset {
		v.offset = v.cursor
	}
	if v.cursor >= v.offset+body {
		v.offset = v.cursor - body + 1
	}
	selStyle := lipgloss.NewStyle().Background(ui.ColorAccent).Foreground(lipgloss.Color("#FFFFFF")).Bold(true)
	for i := v.offset; i < len(v.shown) && i < v.offset+body; i++ {
		r := v.shown[i]
		cells := make([]string, len(cols))
		for c := range cols {
			txt := pad(truncate(cell(r, c), widths[c]), widths[c])
			if i != v.cursor {
				if s, ok := ui.StatusStyle(cell(r, c)); ok {
					txt = s.Render(txt)
				}
			}
			cells[c] = txt
		}
		line := strings.Join(cells, " ")
		if i == v.cursor {
			line = selStyle.Render(line)
		}
		sb.WriteString(" " + line + "\n")
	}
	if len(v.shown) == 0 && !v.loading && v.err == nil {
		sb.WriteString(ui.MutedStyle.Render(" no resources found") + "\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// scopeOrg is set by the app before the render.
var currentScope string

func (v *ListView) scopeOrg() string { return currentScope }

func fitWidths(w []int, total int) {
	sum := len(w) - 1
	for _, x := range w {
		sum += x
	}
	for sum > total {
		// Shrink the widest column.
		idx := 0
		for i := range w {
			if w[i] > w[idx] {
				idx = i
			}
		}
		if w[idx] <= 6 {
			return
		}
		w[idx]--
		sum--
	}
}

func pad(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func truncate(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	if w <= 1 || len(r) <= 1 {
		return string(r[:1])
	}
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func centerTitle(t string, width int) string {
	tw := lipgloss.Width(t)
	if tw >= width {
		return ui.TitleStyle.Render(t)
	}
	left := (width - tw) / 2
	line := ui.BorderStyle.Render(strings.Repeat("─", left))
	right := ui.BorderStyle.Render(strings.Repeat("─", width-tw-left))
	return line + ui.TitleStyle.Render(t) + right
}

// --- describe (YAML) ---

type textMsg struct {
	view int
	text string
	err  error
}

// DescribeView shows the object in YAML.
type DescribeView struct {
	id   int
	res  *Resource
	row  Row
	vp   viewport.Model
	text string
	err  error
}

// NewDescribeView creates the describe view of a row.
func NewDescribeView(res *Resource, r Row) *DescribeView {
	return &DescribeView{id: nextViewID(), res: res, row: r, vp: viewport.New()}
}

func (v *DescribeView) Name() string { return "describe(" + v.row.ID + ")" }

func (v *DescribeView) load(e *Env) tea.Cmd {
	id, res, row, env := v.id, v.res, v.row, *e
	return func() tea.Msg {
		var obj interface{} = row.Raw
		if res.Describe != nil {
			o, err := res.Describe(&env, row)
			if err != nil {
				return textMsg{view: id, err: err}
			}
			obj = o
		}
		data, err := json.Marshal(obj)
		if err != nil {
			return textMsg{view: id, err: err}
		}
		y, err := yaml.JSONToYAML(data)
		return textMsg{view: id, text: highlightYAML(string(y)), err: err}
	}
}

func (v *DescribeView) Init(e *Env) tea.Cmd    { return v.load(e) }
func (v *DescribeView) Refresh(e *Env) tea.Cmd { return nil }
func (v *DescribeView) Capturing() bool        { return false }
func (v *DescribeView) Hints() [][2]string {
	return [][2]string{{"esc", "back"}, {"↑↓", "scroll"}, {"g/G", "top/bottom"}}
}

func (v *DescribeView) Update(msg tea.Msg, a *App) (View, tea.Cmd) {
	switch msg := msg.(type) {
	case textMsg:
		if msg.view == v.id {
			v.text, v.err = msg.text, msg.err
			v.vp.SetContent(v.text)
		}
		return v, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "q":
			return v, a.Pop()
		case "g", "home":
			v.vp.GotoTop()
			return v, nil
		case "G", "end":
			v.vp.GotoBottom()
			return v, nil
		}
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		return v, cmd
	}
	return v, nil
}

func (v *DescribeView) Render(width, height int) string {
	v.vp.SetWidth(width)
	v.vp.SetHeight(height - 1)
	title := centerTitle(" describe "+v.res.Name+"/"+v.row.ID+" ", width)
	if v.err != nil {
		return title + "\n" + ui.ErrorStyle.Render(" error: "+v.err.Error())
	}
	return title + "\n" + v.vp.View()
}

var yamlKey = regexp.MustCompile(`^(\s*-?\s*)([A-Za-z0-9_\-./]+):`)

func highlightYAML(s string) string {
	lines := strings.Split(s, "\n")
	keyStyle := lipgloss.NewStyle().Foreground(ui.ColorAccent2)
	for i, l := range lines {
		if m := yamlKey.FindStringSubmatchIndex(l); m != nil {
			lines[i] = l[:m[4]] + keyStyle.Render(l[m[4]:m[5]]) + ":" + l[m[5]+1:]
		}
	}
	return strings.Join(lines, "\n")
}

// --- logs of a task ---

type logMsg struct {
	view int
	data []byte
	err  error
}

type logTickMsg struct{ view int }

// LogView follows the output of a task.
type LogView struct {
	id     int
	row    Row
	vp     viewport.Model
	buf    strings.Builder
	pos    int
	follow bool
	wrap   bool
	err    error
	env    *Env
}

// NewLogView creates the log view of a task.
func NewLogView(r Row) *LogView {
	vp := viewport.New()
	vp.SoftWrap = true
	return &LogView{id: nextViewID(), row: r, vp: vp, follow: true, wrap: true}
}

func (v *LogView) Name() string { return "logs(" + v.row.ID + ")" }

func (v *LogView) fetch() tea.Cmd {
	id, e, pos, task := v.id, v.env, v.pos, v.row.ID
	return func() tea.Msg {
		data, err := e.Client.TaskStream(task, fmt.Sprint(pos))
		return logMsg{view: id, data: data, err: err}
	}
}

func (v *LogView) Init(e *Env) tea.Cmd    { v.env = e; return v.fetch() }
func (v *LogView) Refresh(e *Env) tea.Cmd { return nil }
func (v *LogView) Capturing() bool        { return false }
func (v *LogView) Hints() [][2]string {
	return [][2]string{{"esc", "back"}, {"f", "follow"}, {"w", "wrap"}, {"g/G", "top/bottom"}}
}

func (v *LogView) Update(msg tea.Msg, a *App) (View, tea.Cmd) {
	switch msg := msg.(type) {
	case logMsg:
		if msg.view != v.id {
			return v, nil
		}
		v.err = msg.err
		if len(msg.data) > 0 && msg.err == nil {
			v.buf.Write(msg.data)
			v.pos += len(msg.data)
			v.vp.SetContent(v.buf.String())
			if v.follow {
				v.vp.GotoBottom()
			}
		}
		id := v.id
		return v, tea.Tick(2*time.Second, func(time.Time) tea.Msg { return logTickMsg{view: id} })
	case logTickMsg:
		if msg.view == v.id {
			return v, v.fetch()
		}
		return v, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "q":
			return v, a.Pop()
		case "f":
			v.follow = !v.follow
			if v.follow {
				v.vp.GotoBottom()
			}
			return v, nil
		case "w":
			v.wrap = !v.wrap
			v.vp.SoftWrap = v.wrap
			return v, nil
		case "g", "home":
			v.follow = false
			v.vp.GotoTop()
			return v, nil
		case "G", "end":
			v.follow = true
			v.vp.GotoBottom()
			return v, nil
		}
		var cmd tea.Cmd
		v.vp, cmd = v.vp.Update(msg)
		if !v.vp.AtBottom() {
			v.follow = false
		}
		return v, cmd
	}
	return v, nil
}

func (v *LogView) Render(width, height int) string {
	v.vp.SetWidth(width)
	v.vp.SetHeight(height - 1)
	if v.follow {
		v.vp.GotoBottom()
	}
	state := "follow:off"
	if v.follow {
		state = "follow:on"
	}
	title := centerTitle(fmt.Sprintf(" logs %s [%s] [%s] ", v.row.ID, state, ui.Bytes(int64(v.pos))), width)
	if v.err != nil {
		title += "\n" + ui.ErrorStyle.Render(" error: "+v.err.Error())
	}
	return title + "\n" + v.vp.View()
}
