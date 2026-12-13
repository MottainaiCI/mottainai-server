/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package webhook

import (
	"testing"

	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func TestTaskSerialization(t *testing.T) {
	wh := NewWebHook()
	if wh.HasTask() {
		t.Fatal("Task not present")
	}
	er := wh.SetTask(&task.Task{Source: "Test"})
	if er != nil {
		t.Fatal(er)
	}

	if !wh.HasTask() {
		t.Fatal("Task not present")
	}

	tas, err := wh.ReadTask()
	if err != nil {
		t.Fatal(err)
	}

	if tas.Source != "Test" {
		t.Fatal("Source not matching")
	}
}
