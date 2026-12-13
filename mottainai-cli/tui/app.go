/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	textinput "charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

const headerHeight = 6

// Options of the TUI.
type Options struct {
	// Refresh is the interval of the auto refresh (0 disables it).
	Refresh time.Duration
	// Command is the first view (e.g. "pulse", "tasks running").
	Command string
}

type (
	refreshTickMsg struct{ gen int }
	flashClearMsg  struct{ id int }
	actionDoneMsg  struct {
		text string
		err  error
	}
	contextMsg struct {
		env Env
		err error
	}
)

type confirmState struct {
	prompt string
	run    tea.Cmd
}

// App is the root model of the TUI: header, stack of views, command
// line (":"), flash messages and confirmation dialogs.
type App struct {
	env  *Env
	opts Options

	stack  []View
	width  int
	height int

	cmdMode bool
	cmd     textinput.Model

	flash    string
	flashErr bool
	flashID  int

	confirm *confirmState
	help    bool
	tickGen int
}

// NewApp creates the TUI.
func NewApp(env *Env, opts Options) *App {
	in := textinput.New()
	in.Prompt = ":"
	in.Placeholder = "resource (tasks, nodes, queues, ns...), org <name>, ctx <name>, pulse, q"
	in.ShowSuggestions = true
	var sugg []string
	for _, r := range Resources {
		sugg = append(sugg, r.Name)
		sugg = append(sugg, r.Aliases...)
	}
	sugg = append(sugg, "pulse", "org ", "ctx ", "help", "quit")
	sort.Strings(sugg)
	in.SetSuggestions(sugg)
	if opts.Command == "" {
		opts.Command = "pulse"
	}
	return &App{env: env, opts: opts, cmd: in, width: 120, height: 40}
}

// Init loads the first view.
func (a *App) Init() tea.Cmd {
	return tea.Batch(a.Exec(a.opts.Command), a.scheduleRefresh())
}

func (a *App) scheduleRefresh() tea.Cmd {
	if a.opts.Refresh <= 0 {
		return nil
	}
	a.tickGen++
	gen := a.tickGen
	return tea.Tick(a.opts.Refresh, func(time.Time) tea.Msg { return refreshTickMsg{gen: gen} })
}

func (a *App) top() View {
	if len(a.stack) == 0 {
		return nil
	}
	return a.stack[len(a.stack)-1]
}

// Push opens a view over the current one.
func (a *App) Push(v View) tea.Cmd {
	a.stack = append(a.stack, v)
	return v.Init(a.env)
}

// Pop closes the current view (not the root).
func (a *App) Pop() tea.Cmd {
	if len(a.stack) > 1 {
		a.stack = a.stack[:len(a.stack)-1]
		if t := a.top(); t != nil {
			return t.Refresh(a.env)
		}
	}
	return nil
}

// reset replaces the stack with the view.
func (a *App) reset(v View) tea.Cmd {
	a.stack = nil
	return a.Push(v)
}

// Flash shows a message in the footer for some seconds.
func (a *App) Flash(text string, isErr bool) tea.Cmd {
	a.flashID++
	a.flash, a.flashErr = text, isErr
	id := a.flashID
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return flashClearMsg{id: id} })
}

// RunAction executes an action of a resource (after the confirmation
// when required).
func (a *App) RunAction(act Action, r Row, _ View) tea.Cmd {
	if act.Mutating && a.env.ReadOnly {
		return a.Flash("read-only mode: "+act.Name+" disabled", true)
	}
	env := *a.env
	run := func() tea.Msg {
		text, err := act.Run(&env, r)
		return actionDoneMsg{text: text, err: err}
	}
	if act.Confirm {
		a.confirm = &confirmState{prompt: fmt.Sprintf("%s %s?", act.Name, r.ID), run: run}
		return nil
	}
	return run
}

// Exec executes a command of the command line.
func (a *App) Exec(line string) tea.Cmd {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		return nil
	}
	name, arg := strings.ToLower(fields[0]), strings.Join(fields[1:], " ")
	switch name {
	case "q", "q!", "quit", "exit":
		return tea.Quit
	case "help", "h", "?":
		a.help = true
		return nil
	case "pulse", "pu", "dash", "dashboard", "home":
		return a.reset(NewDashboardView())
	case "org", "scope":
		if arg == "" {
			return a.reset(NewListView(FindResource("orgs"), ""))
		}
		if arg == "-" || arg == "all" || arg == "0" {
			a.env.Org = ""
		} else {
			a.env.Org = arg
		}
		scope := a.env.Org
		if scope == "" {
			scope = "all"
		}
		flash := a.Flash("scope: "+scope, false)
		if t, ok := a.top().(*ListView); ok && t.res.Name == "orgs" && a.env.Org != "" {
			return tea.Batch(flash, a.reset(NewListView(FindResource("projects"), "")))
		}
		if t := a.top(); t != nil {
			return tea.Batch(flash, t.Refresh(a.env))
		}
		return flash
	case "ctx", "context", "use-context":
		if arg == "" {
			return a.reset(NewListView(FindResource("contexts"), ""))
		}
		env := *a.env
		return func() tea.Msg {
			err := env.UseContext(arg)
			return contextMsg{env: env, err: err}
		}
	}
	if r := FindResource(name); r != nil {
		return a.reset(NewListView(r, arg))
	}
	return a.Flash("unknown command: "+line, true)
}

