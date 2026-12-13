/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// fakeServer answers the routes used by the TUI.
type fakeServer struct {
	mu      sync.Mutex
	calls   []string
	deleted []string
}

func (f *fakeServer) handler(t *testing.T) http.HandlerFunc {
	now := time.Now().UTC()
	ts := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	var days []map[string]interface{}
	for i := 29; i >= 0; i-- {
		days = append(days, map[string]interface{}{"day": now.AddDate(0, 0, -i).Format("2006-01-02"),
			"created": 10 + i%7, "succeeded": 8 + i%5, "failed": i % 3, "errored": i % 2, "stopped": i % 4,
			"avg_duration_sec": 120.0})
	}
	routes := map[string]interface{}{
		"GET /api/v1/auth/user": map[string]string{"id": "u1", "name": "admin", "is_admin": "yes"},
		"GET /api/v1/stats": map[string]interface{}{"total": 42,
			"by_status": map[string]int{"done": 30, "running": 5, "waiting": 7},
			"by_result": map[string]int{"success": 25, "failed": 3, "error": 2}},
		"GET /api/v1/stats/daily": map[string]interface{}{"created": 300, "succeeded": 250, "failed": 20, "errored": 5, "days": days},
		"GET /api/v1/nodes": []map[string]interface{}{
			{"ID": "n1", "hostname": "builder-01", "nodeid": "abc", "last_report": ts(time.Minute), "queues": map[string]int{"general": 2}, "concurrency": 2},
			{"ID": "n2", "hostname": "builder-02", "nodeid": "def", "last_report": ts(2 * time.Hour)},
		},
		"GET /api/v1/queues": []map[string]interface{}{
			{"qid": "q1", "name": "general", "tasks_waiting": []string{"t1", "t2", "t3"}, "tasks_inprogress": []string{"t4"}},
			{"qid": "q2", "name": "lxd", "tasks_waiting": []string{"t5"}, "tasks_inprogress": []string{}},
		},
		"GET /api/v1/instances": []map[string]interface{}{
			{"id": "i1", "hostname": "srv-01", "services": []string{"api", "files", "webhook"}, "status": "running", "version": "0.3.0", "pid": 10, "started_time": ts(3 * time.Hour), "last_seen": ts(10 * time.Second)},
			{"id": "i2", "hostname": "srv-02", "services": []string{"webhook"}, "status": "unreachable", "version": "0.3.0", "pid": 11, "started_time": ts(48 * time.Hour), "last_seen": ts(time.Hour)},
		},
		"GET /api/v1/tasks/search": map[string]interface{}{"total": 2, "tasks": []map[string]interface{}{
			{"ID": "t1", "name": "build pkg", "status": "done", "result": "success", "queue": "general", "node_id": "n1",
				"image": "debian:12", "created_time": ts(time.Hour), "start_time": ts(50 * time.Minute), "end_time": ts(40 * time.Minute), "output": "huge"},
			{"ID": "t2", "name": "test pkg", "status": "running", "queue": "lxd", "image": "alpine", "created_time": ts(5 * time.Minute), "start_time": ts(4 * time.Minute)},
		}},
		"GET /api/v1/orgs": map[string]interface{}{"items": []map[string]interface{}{{"id": "o1", "name": "acme"}},
			"total": 1, "page": 1, "page_size": 100},
		"GET /api/v1/orgs/acme/launchers": []map[string]interface{}{
			{"id": "l1", "name": "Deploy / prod", "organization": "acme", "type": "pipeline", "project": "web",
				"owner": "alice", "permission": "write",
				"last_run": map[string]interface{}{"time": ts(time.Hour), "by_name": "carol"}},
			{"id": "l2", "name": "lint", "organization": "acme", "type": "task", "project": "web",
				"owner": "alice", "permission": "read", "disabled": true},
		},
		"POST /api/v1/orgs/acme/launchers/Deploy / prod/run": map[string]string{"id": "r1", "pipeline_id": "p9"},
		"GET /api/v1/tasks/t2/output/stream/0":               "line 1\nline 2\n",
		"DELETE /api/v1/tasks/t1":                            map[string]string{"status": "ok"},
	}
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		f.mu.Lock()
		f.calls = append(f.calls, key)
		if r.Method == http.MethodDelete {
			f.deleted = append(f.deleted, r.URL.Path)
		}
		f.mu.Unlock()
		v, ok := routes[key]
		if !ok {
			if strings.Contains(key, "/output/stream/") {
				return
			}
			w.WriteHeader(404)
			fmt.Fprintf(w, `{"status":"ko","error":"no route %s"}`, key)
			return
		}
		if s, ok := v.(string); ok {
			w.Write([]byte(s))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
}

func newTestApp(t *testing.T) (*App, *fakeServer) {
	t.Helper()
	f := &fakeServer{}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	config := setting.NewConfig(nil)
	if err := config.Unmarshal(); err != nil {
		t.Fatal(err)
	}
	config.GetWeb().AppSubURL = "/"
	env := &Env{Config: config, Client: client.NewTokenClient(srv.URL, "tok", config),
		Context: "test", Server: srv.URL}
	if err := env.LoadUser(); err != nil {
		t.Fatal(err)
	}
	a := NewApp(env, Options{})
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 45})
	return a, f
}

// drive executes the commands (the ticks are skipped).
func drive(a *App, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(500 * time.Millisecond):
		return
	}
	switch m := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range m {
			drive(a, c)
		}
	default:
		if _, quit := msg.(tea.QuitMsg); quit {
			return
		}
		_, next := a.Update(msg)
		drive(a, next)
	}
}

func press(a *App, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "ctrl+d":
			msg = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		_, cmd := a.Update(msg)
		drive(a, cmd)
	}
}

