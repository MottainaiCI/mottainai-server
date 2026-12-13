/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"reflect"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func dagPipeline() *Pipeline {
	tasks := map[string]Task{}
	for _, n := range []string{"a", "b", "test", "publish", "docs"} {
		tasks[n] = Task{Name: n, Status: setting.TASK_STATE_WAIT}
	}
	return &Pipeline{Tasks: tasks, Dag: map[string][]string{
		"a": {}, "b": {}, "docs": {},
		"test":    {"a", "b"},
		"publish": {"test"},
	}}
}

func setTask(p *Pipeline, name, status, result string) {
	t := p.Tasks[name]
	t.Status, t.Result = status, result
	p.Tasks[name] = t
}

func TestDagSteps(t *testing.T) {
	p := dagPipeline()
	if roots, err := p.DagRoots(); err != nil || !reflect.DeepEqual(roots, []string{"a", "b", "docs"}) {
		t.Fatalf("unexpected roots %v %v", roots, err)
	}
	step, _ := p.NextDagStep()
	if !reflect.DeepEqual(step.Ready, []string{"a", "b", "docs"}) || step.Completed {
		t.Fatalf("unexpected first step %+v", step)
	}

	setTask(p, "a", setting.TASK_STATE_DONE, setting.TASK_RESULT_SUCCESS)
	setTask(p, "b", setting.TASK_STATE_RUNNING, "")
	setTask(p, "docs", setting.TASK_STATE_RUNNING, "")
	step, _ = p.NextDagStep()
	if len(step.Ready) != 0 {
		t.Fatalf("test isn't ready until b ends: %+v", step)
	}

	setTask(p, "b", setting.TASK_STATE_DONE, setting.TASK_RESULT_SUCCESS)
	step, _ = p.NextDagStep()
	if !reflect.DeepEqual(step.Ready, []string{"test"}) {
		t.Fatalf("unexpected step %+v", step)
	}

	// test fails: publish is failed, docs continues.
	setTask(p, "test", setting.TASK_STATE_DONE, setting.TASK_RESULT_FAILED)
	step, _ = p.NextDagStep()
	if !reflect.DeepEqual(step.ToFail, []string{"publish"}) || !step.Failed || step.Completed {
		t.Fatalf("unexpected step after the failure %+v", step)
	}
	setTask(p, "publish", setting.TASK_STATE_DONE, setting.TASK_RESULT_FAILED)
	setTask(p, "docs", setting.TASK_STATE_DONE, setting.TASK_RESULT_SUCCESS)
	step, _ = p.NextDagStep()
	if !step.Completed {
		t.Fatalf("the pipeline is completed %+v", step)
	}
}

func TestDagValidation(t *testing.T) {
	p := dagPipeline()
	p.Dag["a"] = []string{"publish"}
	if err := p.ValidateDag(); err == nil {
		t.Fatal("expected error for a cycle")
	}
	p = dagPipeline()
	p.Dag["test"] = []string{"missing"}
	if err := p.ValidateDag(); err == nil {
		t.Fatal("expected error for an unknown task")
	}
	p = dagPipeline()
	p.Chain = []string{"a"}
	if err := p.ValidateDag(); err == nil {
		t.Fatal("expected error with chain and dag")
	}
	p = dagPipeline()
	if !p.IsTaskUsed("publish") || p.IsTaskUsed("other") {
		t.Fatal("unexpected IsTaskUsed")
	}
}