// Update handles the messages.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		return a, nil
	case refreshTickMsg:
		if msg.gen != a.tickGen {
			return a, nil
		}
		var cmd tea.Cmd
		if t := a.top(); t != nil && a.confirm == nil {
			cmd = t.Refresh(a.env)
		}
		return a, tea.Batch(cmd, a.scheduleRefresh())
	case flashClearMsg:
		if msg.id == a.flashID {
			a.flash = ""
		}
		return a, nil
	case actionDoneMsg:
		var cmd tea.Cmd
		if msg.err != nil {
			cmd = a.Flash(msg.err.Error(), true)
		} else {
			cmd = a.Flash(msg.text, false)
		}
		if t := a.top(); t != nil {
			cmd = tea.Batch(cmd, t.Refresh(a.env))
		}
		return a, cmd
	case contextMsg:
		if msg.err != nil {
			return a, a.Flash(msg.err.Error(), true)
		}
		*a.env = msg.env
		return a, tea.Batch(a.Flash("context: "+a.env.Context, false), a.reset(NewDashboardView()))
	case tea.KeyPressMsg:
		return a, a.key(msg)
	}
	if t := a.top(); t != nil {
		nv, cmd := t.Update(msg, a)
		a.replaceTop(t, nv)
		return a, cmd
	}
	return a, nil
}

func (a *App) replaceTop(old, nv View) {
	if len(a.stack) > 0 && a.stack[len(a.stack)-1] == old {
		a.stack[len(a.stack)-1] = nv
	}
}

func (a *App) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if a.confirm != nil {
		c := a.confirm
		a.confirm = nil
		if k == "y" || k == "Y" {
			return c.run
		}
		return a.Flash("cancelled", false)
	}
	if a.help {
		a.help = false
		return nil
	}
	if a.cmdMode {
		switch k {
		case "enter":
			a.cmdMode = false
			line := a.cmd.Value()
			a.cmd.SetValue("")
			a.cmd.Blur()
			return a.Exec(line)
		case "esc":
			a.cmdMode = false
			a.cmd.SetValue("")
			a.cmd.Blur()
			return nil
		}
		var cmd tea.Cmd
		a.cmd, cmd = a.cmd.Update(msg)
		return cmd
	}
	t := a.top()
	if t == nil || !t.Capturing() {
		switch k {
		case ":":
			a.cmdMode = true
			return a.cmd.Focus()
		case "?":
			a.help = true
			return nil
		case "ctrl+r":
			if t != nil {
				return tea.Batch(a.Flash("refreshing…", false), t.Refresh(a.env))
			}
			return nil
		case "0":
			return a.Exec("org all")
		case "q":
			if len(a.stack) <= 1 {
				return tea.Quit
			}
			return a.Pop()
		}
	}
	if t != nil {
		nv, cmd := t.Update(msg, a)
		a.replaceTop(t, nv)
		return cmd
	}
	return nil
}

// View renders the TUI.
func (a *App) View() tea.View {
	currentScope = a.env.Org
	envIsAdmin = a.env.User.IsAdmin()

	header := a.renderHeader()
	footer := a.renderFooter()
	bodyH := a.height - lipgloss.Height(header) - lipgloss.Height(footer)
	var body string
	switch {
	case a.help:
		body = a.renderHelp(bodyH)
	case a.top() != nil:
		body = a.top().Render(a.width, bodyH)
	}
	// Fill the body to keep the footer at the bottom.
	if h := lipgloss.Height(body); h < bodyH {
		body += strings.Repeat("\n", bodyH-h)
	}
	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, header, body, footer))
	v.AltScreen = true
	v.WindowTitle = "mottainai " + a.env.Context
	return v
}

