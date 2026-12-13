/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	progress "charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
)

// maxVisibleTransfers is the max number of bars shown together.
const maxVisibleTransfers = 8

// Transfers shows the progress of the uploads and downloads of a
// command: a bar for every active transfer, a summary line for every
// completed transfer and the totals. When the stdout isn't a terminal
// only the summary lines are printed.
type Transfers struct {
	// Filter drops the log lines that return true (e.g. the messages
	// already represented by the bars).
	Filter func(line string) bool

	title string
	plain bool
	out   io.Writer
	start time.Time

	prog *tea.Program
	done chan struct{}
	once sync.Once

	files  atomic.Int64
	failed atomic.Int64
	bytes  atomic.Int64
	ids    atomic.Int64
}

// NewTransfers starts the progress view of the transfers.
func NewTransfers(title string) *Transfers {
	t := &Transfers{title: title, out: os.Stdout, start: time.Now(),
		plain: !IsTerminal() || os.Getenv("MOTTAINAI_CLI_NO_PROGRESS") != ""}
	if t.plain {
		return t
	}
	t.done = make(chan struct{})
	t.prog = tea.NewProgram(newTransferModel(t), tea.WithInput(nil), tea.WithOutput(os.Stdout))
	go func() {
		defer close(t.done)
		if _, err := t.prog.Run(); errors.Is(err, tea.ErrInterrupted) {
			os.Exit(130)
		}
	}()
	return t
}

// Attach sets the progress trackers and the logger of the client.
func (t *Transfers) Attach(c client.HttpClient) {
	c.SetProgress(t.Track)
	c.SetLogger(t.Log)
}

// Log prints a message above the bars (a line at a time).
func (t *Transfers) Log(msg string) {
	for _, line := range strings.Split(strings.TrimRight(msg, "\n"), "\n") {
		if strings.TrimSpace(line) == "" || (t.Filter != nil && t.Filter(line)) {
			continue
		}
		if t.plain {
			fmt.Fprintln(t.out, line)
			continue
		}
		t.prog.Send(logMsg(MutedStyle.Render(line)))
	}
}

// Writer returns a writer that logs every line above the bars.
func (t *Transfers) Writer() io.Writer { return &lineWriter{t: t} }

// Track creates the tracker of a transfer (client.ProgressFactory).
func (t *Transfers) Track(op, name string, total int64) client.Progress {
	it := &transferItem{id: t.ids.Add(1), op: op, name: name, total: total,
		start: time.Now(), parent: t}
	if !t.plain {
		t.prog.Send(startMsg{it})
	}
	return it
}

// Close stops the progress view and prints the totals.
func (t *Transfers) Close() {
	t.once.Do(func() {
		if !t.plain {
			t.prog.Send(quitMsg{})
			<-t.done
		}
		if n := t.files.Load() + t.failed.Load(); n > 0 {
			lipgloss.Fprintln(t.out, t.Summary())
		}
	})
}

// Summary returns the totals of the transfers.
func (t *Transfers) Summary() string {
	elapsed := time.Since(t.start)
	s := fmt.Sprintf("%d transferred, %s in %s (%s)", t.files.Load(),
		Bytes(t.bytes.Load()), Duration(elapsed), Rate(t.bytes.Load(), elapsed))
	if f := t.failed.Load(); f > 0 {
		return TitleStyle.Render(t.title) + " " + s + ", " + ErrorStyle.Render(fmt.Sprintf("%d failed", f))
	}
	return TitleStyle.Render(t.title) + " " + s
}

type transferItem struct {
	id     int64
	op     string
	name   string
	total  int64
	start  time.Time
	cur    atomic.Int64
	ended  atomic.Bool
	parent *Transfers
}

func (i *transferItem) Add(n int64) { i.cur.Add(n) }

func (i *transferItem) Done(err error) {
	if i.ended.Swap(true) {
		return
	}
	t := i.parent
	if err != nil {
		t.failed.Add(1)
	} else {
		t.files.Add(1)
		t.bytes.Add(i.cur.Load())
	}
	line := i.summary(err)
	if t.plain {
		lipgloss.Fprintln(t.out, line)
		return
	}
	t.prog.Send(doneMsg{item: i, line: line})
}

func (i *transferItem) arrow() string {
	if i.op == client.ProgressUpload {
		return "↑"
	}
	return "↓"
}

