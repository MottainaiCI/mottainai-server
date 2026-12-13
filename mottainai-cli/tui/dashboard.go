/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tui

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
)

// taskInfo is the status of the tasks of a scope (GET /stats).
type taskInfo struct {
	Total    int            `json:"total"`
	ByStatus map[string]int `json:"by_status"`
	ByResult map[string]int `json:"by_result"`
	ByQueue  map[string]int `json:"by_queue"`
}

type dailyDay struct {
	Day            string  `json:"day"`
	Created        int     `json:"created"`
	Succeeded      int     `json:"succeeded"`
	Failed         int     `json:"failed"`
	Errored        int     `json:"errored"`
	Stopped        int     `json:"stopped"`
	AvgDurationSec float64 `json:"avg_duration_sec"`
	AvgWaitSec     float64 `json:"avg_wait_sec"`
}

type dailySummary struct {
	From      string     `json:"from"`
	To        string     `json:"to"`
	Created   int        `json:"created"`
	Completed int        `json:"completed"`
	Succeeded int        `json:"succeeded"`
	Failed    int        `json:"failed"`
	Errored   int        `json:"errored"`
	Stopped   int        `json:"stopped"`
	Days      []dailyDay `json:"days"`
}

type pulseData struct {
	info      *taskInfo
	daily     *dailySummary
	nodes     []Doc
	queues    []Doc
	instances []Doc
	errs      map[string]error
}

type pulseMsg struct {
	view int
	data pulseData
}

// DashboardView is the pulse of the server: tasks, history, nodes,
// queues and server instances.
type DashboardView struct {
	id      int
	data    pulseData
	loading bool
	updated time.Time
}

// NewDashboardView creates the dashboard.
func NewDashboardView() *DashboardView { return &DashboardView{id: nextViewID()} }

func (v *DashboardView) Name() string { return "pulse" }

func (v *DashboardView) load(e *Env) tea.Cmd {
	v.loading = true
	id, env := v.id, *e
	e = &env
	return func() tea.Msg {
		d := pulseData{errs: map[string]error{}}
		var mu sync.Mutex
		var wg sync.WaitGroup
		run := func(name string, fn func() error) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := fn(); err != nil {
					mu.Lock()
					d.errs[name] = err
					mu.Unlock()
				}
			}()
		}
		org := map[string]interface{}{":org": e.Org}
		run("info", func() error {
			var i taskInfo
			r, o := statsRoute("info"), map[string]interface{}(nil)
			if e.Org != "" {
				r, o = statsRoute("org_info"), org
			}
			err := e.Call(r, o, &i)
			mu.Lock()
			d.info = &i
			mu.Unlock()
			return err
		})
		run("daily", func() error {
			var s dailySummary
			from := time.Now().UTC().AddDate(0, 0, -29).Format("2006-01-02")
			o := map[string]interface{}{"from": from}
			r := statsRoute("daily")
			if e.Org != "" {
				r = statsRoute("org_daily")
				o[":org"] = e.Org
			}
			err := e.Call(r, o, &s)
			mu.Lock()
			d.daily = &s
			mu.Unlock()
			return err
		})
		run("nodes", func() error {
			var l []Doc
			var err error
			if e.Org != "" {
				l, err = list(e, orgRoute("node_show_all"), org)
			} else if e.User.IsAdmin() {
				l, err = list(e, nodeRoute("show_all"), nil)
			}
			mu.Lock()
			d.nodes = l
			mu.Unlock()
			return err
		})
		run("queues", func() error {
			rows, err := FindResource("queues").List(e, "")
			mu.Lock()
			for _, r := range rows {
				d.queues = append(d.queues, r.Raw)
			}
			mu.Unlock()
			return err
		})
		if e.User.IsAdmin() {
			run("instances", func() error {
				l, err := list(e, instanceRoute("show_all"), nil)
				mu.Lock()
				d.instances = l
				mu.Unlock()
				return err
			})
		}
		wg.Wait()
		return pulseMsg{view: id, data: d}
	}
}

