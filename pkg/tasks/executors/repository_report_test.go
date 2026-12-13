/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"strings"
	"testing"

	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

type sentCall struct {
	kind string
	body map[string]interface{}
}

func testRepoReporter(repoID string, sendErr error) (*repoReporter, *[]sentCall, *[]string) {
	calls := &[]sentCall{}
	logs := &[]string{}
	r := &repoReporter{
		repoID: repoID, taskID: "t1", tool: "opentofu", action: "plan",
		send: func(kind string, body map[string]interface{}) error {
			*calls = append(*calls, sentCall{kind, body})
			return sendErr
		},
		log:  func(s string) { *logs = append(*logs, s) },
		mask: func(s string) string { return strings.ReplaceAll(s, "TOPSECRET", "*****") },
	}
	return r, calls, logs
}

func TestRepoReporterNoRepository(t *testing.T) {
	r, calls, _ := testRepoReporter("", nil)
	r.Event(repository.EventStarted, "x", nil)
	r.Report("text", nil, "x")
	r.State(iacState{Status: repository.StateSuccess})
	if len(*calls) != 0 {
		t.Errorf("calls without repository: %v", *calls)
	}
	var nilRep *repoReporter
	if nilRep.enabled() {
		t.Error("nil reporter enabled")
	}
}

func TestRepoReporterCalls(t *testing.T) {
	r, calls, logs := testRepoReporter("r1", nil)
	r.Event(repository.EventCompleted, "done with TOPSECRET", map[string]interface{}{"add": 1})
	r.Report("text", map[string]int{"add": 1}, "plan TOPSECRET")
	r.State(iacState{
		Status: repository.StateSuccess, Commit: "abc",
		Outputs:   map[string]interface{}{"pw": "TOPSECRET", "l": []interface{}{"TOPSECRET", 1.0}},
		Resources: []repository.Resource{{Address: "a.b"}},
	})
	if len(*calls) != 3 || len(*logs) != 0 {
		t.Fatalf("calls %v logs %v", *calls, *logs)
	}
	ev := (*calls)[0]
	if ev.kind != "event" || ev.body["type"] != "completed" || ev.body["action"] != "plan" ||
		ev.body["message"] != "done with *****" || ev.body["data"] == nil {
		t.Errorf("event %+v", ev)
	}
	rp := (*calls)[1]
	if rp.kind != "report" || rp.body["format"] != "text" || rp.body["content"] != "plan *****" || rp.body["summary"] == nil {
		t.Errorf("report %+v", rp)
	}
	st := (*calls)[2]
	outs := st.body["outputs"].(map[string]interface{})
	if st.kind != "state" || st.body["status"] != "success" || st.body["commit"] != "abc" ||
		outs["pw"] != "*****" || outs["l"].([]interface{})[0] != "*****" {
		t.Errorf("state %+v", st)
	}
	if _, ok := st.body["summary"]; ok {
		t.Error("empty summary sent")
	}
}

func TestRepoReporterErrorsLogged(t *testing.T) {
	r, calls, logs := testRepoReporter("r1", errors.New("boom"))
	r.Event(repository.EventStarted, "x", nil)
	if len(*calls) != 1 || len(*logs) != 1 || !strings.Contains((*logs)[0], "boom") {
		t.Errorf("calls %v logs %v", *calls, *logs)
	}
}

func TestTruncateReport(t *testing.T) {
	if truncateReport("short", 100) != "short" {
		t.Error("short content changed")
	}
	s := strings.Repeat("a", 500) + strings.Repeat("z", 500)
	out := truncateReport(s, 200)
	if len(out) != 200 || !strings.HasPrefix(out, "aaa") || !strings.HasSuffix(out, "zzz") ||
		!strings.Contains(out, "truncated 800 bytes") {
		t.Errorf("truncated %d %q", len(out), out)
	}
	if len(truncateReport(s, 5)) != 5 {
		t.Error("tiny max")
	}
}

func TestRepoRelPathAndSplit(t *testing.T) {
	for in, want := range map[string]string{"a/b": "a/b", "./a//b/": "a/b", "": ""} {
		if got, err := repoRelPath("x", in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"..", "../a", "/a", "a/../../b"} {
		if _, err := repoRelPath("x", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if l := splitList(" a, ,b ,"); len(l) != 2 || l[0] != "a" || l[1] != "b" {
		t.Errorf("split %v", l)
	}
}

func TestActionOf(t *testing.T) {
	if a, err := actionOf(&tasks.Task{}, repository.ToolOpenTofu); err != nil || a != "plan" {
		t.Errorf("default action %q %v", a, err)
	}
	if a, err := actionOf(&tasks.Task{Action: "deploy"}, repository.ToolLxdCompose); err != nil || a != "deploy" {
		t.Errorf("deploy %q %v", a, err)
	}
	if _, err := actionOf(&tasks.Task{Action: "destroy"}, repository.ToolSshCompose); err == nil {
		t.Error("destroy accepted by ssh-compose")
	}
}

func TestBoundedBufferAndExitCode(t *testing.T) {
	b := &boundedBuffer{max: 4}
	b.Write([]byte("ab"))
	b.Write([]byte("cdef"))
	if b.buf.String() != "abcd" || !b.truncated {
		t.Errorf("buffer %q %v", b.buf.String(), b.truncated)
	}
	err := error(&iacExitError{Cmd: "tofu apply", Code: 3})
	if exitCode(err) != 3 || errIfNotExit(err) != nil {
		t.Error("exit error")
	}
	other := errors.New("docker down")
	if exitCode(other) != 1 || errIfNotExit(other) != other {
		t.Error("other error")
	}
	if _, _, ok := stopResult(other); ok {
		t.Error("stop result of other error")
	}
	if res, _, ok := stopResult(&errIaCStopped{result: 0, err: errors.New(ABORT_EXECUTION_ERROR)}); !ok || res != 0 {
		t.Error("stop result")
	}
}

func TestCheckoutCommitMissing(t *testing.T) {
	if checkoutCommit("") != "" || checkoutCommit(t.TempDir()) != "" {
		t.Error("commit of a non repository")
	}
}
