/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package dbcommon

import "testing"

func TestPageOf(t *testing.T) {
	docs := []DocItem{}
	for _, n := range []string{"carol", "alice", "Bob", "dave", "eve"} {
		docs = append(docs, DocItem{Id: "id-" + n, Content: map[string]interface{}{"name": n, "org": "acme"}})
	}
	docs = append(docs, DocItem{Id: "id-x", Content: map[string]interface{}{"name": "x", "org": "other"}})

	q := NewPageQuery(1, 2)
	q.Sort, q.Filter = "name", Filter{"org": "acme"}
	p := PageOf(docs, q)
	if p.Total != 5 || len(p.Items) != 2 || p.Items[0].Id != "id-Bob" || p.Items[1].Id != "id-alice" {
		t.Fatalf("page 1: %+v", p)
	}
	q.Offset = 4
	if p := PageOf(docs, q); len(p.Items) != 1 || p.Items[0].Id != "id-eve" {
		t.Fatalf("last page: %+v", p)
	}
	q.Offset = 10
	if p := PageOf(docs, q); len(p.Items) != 0 || p.Total != 5 {
		t.Fatalf("after the end: %+v", p)
	}
	// Case insensitive search, ids restriction and descending sort.
	q = NewPageQuery(0, 0)
	q.Search, q.SearchFields = "B", []string{"name"}
	if p := PageOf(docs, q); p.Total != 1 || p.Items[0].Id != "id-Bob" {
		t.Fatalf("search: %+v", p)
	}
	q = NewPageQuery(1, 10)
	q.IDs, q.Sort, q.Desc = []string{"id-alice", "id-eve"}, "name", true
	if p := PageOf(docs, q); p.Total != 2 || p.Items[0].Id != "id-eve" {
		t.Fatalf("ids: %+v", p)
	}
	q.IDs = []string{}
	if p := PageOf(docs, q); p.Total != 0 {
		t.Fatalf("empty ids: %+v", p)
	}
	if q := NewPageQuery(3, 100000); q.Limit != MaxPageSize || q.Offset != 2*MaxPageSize {
		t.Fatalf("normalization: %+v", q)
	}
}
