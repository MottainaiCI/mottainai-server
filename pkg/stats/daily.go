/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package stats computes the daily statistics of the tasks.
package stats

import (
	"encoding/json"
	"sort"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// DayLayout is the format of the day used as document id.
const DayLayout = "2006-01-02"

// TaskTimeLayout is the format of the task timestamps.
const TaskTimeLayout = "20060102150405"

// DailyTaskStats contains the statistics of the tasks of a day (UTC).
//
//   - Created: tasks created during the day.
//   - Started: tasks started during the day.
//   - Completed: tasks ended during the day, split by result.
//   - Running/Waiting: tasks created during the day still in that state.
//   - Durations are calculated on the completed tasks.
type DailyTaskStats struct {
	ID  string `json:"id"`
	Day string `json:"day"`
	// Scope of the statistics: platform, org (id of the organization)
	// or user (id of the owner of the tasks).
	Scope   string `json:"scope"`
	ScopeID string `json:"scope_id,omitempty"`

	Created   int `json:"created"`
	Started   int `json:"started"`
	Completed int `json:"completed"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Errored   int `json:"errored"`
	Stopped   int `json:"stopped"`
	Running   int `json:"running"`
	Waiting   int `json:"waiting"`

	AvgDurationSec float64 `json:"avg_duration_sec"`
	MaxDurationSec float64 `json:"max_duration_sec"`
	// Average time between creation and start of the tasks started
	// during the day.
	AvgWaitSec float64 `json:"avg_wait_sec"`

	CreatedByQueue   map[string]int `json:"created_by_queue"`
	CreatedByProject map[string]int `json:"created_by_project"`
	CompletedByNode  map[string]int `json:"completed_by_node"`
	CompletedByOwner map[string]int `json:"completed_by_owner"`

	UpdatedTime string `json:"updated_time"`
}

// Scopes of the statistics.
const (
	ScopePlatform = "platform"
	ScopeOrg      = "org"
	ScopeUser     = "user"
)

// Query selects the statistics of a scope.
type Query struct {
	Scope   string
	ScopeID string
	From    string
	To      string
}

// DocID returns the id of the document: <scope>:<scope id>:<day>.
func (s *DailyTaskStats) DocID() string {
	scope := s.Scope
	if scope == "" {
		scope = ScopePlatform
	}
	return scope + ":" + s.ScopeID + ":" + s.Day
}

func NewDailyTaskStats(day string) *DailyTaskStats {
	return NewScopedDailyTaskStats(ScopePlatform, "", day)
}

// NewScopedDailyTaskStats creates the statistics of a day of a scope.
func NewScopedDailyTaskStats(scope, scopeID, day string) *DailyTaskStats {
	return &DailyTaskStats{
		Scope:            scope,
		ScopeID:          scopeID,
		Day:              day,
		CreatedByQueue:   map[string]int{},
		CreatedByProject: map[string]int{},
		CompletedByNode:  map[string]int{},
		CompletedByOwner: map[string]int{},
	}
}

// NewFromMap converts the document returned by the database.
func NewFromMap(m map[string]interface{}) DailyTaskStats {
	var ans DailyTaskStats
	data, err := json.Marshal(m)
	if err == nil {
		json.Unmarshal(data, &ans)
	}
	if ans.Scope == "" {
		ans.Scope = ScopePlatform
	}
	return ans
}

// ToMap returns the document to store. The id is the day.
func (s *DailyTaskStats) ToMap() map[string]interface{} {
	ans := map[string]interface{}{}
	data, err := json.Marshal(s)
	if err == nil {
		json.Unmarshal(data, &ans)
	}
	delete(ans, "id")
	return ans
}

func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(TaskTimeLayout, s)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// Day returns the day of the time in input.
func Day(t time.Time) string { return t.UTC().Format(DayLayout) }

// Days returns the days between from and to (included).
func Days(from, to time.Time) []string {
	ans := []string{}
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		ans = append(ans, Day(d))
	}
	return ans
}

// Since returns the task timestamp of the first second of the day of
// `days` days ago, used to select the tasks to process.
func Since(now time.Time, days int) time.Time {
	now = now.UTC()
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return d.AddDate(0, 0, -days)
}

// Compute calculates the statistics of the days in input from the
// tasks. Every day in input is returned, also if without tasks, so
// stale documents are overwritten.
func Compute(list []tasks.Task, days []string, now time.Time) map[string]*DailyTaskStats {
	ans := make(map[string]*DailyTaskStats, len(days))
	for _, d := range days {
		ans[d] = NewDailyTaskStats(d)
	}

	durations := map[string][]float64{}
	waits := map[string][]float64{}

	for _, t := range list {
		created, hasCreated := parseTime(t.CreatedTime)
		started, hasStarted := parseTime(t.StartTime)
		ended, hasEnded := parseTime(t.EndTime)

		if hasCreated {
			if s, ok := ans[Day(created)]; ok {
				s.Created++
				q := t.Queue
				if q == "" {
					q = "default"
				}
				s.CreatedByQueue[q]++
				if t.ProjectID != "" {
					s.CreatedByProject[t.ProjectID]++
				}
				switch t.Status {
				case setting.TASK_STATE_RUNNING, setting.TASK_STATE_SETUP:
					s.Running++
				case setting.TASK_STATE_WAIT:
					s.Waiting++
				}
			}
		}

		if hasStarted {
			if s, ok := ans[Day(started)]; ok {
				s.Started++
				if hasCreated && !started.Before(created) {
					waits[s.Day] = append(waits[s.Day], started.Sub(created).Seconds())
				}
			}
		}

		// A task is completed when it has an end time and it isn't
		// running anymore.
		if hasEnded && (t.Status == setting.TASK_STATE_DONE || t.Status == setting.TASK_STATE_STOPPED) {
			if s, ok := ans[Day(ended)]; ok {
				s.Completed++
				switch {
				case t.Status == setting.TASK_STATE_STOPPED:
					s.Stopped++
				case t.Result == setting.TASK_RESULT_SUCCESS:
					s.Succeeded++
				case t.Result == setting.TASK_RESULT_FAILED:
					s.Failed++
				case t.Result == setting.TASK_RESULT_ERROR:
					s.Errored++
				}
				if t.Node != "" {
					s.CompletedByNode[t.Node]++
				}
				if t.Owner != "" {
					s.CompletedByOwner[t.Owner]++
				}
				if hasStarted && !ended.Before(started) {
					durations[s.Day] = append(durations[s.Day], ended.Sub(started).Seconds())
				}
			}
		}
	}

	updated := now.UTC().Format(time.RFC3339)
	for d, s := range ans {
		s.AvgDurationSec, s.MaxDurationSec = avgMax(durations[d])
		s.AvgWaitSec, _ = avgMax(waits[d])
		s.UpdatedTime = updated
	}

	return ans
}

// ComputeScoped calculates the statistics of the days for the whole
// platform, for every organization (orgOf maps the project of the task
// to its organization) and for every owner of the tasks. Organizations
// and users without tasks in the window aren't returned.
func ComputeScoped(list []tasks.Task, days []string, now time.Time, orgOf func(projectID string) string) []*DailyTaskStats {
	byOrg := map[string][]tasks.Task{}
	byUser := map[string][]tasks.Task{}
	for _, t := range list {
		if org := orgOf(t.ProjectID); org != "" {
			byOrg[org] = append(byOrg[org], t)
		}
		if t.Owner != "" {
			byUser[t.Owner] = append(byUser[t.Owner], t)
		}
	}

	ans := []*DailyTaskStats{}
	add := func(scope, id string, l []tasks.Task) {
		for _, s := range Compute(l, days, now) {
			s.Scope, s.ScopeID = scope, id
			s.ID = s.DocID()
			if scope == ScopeUser {
				// The statistics of an user don't expose the other users.
				s.CompletedByOwner = map[string]int{}
			}
			ans = append(ans, s)
		}
	}
	add(ScopePlatform, "", list)
	for org, l := range byOrg {
		add(ScopeOrg, org, l)
	}
	for u, l := range byUser {
		add(ScopeUser, u, l)
	}
	return ans
}

func avgMax(values []float64) (float64, float64) {
	if len(values) == 0 {
		return 0, 0
	}
	var sum, max float64
	for _, v := range values {
		sum += v
		if v > max {
			max = v
		}
	}
	return sum / float64(len(values)), max
}

// Summary aggregates a range of days.
type Summary struct {
	From      string           `json:"from"`
	To        string           `json:"to"`
	Created   int              `json:"created"`
	Completed int              `json:"completed"`
	Succeeded int              `json:"succeeded"`
	Failed    int              `json:"failed"`
	Errored   int              `json:"errored"`
	Stopped   int              `json:"stopped"`
	Days      []DailyTaskStats `json:"days"`
}

// Summarize sorts the days and calculates the totals.
func Summarize(from, to string, days []DailyTaskStats) *Summary {
	sort.Slice(days, func(i, j int) bool { return days[i].Day < days[j].Day })
	ans := &Summary{From: from, To: to, Days: days}
	for _, d := range days {
		ans.Created += d.Created
		ans.Completed += d.Completed
		ans.Succeeded += d.Succeeded
		ans.Failed += d.Failed
		ans.Errored += d.Errored
		ans.Stopped += d.Stopped
	}
	return ans
}