func screen(a *App) string {
	s := a.View().Content
	if os.Getenv("TUI_SHOW") != "" {
		fmt.Println(s)
	}
	return ansi.Strip(s)
}

func TestDashboard(t *testing.T) {
	a, _ := newTestApp(t)
	drive(a, a.Init())
	s := screen(a)
	for _, want := range []string{"pulse", "Tasks by status", "Completed tasks per day", "builder-01",
		"Server instances", "srv-02", "general", "superadmin", "Context:", "test"} {
		if !strings.Contains(s, want) {
			t.Errorf("dashboard without %q:\n%s", want, s)
		}
	}
}

func TestTasksViewActions(t *testing.T) {
	a, f := newTestApp(t)
	drive(a, a.Init())
	press(a, ":", "t", "a", "s", "k", "s", "enter")
	s := screen(a)
	for _, want := range []string{"tasks[all][2]", "build pkg", "running", "STATUS"} {
		if !strings.Contains(s, want) {
			t.Errorf("tasks view without %q:\n%s", want, s)
		}
	}

	// Filter
	press(a, "/", "t", "e", "s", "t", "enter")
	if s := screen(a); strings.Contains(s, "build pkg") || !strings.Contains(s, "[1/2]") {
		t.Errorf("filter not applied:\n%s", s)
	}
	press(a, "esc")

	// Describe without the output
	press(a, "d")
	s = screen(a)
	if !strings.Contains(s, "describe tasks/t1") || !strings.Contains(s, "image: debian:12") || strings.Contains(s, "huge") {
		t.Errorf("unexpected describe:\n%s", s)
	}
	press(a, "esc")

	// Logs
	press(a, "down", "l")
	if s := screen(a); !strings.Contains(s, "line 2") {
		t.Errorf("logs not shown:\n%s", s)
	}
	press(a, "esc")

	// Delete with confirmation
	press(a, "g", "ctrl+d")
	if s := screen(a); !strings.Contains(s, "delete t1? (y/N)") {
		t.Errorf("no confirmation:\n%s", s)
	}
	press(a, "n")
	if len(f.deleted) != 0 {
		t.Fatalf("deleted without confirmation: %v", f.deleted)
	}
	press(a, "ctrl+d", "y")
	if len(f.deleted) != 1 || f.deleted[0] != "/api/v1/tasks/t1" {
		t.Fatalf("unexpected delete: %v", f.deleted)
	}
	if s := screen(a); !strings.Contains(s, "t1 deleted") {
		t.Errorf("no flash:\n%s", s)
	}

	// Read-only mode
	a.env.ReadOnly = true
	press(a, "ctrl+d")
	if s := screen(a); !strings.Contains(s, "read-only mode") {
		t.Errorf("read-only not enforced:\n%s", s)
	}
}

func TestResourcesAndHelp(t *testing.T) {
	a, _ := newTestApp(t)
	drive(a, a.Init())
	for cmd, want := range map[string]string{"no": "builder-02", "q": "general", "inst": "unreachable"} {
		press(a, ":")
		press(a, strings.Split(cmd, "")...)
		press(a, "enter")
		if s := screen(a); !strings.Contains(s, want) {
			t.Errorf(":%s without %q:\n%s", cmd, want, s)
		}
	}
	press(a, "?")
	if s := screen(a); !strings.Contains(s, "Resources") || !strings.Contains(s, "namespaces") {
		t.Errorf("no help:\n%s", s)
	}
	press(a, "x", ":", "b", "a", "d", "enter")
	if s := screen(a); !strings.Contains(s, "unknown command: bad") {
		t.Errorf("no error:\n%s", s)
	}
}

func TestScope(t *testing.T) {
	a, _ := newTestApp(t)
	drive(a, a.Init())
	press(a, ":", "o", "r", "g", " ", "a", "c", "m", "e", "enter")
	if a.env.Org != "acme" || !strings.Contains(screen(a), "Scope:   acme") {
		t.Fatalf("scope not set: %q", a.env.Org)
	}
	press(a, "0")
	if a.env.Org != "" {
		t.Fatalf("scope not cleared: %q", a.env.Org)
	}
	press(a, ":", "o", "r", "g", "enter")
	if l, ok := a.top().(*ListView); !ok || l.res.Name != "orgs" {
		t.Fatalf(":org without args must list the organizations")
	}
}

func TestLaunchers(t *testing.T) {
	a, f := newTestApp(t)
	drive(a, a.Init())
	press(a, ":", "l", "n", "enter")
	s := screen(a)
	for _, want := range []string{"launchers[all][2]", "Deploy / prod", "pipeline", "TYPE", "1h by carol", "disabled"} {
		if !strings.Contains(s, want) {
			t.Errorf("launchers view without %q:\n%s", want, s)
		}
	}
	// Run with confirmation: the name is escaped in the path.
	press(a, "r")
	if s := screen(a); !strings.Contains(s, "run Deploy / prod? (y/N)") {
		t.Fatalf("no confirmation:\n%s", s)
	}
	press(a, "y")
	if s := screen(a); !strings.Contains(s, "Deploy / prod: pipeline p9 started") {
		t.Errorf("no result:\n%s", s)
	}
	found := false
	for _, c := range f.calls {
		if c == "POST /api/v1/orgs/acme/launchers/Deploy / prod/run" {
			found = true
		}
	}
	if !found {
		t.Errorf("run not called: %v", f.calls)
	}
}

func TestFindResource(t *testing.T) {
	for alias, name := range map[string]string{"t": "tasks", "no": "nodes", "ns": "namespaces", "ctx": "contexts", "inst": "instances", "ln": "launchers"} {
		if r := FindResource(alias); r == nil || r.Name != name {
			t.Errorf("%s: %v", alias, r)
		}
	}
}
