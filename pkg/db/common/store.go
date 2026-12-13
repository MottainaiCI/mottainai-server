/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package dbcommon

import "errors"

// ErrDuplicate is returned by InsertDocument when a document with the
// same id already exists.
var ErrDuplicate = errors.New("document already exists")

// Filter is an equality filter on the fields of the documents (the
// fields are in AND). A slice value matches one of the values (IN).
type Filter map[string]interface{}

// DocumentStore is the generic API of the drivers used by the
// repositories of the entities (pkg/db/store). The documents are
// JSON compatible maps; the id of the document is managed by the
// driver and it's never stored inside the map.
type DocumentStore interface {
	// GetDocument returns the document or nil if it doesn't exist.
	GetDocument(coll, id string) (map[string]interface{}, error)
	// PutDocument creates or replaces the document.
	PutDocument(coll, id string, doc map[string]interface{}) error
	// InsertDocument creates the document: it returns ErrDuplicate if
	// the id is already used (atomic check).
	InsertDocument(coll, id string, doc map[string]interface{}) error
	// DeleteDocument removes the document (no error if missing).
	DeleteDocument(coll, id string) error
	// FindDocuments returns the documents (id -> document) matching
	// the filter sorted by the field in input (empty for the id).
	FindDocuments(coll string, filter Filter, sort string) ([]DocItem, error)
	// EnsureCollection creates the collection and the indexes of the
	// fields (an index for every list of fields).
	EnsureCollection(coll string, indexes [][]string) error
}

// UniqueIndexer is implemented by the drivers that support the unique
// indexes: the inserts of a document with the same values of the fields
// of an unique index fail with ErrDuplicate.
type UniqueIndexer interface {
	EnsureUniqueIndex(coll string, fields []string) error
}

// BulkDeleter is implemented by the drivers that remove with a single
// query the documents with a field lower than a value (e.g. the events
// older than a time in RFC3339 format).
type BulkDeleter interface {
	DeleteDocumentsBefore(coll, field string, value interface{}) (int, error)
}