func (v *DashboardView) Init(e *Env) tea.Cmd    { return v.load(e) }
func (v *DashboardView) Refresh(e *Env) tea.Cmd { return v.load(e) }
func (v *DashboardView) Capturing() bool        { return false }
func (v *DashboardView) Hints() [][2]string {
	return [][2]string{{":tasks", "tasks"}, {":no", "nodes"}, {":q", "queues"}, {"ctrl+r", "refresh"}}
}

func (v *DashboardView) Update(msg tea.Msg, a *App) (View, tea.Cmd) {
	switch msg := msg.(type) {
	case pulseMsg:
		if msg.view == v.id {
			v.data = msg.data
			v.loading = false
			v.updated = time.Now()
		}
	case tea.KeyPressMsg:
		if msg.String() == "esc" {
			return v, a.Pop()
		}
	}
	return v, nil
}

func (v *DashboardView) errOr(name string) string {
	if err := v.data.errs[name]; err != nil {
		return ui.ErrorStyle.Render(truncate(err.Error(), 60))
	}
	return ""
}

func (v *DashboardView) Render(width, height int) string {
	t := " pulse"
	if currentScope != "" {
		t += "[" + currentScope + "]"
	}
	if v.loading && v.updated.IsZero() {
		return centerTitle(t+" loading… ", width)
	}
	t += " " + ui.MutedStyle.Render("updated "+v.updated.Format("15:04:05")) + " "
	title := centerTitle(t, width)

	colW := (width - 2) / 2
	if width < 100 {
		colW = width - 2
	}
	inner := colW - 4
	d := v.data

	// KPIs
	var kpi strings.Builder
	if d.info != nil {
		running := d.info.ByStatus["running"] + d.info.ByStatus["setup"]
		waiting := d.info.ByStatus["waiting"]
		fmt.Fprintf(&kpi, "%s %d   %s %d   %s %d\n",
			ui.MutedStyle.Render("tasks"), d.info.Total,
			ui.InfoStyle.Render("running"), running, ui.WarnStyle.Render("waiting"), waiting)
	}
	if d.daily != nil {
		ko := d.daily.Failed + d.daily.Errored
		done := d.daily.Succeeded + ko
		rate := 0.0
		if done > 0 {
			rate = float64(d.daily.Succeeded) / float64(done)
		}
		fmt.Fprintf(&kpi, "%s %s\n", ui.MutedStyle.Render("success rate (30d)"), Gauge(rate, inner-26, ui.ColorOK))
		var avg, n float64
		var created []int
		for _, day := range d.daily.Days {
			created = append(created, day.Created)
			if day.AvgDurationSec > 0 {
				avg += day.AvgDurationSec
				n++
			}
		}
		if n > 0 {
			fmt.Fprintf(&kpi, "%s %s\n", ui.MutedStyle.Render("avg duration (30d)"),
				ui.Duration(time.Duration(avg/n*float64(time.Second))))
		}
		fmt.Fprintf(&kpi, "%s %s", ui.MutedStyle.Render("created/day     "), Sparkline(created, inner-17, ui.ColorAccent2))
	}
	kpiPanel := Panel("Overview", strings.TrimRight(kpi.String()+v.errOr("info")+v.errOr("daily"), "\n"), colW)

	// Status of the tasks
	var statusBody string
	if d.info != nil {
		statusBody = HBars(MapBars(d.info.ByStatus, 8, statusColor), inner)
		if len(d.info.ByResult) > 0 {
			statusBody += "\n" + ui.MutedStyle.Render("results") + "\n" + HBars(MapBars(d.info.ByResult, 6, statusColor), inner)
		}
	}
	statusPanel := Panel("Tasks by status", statusBody+v.errOr("info"), colW)

	// History
	var cols []Column
	if d.daily != nil {
		days := append([]dailyDay{}, d.daily.Days...)
		sort.Slice(days, func(i, j int) bool { return days[i].Day < days[j].Day })
		for _, day := range days {
			label := day.Day
			if len(label) >= 10 {
				label = label[5:10]
			}
			cols = append(cols, Column{Label: label, Segments: []Segment{
				{Value: day.Succeeded, Color: ui.ColorOK},
				{Value: day.Failed + day.Errored, Color: ui.ColorError},
				{Value: day.Stopped, Color: ui.ColorWarn},
			}})
		}
	}
	legend := ui.OKStyle.Render("■ succeeded ") + ui.ErrorStyle.Render("■ failed ") + ui.WarnStyle.Render("■ stopped")
	historyPanel := Panel("Completed tasks per day", StackedColumns(cols, 8, inner)+"\n"+legend+v.errOr("daily"), colW)

	// Nodes
	var nodesBody strings.Builder
	if len(d.nodes) > 0 {
		online := 0
		for _, n := range d.nodes {
			if nodeStatus(n) == "online" {
				online++
			}
		}
		fmt.Fprintf(&nodesBody, "%s %d   %s %d\n", ui.OKStyle.Render("online"), online,
			ui.ErrorStyle.Render("offline"), len(d.nodes)-online)
		sort.Slice(d.nodes, func(i, j int) bool { return str(d.nodes[i], "hostname") < str(d.nodes[j], "hostname") })
		for i, n := range d.nodes {
			if i == 6 {
				nodesBody.WriteString(ui.MutedStyle.Render(fmt.Sprintf("… %d more\n", len(d.nodes)-i)))
				break
			}
			st := nodeStatus(n)
			s, _ := ui.StatusStyle(st)
			fmt.Fprintf(&nodesBody, "%s %-*s %s\n", s.Render("●"), inner-12, truncate(str(n, "hostname"), inner-12),
				ui.MutedStyle.Render(ui.Age(str(n, "last_report"))))
		}
	} else if v.data.errs["nodes"] == nil {
		if currentScope == "" && !envIsAdmin {
			nodesBody.WriteString(ui.MutedStyle.Render("select an organization (:org <name>)"))
		} else {
			nodesBody.WriteString(ui.MutedStyle.Render("no agents"))
		}
	}
	nodesPanel := Panel("Agents", strings.TrimRight(nodesBody.String(), "\n")+v.errOr("nodes"), colW)

	// Queues
	waiting := map[string]int{}
	running := map[string]int{}
	for _, q := range d.queues {
		waiting[str(q, "name")] = count(q, "tasks_waiting")
		running[str(q, "name")] = count(q, "tasks_inprogress")
	}
	var qb string
	if len(d.queues) > 0 {
		qb = ui.MutedStyle.Render("waiting") + "\n" + HBars(MapBars(waiting, 5, func(string) colorT { return ui.ColorWarn }), inner) +
			"\n" + ui.MutedStyle.Render("running") + "\n" + HBars(MapBars(running, 5, func(string) colorT { return ui.ColorInfo }), inner)
	} else if v.data.errs["queues"] == nil {
		qb = ui.MutedStyle.Render("no queues")
	}
	queuesPanel := Panel("Queues", qb+v.errOr("queues"), colW)

	panels := []string{kpiPanel, statusPanel, historyPanel, nodesPanel, queuesPanel}

	// Server instances
	if envIsAdmin {
		var ib strings.Builder
		for i, in := range d.instances {
			if i == 6 {
				break
			}
			st := str(in, "status")
			s, _ := ui.StatusStyle(st)
			fmt.Fprintf(&ib, "%s %-*s %-8s %s\n", s.Render("●"), inner-24,
				truncate(str(in, "hostname")+" ("+joinList(in, "services")+")", inner-24), st,
				ui.MutedStyle.Render(ui.Age(str(in, "last_seen"))))
		}
		panels = append(panels, Panel("Server instances", strings.TrimRight(ib.String(), "\n")+v.errOr("instances"), colW))
	}

	var out string
	if colW == width-2 {
		out = lipgloss.JoinVertical(lipgloss.Left, panels...)
	} else {
		var left, right []string
		for i, p := range panels {
			if i%2 == 0 {
				left = append(left, p)
			} else {
				right = append(right, p)
			}
		}
		out = lipgloss.JoinHorizontal(lipgloss.Top,
			lipgloss.JoinVertical(lipgloss.Left, left...), " ",
			lipgloss.JoinVertical(lipgloss.Left, right...))
	}
	// Clip to the height.
	lines := strings.Split(out, "\n")
	if len(lines) > height-1 {
		lines = lines[:height-1]
	}
	return title + "\n" + strings.Join(lines, "\n")
}

// envIsAdmin is set by the app before the render.
var envIsAdmin bool
