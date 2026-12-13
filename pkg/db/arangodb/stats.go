/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"context"
	"errors"

	stats "github.com/MottainaiCI/mottainai-server/pkg/stats"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	arango "github.com/arangodb/go-driver"
)

var TaskStatsColl = "TaskStatsDaily"

func (d *Database) IndexTaskStats() {
	d.AddIndex(TaskColl, []string{"created_time"})
	d.AddIndex(TaskColl, []string{"start_time"})
	d.AddIndex(TaskColl, []string{"end_time"})
	d.AddIndex(TaskStatsColl, []string{"day"})
}

// query executes an AQL query with bind variables and calls fn for
// every document.
func (d *Database) query(q string, vars map[string]interface{},
	fn func(key string, doc map[string]interface{})) error {
	ctx := context.Background()
	cursor, err := d.DB().Query(ctx, q, vars)
	if err != nil {
		return err
	}
	defer cursor.Close()
	for {
		doc := map[string]interface{}{}
		meta, err := cursor.ReadDocument(ctx, &doc)
		if arango.IsNoMoreDocuments(err) {
			return nil
		} else if err != nil {
			return err
		}
		fn(meta.Key, doc)
	}
}

func (d *Database) GetTasksSince(since string) ([]agenttasks.Task, error) {
	ans := []agenttasks.Task{}
	err := d.query(`FOR t IN @@coll
  FILTER t.created_time >= @since OR t.start_time >= @since OR t.end_time >= @since
  RETURN t`,
		map[string]interface{}{"@coll": TaskColl, "since": since},
		func(key string, doc map[string]interface{}) {
			t := agenttasks.NewTaskFromMap(doc)
			t.ID = key
			ans = append(ans, t)
		})
	return ans, err
}

func (d *Database) UpsertTaskStatsDaily(s *stats.DailyTaskStats) error {
	if s == nil || s.Day == "" {
		return errors.New("invalid stats document")
	}
	s.ID = s.DocID()
	doc := s.ToMap()
	doc["_key"] = s.ID
	_, err := d.UseCol(TaskStatsColl)
	if err != nil {
		return err
	}
	return d.query(`UPSERT { _key: @key } INSERT @doc REPLACE @doc IN @@coll`,
		map[string]interface{}{"@coll": TaskStatsColl, "key": s.ID, "doc": doc},
		func(string, map[string]interface{}) {})
}

func (d *Database) GetTaskStatsDaily(q stats.Query) ([]stats.DailyTaskStats, error) {
	ans := []stats.DailyTaskStats{}
	err := d.query(`FOR s IN @@coll
  FILTER s.scope == @scope AND (@sid == "" OR s.scope_id == @sid)
  FILTER (@from == "" OR s.day >= @from) AND (@to == "" OR s.day <= @to)
  SORT s.day
  RETURN s`,
		map[string]interface{}{"@coll": TaskStatsColl, "scope": q.Scope, "sid": q.ScopeID,
			"from": q.From, "to": q.To},
		func(key string, doc map[string]interface{}) {
			s := stats.NewFromMap(doc)
			s.ID = key
			if s.Day == "" {
				s.Day = key
			}
			ans = append(ans, s)
		})
	return ans, err
}
