/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package dbcommon

import (
	"fmt"
	"sort"
	"strings"
)

// Default and max size of a page of the paginated lists.
const (
	DefaultPageSize = 50
	MaxPageSize     = 500
)

// PageQuery is a paginated query over a collection: equality filter,
// optional restriction to a set of ids, case insensitive search of a
// substring over a list of fields, sort and the window.
type PageQuery struct {
	Filter Filter
	// IDs restricts the documents to the ids in input (nil: no
	// restriction, empty: no documents).
	IDs []string
	// Search is a substring searched (case insensitive) in the fields
	// SearchFields (OR).
	Search       string
	SearchFields []string
	// Prefix: the search matches the start of the fields (autocomplete).
	Prefix bool
	// NoTotal skips the count of the documents (Total is the number of
	// the documents returned plus the offset): faster for autocomplete.
	NoTotal bool
	// Sort is the field of the sort (empty for the id).
	Sort   string
	Desc   bool
	Offset int
	Limit  int
}

// Page is a page of documents with the total number of documents that
// match the query.
type Page struct {
	Items []DocItem
	Total int
}

// PageFinder is implemented by the drivers that run the paginated
// queries natively (skip/limit and count on the backend).
type PageFinder interface {
	FindDocumentsPage(coll string, q PageQuery) (Page, error)
}

// NewPageQuery returns a query from the API parameters: page starts
// from 1, size is normalized with DefaultPageSize and MaxPageSize.
func NewPageQuery(page, size int) PageQuery {
	if size <= 0 {
		size = DefaultPageSize
	}
	if size > MaxPageSize {
		size = MaxPageSize
	}
	if page < 1 {
		page = 1
	}
	return PageQuery{Offset: (page - 1) * size, Limit: size}
}

// Matches returns true if the document matches the filter, the ids and
// the search of the query (used by the drivers without PageFinder).
func (q *PageQuery) Matches(id string, doc map[string]interface{}) bool {
	if q.IDs != nil {
		found := false
		for _, i := range q.IDs {
			if i == id {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for k, v := range q.Filter {
		if l, ok := v.([]string); ok {
			found := false
			for _, e := range l {
				if fmt.Sprint(doc[k]) == e {
					found = true
				}
			}
			if !found {
				return false
			}
		} else if fmt.Sprint(doc[k]) != fmt.Sprint(v) {
			return false
		}
	}
	if q.Search == "" || len(q.SearchFields) == 0 {
		return true
	}
	s := strings.ToLower(q.Search)
	for _, f := range q.SearchFields {
		v, ok := doc[f].(string)
		if !ok {
			continue
		}
		v = strings.ToLower(v)
		if (q.Prefix && strings.HasPrefix(v, s)) || (!q.Prefix && strings.Contains(v, s)) {
			return true
		}
	}
	return false
}

// PageOf applies the query (filter, sort and window) to a list of
// documents: the fallback of the drivers without PageFinder.
func PageOf(docs []DocItem, q PageQuery) Page {
	ans := []DocItem{}
	for _, d := range docs {
		m, _ := d.Content.(map[string]interface{})
		if q.Matches(d.Id, m) {
			ans = append(ans, d)
		}
	}
	key := func(d DocItem) string {
		if q.Sort == "" {
			return d.Id
		}
		m, _ := d.Content.(map[string]interface{})
		return fmt.Sprint(m[q.Sort])
	}
	sort.SliceStable(ans, func(i, j int) bool {
		a, b := key(ans[i]), key(ans[j])
		if a == b {
			a, b = ans[i].Id, ans[j].Id
		}
		if q.Desc {
			return a > b
		}
		return a < b
	})
	total := len(ans)
	start := q.Offset
	if start > total {
		start = total
	}
	if start < 0 {
		start = 0
	}
	end := total
	if q.Limit > 0 && start+q.Limit < end {
		end = start + q.Limit
	}
	return Page{Items: ans[start:end], Total: total}
}

// FindPage runs the query with the native support of the driver or
// with the generic FindDocuments.
func FindPage(s DocumentStore, coll string, q PageQuery) (Page, error) {
	if pf, ok := s.(PageFinder); ok {
		return pf.FindDocumentsPage(coll, q)
	}
	docs, err := s.FindDocuments(coll, nil, "")
	if err != nil {
		return Page{}, err
	}
	return PageOf(docs, q), nil
}
