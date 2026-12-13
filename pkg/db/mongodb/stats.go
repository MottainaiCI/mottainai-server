/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	stats "github.com/MottainaiCI/mottainai-server/pkg/stats"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func setStatsID(s *stats.DailyTaskStats, id string) {
	s.ID = id
	if s.Day == "" {
		s.Day = id
	}
}

func (d *Database) IndexTaskStats() {
	d.AddIndex(TaskColl, []string{"created_time"})
	d.AddIndex(TaskColl, []string{"start_time"})
	d.AddIndex(TaskColl, []string{"end_time"})
	d.AddIndex(TaskStatsColl, []string{"day"})
	d.AddIndex(TaskStatsColl, []string{"scope", "scope_id", "day"})
}

// GetTasksSince returns the tasks created, started or ended after the
// timestamp in input (format 20060102150405). The timestamps are
// strings with a fixed layout so the comparison is lexicographic.
func (d *Database) GetTasksSince(since string) ([]agenttasks.Task, error) {
	filter := bson.M{"$or": bson.A{
		bson.M{"created_time": bson.M{"$gte": since}},
		bson.M{"start_time": bson.M{"$gte": since}},
		bson.M{"end_time": bson.M{"$gte": since}},
	}}
	ans, err := findAs(d, TaskColl, filter, nil, agenttasks.NewTaskFromMap, setTaskID)
	if ans == nil {
		ans = []agenttasks.Task{}
	}
	return ans, err
}

// UpsertTaskStatsDaily stores the statistics of a day using the day as id.
func (d *Database) UpsertTaskStatsDaily(s *stats.DailyTaskStats) error {
	if s == nil || s.Day == "" {
		return errors.New("invalid stats document")
	}
	s.ID = s.DocID()
	return d.RestoreDoc(TaskStatsColl, s.ID, s.ToMap())
}

// GetTaskStatsDaily returns the statistics of the days between from and
// to (format 2006-01-02, included). Empty values mean no limit.
func (d *Database) GetTaskStatsDaily(q stats.Query) ([]stats.DailyTaskStats, error) {
	rng := bson.M{}
	if q.From != "" {
		rng["$gte"] = q.From
	}
	if q.To != "" {
		rng["$lte"] = q.To
	}
	filter := bson.M{"scope": q.Scope}
	if q.ScopeID != "" {
		filter["scope_id"] = q.ScopeID
	}
	if len(rng) > 0 {
		filter["day"] = rng
	}
	ans, err := findAs(d, TaskStatsColl, filter, options.Find().SetSort(bson.D{{Key: "day", Value: 1}}),
		stats.NewFromMap, setStatsID)
	if ans == nil {
		ans = []stats.DailyTaskStats{}
	}
	return ans, err
}
