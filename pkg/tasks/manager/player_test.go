/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	executors "github.com/MottainaiCI/mottainai-server/pkg/tasks/executors"
)

type TestExecutor struct {
	Failed          bool
	ExitStatusFired bool
	SuccessCode     int
	Cleanup         bool
}

func (t *TestExecutor) Play(s string) (int, error) {
	if s == "foo" {
		return 0, nil
	}
	return 1, errors.New("Foo was not entered!")
}

func (t *TestExecutor) Setup(s string) error {
	if s == "foo" {
		return nil
	}
	return errors.New("Setup failed!")
}

func (t *TestExecutor) Clean() error {
	t.Cleanup = true

	return errors.New("Cleanup Fails")
}

func (t *TestExecutor) Close() error { return nil }

func (t *TestExecutor) ReportRaw(v ...interface{}) {}

func (t *TestExecutor) Fail(s string) {
	t.Failed = true
}
func (t *TestExecutor) Report(v ...interface{}) {

}
func (t *TestExecutor) Success(e int) {
	t.SuccessCode = e
}
func (t *TestExecutor) ExitStatus(i int) {
	t.ExitStatusFired = true
}

func TestPlayer(t *testing.T) {

	te := &TestExecutor{}

	player := &Player{TaskID: "foo"}

	i, err := player.Start(te)
	if err != nil {
		t.Error(err)
	}
	if !te.Cleanup {
		t.Error("Cleanup phase didn't fired")
	}
	if te.SuccessCode != 0 {
		t.Error("Player should have exited successfully")
	}

	player = &Player{TaskID: "bad"}

	i, err = player.Start(te)
	if !te.Cleanup {
		t.Error("Cleanup phase didn't fired")
	}
	if err.Error() != "Setup phase error: Setup failed!" {
		t.Error(err.Error())
	}

	if i != 1 {
		t.Error("Player didn't failed")
	}

}

func TestIncusExecutor(t *testing.T) {
	config := setting.NewConfig(nil)
	config.GetAgent().SupportedExecutors = []string{"lxd", "incus"}
	h := SupportedExecutors(config)
	for _, typ := range []string{"lxd", "incus"} {
		p, ok := h.Tasks[typ].(Handler)
		if !ok {
			t.Fatalf("executor %s not registered", typ)
		}
		_, e := p("t1", "n1")
		lx, ok := e.(*executors.LxdExecutor)
		if !ok {
			t.Fatalf("%s: unexpected executor %T", typ, e)
		}
		if typ == "incus" && lx.TaskType != executors.TaskTypeIncus {
			t.Fatalf("incus executor with type %q", lx.TaskType)
		}
	}
	if _, ok := GenDefaultTaskHandler(setting.NewConfig(nil)).Tasks["incus"]; !ok {
		t.Fatal("incus not in the default executors")
	}
}
