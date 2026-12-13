/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package audit contains the trail of the operations executed on the
// platform (observability and auditing): every change requested by the
// users through the API (method, route, result), the operations of the
// agents on behalf of the tasks (e.g. the tag of a namespace with the
// artefacts of a task) and the events of the platform (launcher runs,
// workflows of the repositories).
//
// The events are stored in the collection AuditEvents and they are only
// appended: they are never changed by the API.
package audit

import (
	"time"

	"github.com/gofrs/uuid"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
)

const (
	// Coll is the collection of the events.
	Coll = "AuditEvents"

	// Sources of the events.
	SourceAPI    = "api"
	SourceTask   = "task"
	SourceAgent  = "agent"
	SourceSystem = "system"

	// Actions recorded explicitly (the API events use "<METHOD> <route>").
	ActionNamespaceTag    = "namespace.tag"
	ActionNamespaceAppend = "namespace.append"
	ActionLauncherRun     = "launcher.run"
	ActionLauncherOwner   = "launcher.owner"
	ActionRepositoryRun   = "repository.run"
	ActionRepositoryState = "repository.state"
	ActionAgentRemotes    = "agent.remotes"
)

// Event is an operation of the trail.
type Event struct {
	ID     string `json:"id"`
	Time   string `json:"time"`
	Source string `json:"source"`
	Action string `json:"action"`

	// Who: an user (with the token of the request), an agent or a task.
	UserID    string `json:"user_id,omitempty"`
	UserName  string `json:"user_name,omitempty"`
	TokenID   string `json:"token_id,omitempty"`
	AgentNode string `json:"agent_node,omitempty"`
	TaskID    string `json:"task_id,omitempty"`

	// Where: the organization and the project of the resource.
	OrgID        string `json:"organization_id,omitempty"`
	Organization string `json:"organization,omitempty"`
	ProjectID    string `json:"project_id,omitempty"`

	// What: kind and id (or name) of the resource.
	Resource   string `json:"resource,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`

	// Request of the API events.
	Method string `json:"method,omitempty"`
	Path   string `json:"path,omitempty"`
	Route  string `json:"route,omitempty"`
	Status int    `json:"status,omitempty"`
	From   string `json:"from,omitempty"`

	Details map[string]string `json:"details,omitempty"`
}

// TimeFormat is the format of the time of the events: fixed length
// (UTC, microseconds) so the times are sorted and compared as strings
// (sort of the lists, cleanup).
const TimeFormat = "2006-01-02T15:04:05.000000Z"

// Store is the subset of the database used by the trail.
type Store = dbcommon.DocumentStore

// EnsureCollection creates the collection and its indexes.
func EnsureCollection(s Store) error {
	return s.EnsureCollection(Coll, [][]string{
		{"time"}, {"organization_id"}, {"user_id"}, {"action"},
		{"resource", "resource_id"}, {"task_id"},
	})
}

// Record stores an event (id and time are set if empty). The errors are
// returned to the caller: the trail never blocks the operations, the
// callers log them.
func Record(s Store, e *Event) error {
	if s == nil || e == nil {
		return nil
	}
	if e.ID == "" {
		id, err := uuid.NewV4()
		if err != nil {
			return err
		}
		e.ID = id.String()
	}
	if e.Time == "" {
		e.Time = time.Now().UTC().Format(TimeFormat)
	}
	return dbstore.Put(s, Coll, e.ID, e)
}

// Query is the filter of the list of the events.
type Query struct {
	OrgID      string `query:"-"`
	UserID     string `query:"user_id"`
	Action     string `query:"action"`
	Source     string `query:"source"`
	Resource   string `query:"resource"`
	ResourceID string `query:"resource_id"`
	TaskID     string `query:"task_id"`
	Search     string `query:"search"`
	Page       int    `query:"page"`
	PageSize   int    `query:"page_size"`
}

// List returns a page of the events (newest first).
func List(s Store, q Query) ([]Event, int, error) {
	pq := dbcommon.NewPageQuery(q.Page, q.PageSize)
	pq.Filter = dbcommon.Filter{}
	for k, v := range map[string]string{
		"organization_id": q.OrgID, "user_id": q.UserID, "action": q.Action,
		"source": q.Source, "resource": q.Resource, "resource_id": q.ResourceID,
		"task_id": q.TaskID,
	} {
		if v != "" {
			pq.Filter[k] = v
		}
	}
	pq.Search, pq.SearchFields = q.Search, []string{"path", "action", "user_name", "resource_id"}
	pq.Sort, pq.Desc = "time", true
	page, err := dbcommon.FindPage(s, Coll, pq)
	if err != nil {
		return nil, 0, err
	}
	ans := make([]Event, 0, len(page.Items))
	for _, d := range page.Items {
		m, _ := d.Content.(map[string]interface{})
		e, err := dbstore.FromDoc[Event](d.Id, m)
		if err != nil {
			return nil, 0, err
		}
		ans = append(ans, *e)
	}
	return ans, page.Total, nil
}

// Cleanup removes the events older than days (days <= 0: nothing) and
// returns the number of the events removed.
func Cleanup(s Store, days int, now time.Time) (int, error) {
	if days <= 0 {
		return 0, nil
	}
	limit := now.UTC().AddDate(0, 0, -days).Format(TimeFormat)
	if bd, ok := s.(dbcommon.BulkDeleter); ok {
		return bd.DeleteDocumentsBefore(Coll, "time", limit)
	}
	docs, err := s.FindDocuments(Coll, nil, "")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range docs {
		m, _ := d.Content.(map[string]interface{})
		if t, _ := m["time"].(string); t != "" && t < limit {
			if err := s.DeleteDocument(Coll, d.Id); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}