func (i *transferItem) summary(err error) string {
	elapsed := time.Since(i.start)
	if err != nil {
		return ErrorStyle.Render("✗ "+i.arrow()) + " " + i.name + " " + ErrorStyle.Render(err.Error())
	}
	return OKStyle.Render("✓ "+i.arrow()) + " " + i.name + " " +
		MutedStyle.Render(fmt.Sprintf("%s in %s (%s)", Bytes(i.cur.Load()), Duration(elapsed), Rate(i.cur.Load(), elapsed)))
}

type (
	startMsg struct{ item *transferItem }
	doneMsg  struct {
		item *transferItem
		line string
	}
	logMsg  string
	quitMsg struct{}
	tickMsg time.Time
)

type transferModel struct {
	t     *Transfers
	items []*transferItem
	bar   progress.Model
	width int
	frame int
}

func newTransferModel(t *Transfers) *transferModel {
	return &transferModel{t: t, width: 100,
		bar: progress.New(progress.WithColors(ColorAccent, ColorAccent2), progress.WithoutPercentage())}
}

func tick() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *transferModel) Init() tea.Cmd { return tick() }

func (m *transferModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case startMsg:
		m.items = append(m.items, msg.item)
	case doneMsg:
		for idx, it := range m.items {
			if it == msg.item {
				m.items = append(m.items[:idx], m.items[idx+1:]...)
				break
			}
		}
		return m, tea.Println(msg.line)
	case logMsg:
		return m, tea.Println(string(msg))
	case tickMsg:
		m.frame++
		return m, tick()
	case quitMsg:
		m.items = nil
		return m, tea.Quit
	}
	return m, nil
}

func (m *transferModel) View() tea.View {
	if len(m.items) == 0 {
		return tea.NewView("")
	}
	var b strings.Builder
	t := m.t
	elapsed := time.Since(t.start)
	var active int64
	for _, it := range m.items {
		active += it.cur.Load()
	}
	b.WriteString(TitleStyle.Render(t.title) + " " + MutedStyle.Render(fmt.Sprintf(
		"%d active • %d done • %s • %s", len(m.items), t.files.Load(),
		Bytes(t.bytes.Load()+active), Rate(t.bytes.Load()+active, elapsed))))
	if f := t.failed.Load(); f > 0 {
		b.WriteString(" " + ErrorStyle.Render(fmt.Sprintf("• %d failed", f)))
	}
	b.WriteString("\n")

	nameW := m.width / 3
	if nameW < 12 {
		nameW = 12
	}
	barW := m.width - nameW - 40
	if barW < 10 {
		barW = 10
	}
	m.bar.SetWidth(barW)
	for idx, it := range m.items {
		if idx == maxVisibleTransfers {
			b.WriteString(MutedStyle.Render(fmt.Sprintf("  … and %d more\n", len(m.items)-idx)))
			break
		}
		cur := it.cur.Load()
		el := time.Since(it.start)
		name := truncateLeft(it.name, nameW)
		var bar, info string
		if it.total > 0 {
			pct := float64(cur) / float64(it.total)
			bar = m.bar.ViewAs(pct)
			info = fmt.Sprintf("%3.0f%% %s/%s %s", pct*100, Bytes(cur), Bytes(it.total), Rate(cur, el))
		} else {
			bar = pulse(barW, m.frame)
			info = fmt.Sprintf("%s %s", Bytes(cur), Rate(cur, el))
		}
		fmt.Fprintf(&b, "%s %-*s %s %s\n", InfoStyle.Render(it.arrow()), nameW, name, bar, MutedStyle.Render(info))
	}
	return tea.NewView(strings.TrimRight(b.String(), "\n"))
}

// pulse is the bar of the transfers with unknown size.
func pulse(width, frame int) string {
	const size = 6
	if width <= size {
		return strings.Repeat("░", width)
	}
	pos := frame % (2 * (width - size))
	if pos >= width-size {
		pos = 2*(width-size) - pos
	}
	return MutedStyle.Render(strings.Repeat("░", pos)) +
		lipgloss.NewStyle().Foreground(ColorAccent2).Render(strings.Repeat("█", size)) +
		MutedStyle.Render(strings.Repeat("░", width-size-pos))
}

// truncateLeft keeps the end of the string (the file name).
func truncateLeft(s string, w int) string {
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	return "…" + string(r[len(r)-w+1:])
}

// lineWriter logs every complete line.
type lineWriter struct {
	t   *Transfers
	mu  sync.Mutex
	buf []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		idx := strings.IndexByte(string(w.buf), '\n')
		if idx < 0 {
			break
		}
		w.t.Log(string(w.buf[:idx]))
		w.buf = w.buf[idx+1:]
	}
	return len(p), nil
}
