/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package store contains the typed helpers over the generic document
// API of the drivers (dbcommon.DocumentStore). The entities are
// converted with their JSON representation: the field "id" is the id
// of the document and it isn't stored inside the document.
package store

import (
	"encoding/json"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
)

// ToDoc converts an entity to the document to store (without id).
func ToDoc(v interface{}) (map[string]interface{}, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	ans := map[string]interface{}{}
	if err := json.Unmarshal(data, &ans); err != nil {
		return nil, err
	}
	delete(ans, "id")
	return ans, nil
}

// FromDoc converts a document to the entity setting the id.
func FromDoc[T any](id string, doc map[string]interface{}) (*T, error) {
	m := make(map[string]interface{}, len(doc)+1)
	for k, v := range doc {
		m[k] = v
	}
	m["id"] = id
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var ans T
	if err := json.Unmarshal(data, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// Get returns the entity or nil if it doesn't exist.
func Get[T any](s dbcommon.DocumentStore, coll, id string) (*T, error) {
	if id == "" {
		return nil, nil
	}
	doc, err := s.GetDocument(coll, id)
	if err != nil || doc == nil {
		return nil, err
	}
	return FromDoc[T](id, doc)
}

// Put creates or replaces the entity.
func Put(s dbcommon.DocumentStore, coll, id string, v interface{}) error {
	doc, err := ToDoc(v)
	if err != nil {
		return err
	}
	return s.PutDocument(coll, id, doc)
}

// Insert creates the entity: dbcommon.ErrDuplicate if the id exists.
func Insert(s dbcommon.DocumentStore, coll, id string, v interface{}) error {
	doc, err := ToDoc(v)
	if err != nil {
		return err
	}
	return s.InsertDocument(coll, id, doc)
}

// Find returns the entities matching the filter.
func Find[T any](s dbcommon.DocumentStore, coll string, filter dbcommon.Filter, sort string) ([]T, error) {
	docs, err := s.FindDocuments(coll, filter, sort)
	if err != nil {
		return nil, err
	}
	ans := make([]T, 0, len(docs))
	for _, d := range docs {
		m, _ := d.Content.(map[string]interface{})
		e, err := FromDoc[T](d.Id, m)
		if err != nil {
			return nil, err
		}
		ans = append(ans, *e)
	}
	return ans, nil
}
