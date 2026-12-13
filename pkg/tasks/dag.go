/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"
	"sort"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	dag "github.com/heimdalr/dag"
)

// Pipelines with a DAG
//
// The field dag of a pipeline defines for every task the tasks that must
// end with success before it:
//
//	dag:
//	  build-amd64: []
//	  build-arm64: []
//	  test: [build-amd64, build-arm64]
//	  publish: [test]
//
// The server sends the roots (tasks without dependencies); the scheduler,
// at every cycle, sends the tasks whose dependencies ended with success
// and fails the tasks that depend (directly or not) on a failed task.
// For the agents a task of a DAG is a task like the others.

// IsDag returns true for the pipelines with a DAG.
func (p *Pipeline) IsDag() bool { return len(p.Dag) > 0 }

// BuildDAG returns the graph of the pipeline: an edge from every
// dependency to its task. It fails on unknown tasks and cycles.
func (p *Pipeline) BuildDAG() (*dag.DAG, error) {
	if len(p.Chain) > 0 || len(p.Group) > 0 || len(p.Chord) > 0 {
		return nil, fmt.Errorf("a pipeline with dag can't define chain, group or chord")
	}
	d := dag.NewDAG()
	names := make([]string, 0, len(p.Dag))
	for name, deps := range p.Dag {
		names = append(names, name)
		names = append(names, deps...)
	}
	sort.Strings(names)
	for _, n := range names {
		if _, ok := p.Tasks[n]; !ok {
			return nil, fmt.Errorf("task %s of the dag isn't defined", n)
		}
		if _, err := d.GetVertex(n); err == nil {
			continue
		}
		if err := d.AddVertexByID(n, n); err != nil {
			return nil, err
		}
	}
	for name, deps := range p.Dag {
		for _, dep := range deps {
			if dep == name {
				return nil, fmt.Errorf("the task %s depends on itself", name)
			}
			if err := d.AddEdge(dep, name); err != nil {
				return nil, fmt.Errorf("invalid dependency %s -> %s: %w", dep, name, err)
			}
		}
	}
	return d, nil
}

// ValidateDag checks the DAG of the pipeline (when defined).
func (p *Pipeline) ValidateDag() error {
	if !p.IsDag() {
		return nil
	}
	_, err := p.BuildDAG()
	return err
}

// DagRoots returns the tasks without dependencies (sorted).
func (p *Pipeline) DagRoots() ([]string, error) {
	d, err := p.BuildDAG()
	if err != nil {
		return nil, err
	}
	ans := []string{}
	for id := range d.GetRoots() {
		ans = append(ans, id)
	}
	sort.Strings(ans)
	return ans, nil
}

// DagStep is the next step of a DAG pipeline.
type DagStep struct {
	// Tasks waiting with all the dependencies ended with success.
	Ready []string
	// Tasks waiting that depend on a failed task.
	ToFail []string
	// All the tasks are ended (or will be failed).
	Completed bool
	// At least a task failed.
	Failed bool
}

func taskSucceeded(t Task) bool {
	return t.Status == setting.TASK_STATE_DONE && t.Result == setting.TASK_RESULT_SUCCESS
}

func taskFailed(t Task) bool {
	return t.Status == setting.TASK_STATE_STOPPED || t.Status == setting.TASK_STATE_ASK_STOP ||
		(t.Status == setting.TASK_STATE_DONE &&
			(t.Result == setting.TASK_RESULT_FAILED || t.Result == setting.TASK_RESULT_ERROR))
}

// NextDagStep calculates the tasks to send and to fail with the status
// of the tasks of the pipeline.
func (p *Pipeline) NextDagStep() (*DagStep, error) {
	d, err := p.BuildDAG()
	if err != nil {
		return nil, err
	}
	step := &DagStep{Ready: []string{}, ToFail: []string{}}

	toFail := map[string]bool{}
	for id := range d.GetVertices() {
		if !taskFailed(p.Tasks[id]) {
			continue
		}
		step.Failed = true
		desc, err := d.GetDescendants(id)
		if err != nil {
			return nil, err
		}
		for dID := range desc {
			if p.Tasks[dID].Status == setting.TASK_STATE_WAIT {
				toFail[dID] = true
			}
		}
	}

	completed := true
	for id := range d.GetVertices() {
		t := p.Tasks[id]
		switch {
		case toFail[id]:
			step.ToFail = append(step.ToFail, id)
		case taskSucceeded(t), taskFailed(t):
		case t.Status == setting.TASK_STATE_WAIT:
			completed = false
			parents, err := d.GetParents(id)
			if err != nil {
				return nil, err
			}
			ready := true
			for pID := range parents {
				if !taskSucceeded(p.Tasks[pID]) {
					ready = false
					break
				}
			}
			if ready {
				step.Ready = append(step.Ready, id)
			}
		default:
			// setup, running, ...
			completed = false
		}
	}
	sort.Strings(step.Ready)
	sort.Strings(step.ToFail)
	step.Completed = completed
	return step, nil
}