func (a *App) renderHeader() string {
	label := ui.MutedStyle.Render
	ctx := a.env.Context
	if ctx == "" {
		ctx = "(flags)"
	}
	user := a.env.User.Name
	if a.env.User.IsAdmin() {
		user += " " + ui.WarnStyle.Render("superadmin")
	}
	scope := a.env.Org
	if scope == "" {
		scope = "all"
	}
	mode := ""
	if a.env.ReadOnly {
		mode = " " + ui.WarnStyle.Render("[read-only]")
	}
	info := strings.Join([]string{
		label("Context: ") + ctx + mode,
		label("Server:  ") + a.env.Server,
		label("User:    ") + user,
		label("Scope:   ") + ui.InfoStyle.Render(scope),
		label("Version: ") + setting.MOTTAINAI_VERSION,
	}, "\n")
	infoW := lipgloss.Width(info) + 4

	// Hints: global and of the view in columns of 5 rows.
	hints := [][2]string{{":", "command"}, {"?", "help"}, {"0", "all orgs"}, {"esc", "back"}, {"q", "quit"}}
	if t := a.top(); t != nil {
		hints = append(t.Hints(), hints...)
	}
	keyStyle := lipgloss.NewStyle().Foreground(ui.ColorAccent2).Bold(true)
	var cols []string
	for i := 0; i < len(hints); i += 5 {
		end := i + 5
		if end > len(hints) {
			end = len(hints)
		}
		var lines []string
		for _, h := range hints[i:end] {
			lines = append(lines, keyStyle.Render("<"+h[0]+">")+" "+label(h[1]))
		}
		cols = append(cols, lipgloss.NewStyle().PaddingRight(3).Render(strings.Join(lines, "\n")))
	}
	logo := lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).Render(
		"┏┳┓┏━┓╺┳╸╺┳╸┏━┓╻┏┓╻┏━┓╻\n┃┃┃┃ ┃ ┃  ┃ ┣━┫┃┃┗┫┣━┫┃\n╹ ╹┗━┛ ╹  ╹ ╹ ╹╹╹ ╹╹ ╹╹")
	hintsBlock := lipgloss.JoinHorizontal(lipgloss.Top, cols...)
	free := a.width - infoW - lipgloss.Width(logo)
	parts := []string{lipgloss.NewStyle().Width(infoW).Render(info)}
	if lipgloss.Width(hintsBlock) <= free {
		parts = append(parts, lipgloss.NewStyle().Width(free).Render(hintsBlock), logo)
	} else if lipgloss.Width(hintsBlock) <= a.width-infoW {
		parts = append(parts, hintsBlock)
	}
	return lipgloss.NewStyle().Height(headerHeight - 1).Render(lipgloss.JoinHorizontal(lipgloss.Top, parts...))
}

func (a *App) renderFooter() string {
	var lines []string
	if a.cmdMode {
		lines = append(lines, lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(ui.ColorAccent).Width(a.width).Render(a.cmd.View()))
	}
	if a.confirm != nil {
		lines = append(lines, lipgloss.NewStyle().Background(ui.ColorError).Foreground(lipgloss.Color("#FFFFFF")).
			Bold(true).Padding(0, 1).Render(a.confirm.prompt+" (y/N)"))
	}
	crumbStyle := lipgloss.NewStyle().Background(ui.ColorAccent).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 1)
	lastStyle := lipgloss.NewStyle().Background(ui.ColorAccent2).Foreground(lipgloss.Color("#000000")).Padding(0, 1)
	var crumbs []string
	for i, v := range a.stack {
		s := crumbStyle
		if i == len(a.stack)-1 {
			s = lastStyle
		}
		crumbs = append(crumbs, s.Render("<"+v.Name()+">"))
	}
	line := strings.Join(crumbs, " ")
	if a.flash != "" {
		s := ui.OKStyle
		if a.flashErr {
			s = ui.ErrorStyle
		}
		line += "  " + s.Render(truncate(a.flash, a.width-lipgloss.Width(line)-3))
	}
	lines = append(lines, line)
	return strings.Join(lines, "\n")
}

func (a *App) renderHelp(height int) string {
	key := lipgloss.NewStyle().Foreground(ui.ColorAccent2).Bold(true).Width(14).Render
	var res []string
	res = append(res, ui.TitleStyle.Render("Resources")+ui.MutedStyle.Render("  (:<name> [arg])"))
	for _, r := range Resources {
		res = append(res, key(r.Name)+fmt.Sprintf("%-34s ", strings.Join(r.Aliases, ","))+ui.MutedStyle.Render(r.Short))
	}
	res = append(res, key("pulse")+fmt.Sprintf("%-34s ", "pu,dash")+ui.MutedStyle.Render("Dashboard"))
	general := []string{ui.TitleStyle.Render("General")}
	for _, h := range [][2]string{
		{":", "command mode (tab completes)"}, {"/", "filter (regex)"}, {"esc", "back / clear filter"},
		{"enter", "select (orgs: scope, ctx: use)"}, {"d / y", "describe (YAML)"}, {"l", "logs (tasks)"},
		{"ctrl+d", "delete (confirm)"}, {"< >  !", "sort column / reverse"}, {"ctrl+r", "refresh"},
		{"0", "all organizations"}, {":org <name>", "scope (like a k8s namespace), :org lists"},
		{":ctx <name>", "switch context (profile)"}, {"q / ctrl+c", "back / quit"},
	} {
		general = append(general, key(h[0])+ui.MutedStyle.Render(h[1]))
	}
	out := lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().PaddingRight(4).Render(strings.Join(res, "\n")),
		strings.Join(general, "\n"))
	return centerTitle(" help ", a.width) + "\n" + lipgloss.NewStyle().Padding(1, 2).MaxHeight(height-1).Render(out)
}
