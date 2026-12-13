/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package stats

import (
	"testing"

	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

func task(status, result, created, started, ended string) tasks.Task {
	return tasks.Task{Status: status, Result: result, CreatedTime: created,
		StartTime: started, EndTime: ended, Queue: "q1", Node: "n1", Owner: "u1", ProjectID: "p1"}
}

func TestCompute(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	list := []tasks.Task{
		// created and completed on 12-05, 60s of run, 10s of wait
		task("done", "success", "20261205100000", "20261205100010", "20261205100110"),
		// created on 12-05, completed on 12-06 with failure
		task("done", "failed", "20261205230000", "20261205235900", "20261206000100"),
		// error on 12-06
		task("done", "error", "20261206080000", "20261206080000", "20261206080030"),
		// still waiting
		task("waiting", "none", "20261206090000", "", ""),
		// stopped
		task("stopped", "none", "20261206090000", "20261206090001", "20261206090002"),
		// older than the window
		task("done", "success", "20261101000000", "20261101000000", "20261101000100"),
	}

	days := Days(Since(now, 1), now)
	if len(days) != 2 || days[0] != "2026-12-05" || days[1] != "2026-12-06" {
		t.Fatalf("unexpected days %v", days)
	}

	res := Compute(list, days, now)
	d5, d6 := res["2026-12-05"], res["2026-12-06"]

	if d5.Created != 2 || d5.Started != 2 || d5.Completed != 1 || d5.Succeeded != 1 {
		t.Fatalf("unexpected 12-05 %+v", d5)
	}
	if d5.AvgDurationSec != 60 || d5.MaxDurationSec != 60 {
		t.Fatalf("unexpected durations %+v", d5)
	}
	if d5.AvgWaitSec != (10+3540)/2.0 {
		t.Fatalf("unexpected wait %v", d5.AvgWaitSec)
	}
	if d6.Created != 3 || d6.Completed != 3 || d6.Failed != 1 || d6.Errored != 1 ||
		d6.Stopped != 1 || d6.Waiting != 1 {
		t.Fatalf("unexpected 12-06 %+v", d6)
	}
	if d6.CompletedByNode["n1"] != 3 || d5.CreatedByQueue["q1"] != 2 || d5.CreatedByProject["p1"] != 2 {
		t.Fatalf("unexpected maps %+v", d6)
	}

	m := d6.ToMap()
	if _, ok := m["id"]; ok {
		t.Fatal("id must not be stored")
	}
	back := NewFromMap(m)
	if back.Day != "2026-12-06" || back.Failed != 1 {
		t.Fatalf("unexpected round trip %+v", back)
	}
}

type fakeStore struct {
	since string
	docs  map[string]DailyTaskStats
	list  []tasks.Task
}

func (f *fakeStore) GetTasksSince(since string) ([]tasks.Task, error) {
	f.since = since
	return f.list, nil
}

func (f *fakeStore) UpsertTaskStatsDaily(s *DailyTaskStats) error {
	f.docs[s.DocID()] = *s
	return nil
}

func (f *fakeStore) GetTaskStatsDaily(q Query) ([]DailyTaskStats, error) {
	return nil, nil
}

func (f *fakeStore) AllProjects() []project.Project {
	return []project.Project{{ID: "p1", OrgID: "o1"}}
}

func TestCollector(t *testing.T) {
	config := setting.NewConfig(nil)
	config.Unmarshal()
	config.GetStats().HistoryDays = 10
	config.GetStats().LookbackDays = 2

	store := &fakeStore{docs: map[string]DailyTaskStats{},
		list: []tasks.Task{task("done", "success", "20261206100000", "20261206100010", "20261206100110")}}
	c := NewCollector(config, nil, store)
	c.Now = func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) }

	n, err := c.Collect()
	if err != nil || n != 10 || store.since != "20261127000000" {
		t.Fatalf("first run: %d %v %s", n, err, store.since)
	}
	n, err = c.Collect()
	if err != nil || n != 2 || store.since != "20261205000000" {
		t.Fatalf("second run: %d %v %s", n, err, store.since)
	}
	if store.docs["platform::2026-12-06"].Succeeded != 1 {
		t.Fatalf("unexpected doc %+v", store.docs["platform::2026-12-06"])
	}
	// Statistics of the organization of the project and of the owner.
	if store.docs["org:o1:2026-12-06"].Succeeded != 1 || store.docs["user:u1:2026-12-06"].Succeeded != 1 {
		t.Fatalf("unexpected scoped docs %+v", store.docs)
	}

	if _, err := config.GetStats().GetInterval(); err != nil {
		t.Fatal(err)
	}
}
