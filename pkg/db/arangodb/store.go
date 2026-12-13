/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"

	arango "github.com/arangodb/go-driver"
)

// Implementation of dbcommon.DocumentStore.

var fieldRegex = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func cleanArangoDoc(doc map[string]interface{}) map[string]interface{} {
	for _, k := range []string{"_key", "_id", "_rev"} {
		delete(doc, k)
	}
	return doc
}

func (d *Database) GetDocument(coll, id string) (map[string]interface{}, error) {
	doc, err := d.GetDoc(coll, id)
	if err != nil {
		if arango.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return cleanArangoDoc(doc), nil
}

func (d *Database) PutDocument(coll, id string, t map[string]interface{}) error {
	if id == "" {
		return errors.New("invalid id")
	}
	if _, err := d.UseCol(coll); err != nil {
		return err
	}
	doc := map[string]interface{}{}
	for k, v := range t {
		doc[k] = v
	}
	doc["_key"] = id
	return d.query(`UPSERT { _key: @key } INSERT @doc REPLACE @doc IN @@coll`,
		map[string]interface{}{"@coll": coll, "key": id, "doc": doc},
		func(string, map[string]interface{}) {})
}

func (d *Database) InsertDocument(coll, id string, t map[string]interface{}) error {
	if id == "" {
		return errors.New("invalid id")
	}
	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}
	doc := map[string]interface{}{}
	for k, v := range t {
		doc[k] = v
	}
	doc["_key"] = id
	_, err = col.CreateDocument(context.Background(), doc)
	if arango.IsConflict(err) {
		return dbcommon.ErrDuplicate
	}
	return err
}

func (d *Database) DeleteDocument(coll, id string) error {
	err := d.DeleteDoc(coll, id)
	if err != nil && arango.IsNotFound(err) {
		return nil
	}
	return err
}

func (d *Database) FindDocuments(coll string, filter dbcommon.Filter, sortField string) ([]dbcommon.DocItem, error) {
	vars := map[string]interface{}{"@coll": coll}
	conds := []string{}
	keys := make([]string, 0, len(filter))
	for k := range filter {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		if !fieldRegex.MatchString(k) {
			return nil, errors.New("invalid field " + k)
		}
		bind := fmt.Sprintf("v%d", i)
		if _, ok := filter[k].([]string); ok {
			conds = append(conds, fmt.Sprintf("d.%s IN @%s", k, bind))
		} else {
			conds = append(conds, fmt.Sprintf("d.%s == @%s", k, bind))
		}
		vars[bind] = filter[k]
	}
	q := "FOR d IN @@coll"
	if len(conds) > 0 {
		q += " FILTER " + strings.Join(conds, " AND ")
	}
	if sortField != "" {
		if !fieldRegex.MatchString(sortField) {
			return nil, errors.New("invalid sort field " + sortField)
		}
		q += " SORT d." + sortField
	} else {
		q += " SORT d._key"
	}
	q += " RETURN d"

	ans := []dbcommon.DocItem{}
	err := d.query(q, vars, func(key string, doc map[string]interface{}) {
		ans = append(ans, dbcommon.DocItem{Id: key, Content: cleanArangoDoc(doc)})
	})
	return ans, err
}

func (d *Database) EnsureCollection(coll string, indexes [][]string) error {
	ctx := context.Background()
	found, err := d.DB().CollectionExists(ctx, coll)
	if err != nil {
		return err
	}
	if !found {
		if _, err := d.DB().CreateCollection(ctx, coll, &arango.CreateCollectionOptions{}); err != nil &&
			!arango.IsConflict(err) {
			return err
		}
	}
	for _, i := range indexes {
		if err := d.AddIndex(coll, i); err != nil {
			return err
		}
	}
	return nil
}

// EnsureUniqueIndex creates an unique persistent index over the fields
// (the collection must exist, see EnsureCollection).
func (d *Database) EnsureUniqueIndex(coll string, fields []string) error {
	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}
	_, _, err = col.EnsurePersistentIndex(context.Background(), fields,
		&arango.EnsurePersistentIndexOptions{Unique: true})
	return err
}

// FindDocumentsPage implements dbcommon.PageFinder: the window is
// applied with LIMIT and the total is the fullCount of the query.
func (d *Database) FindDocumentsPage(coll string, q dbcommon.PageQuery) (dbcommon.Page, error) {
	vars := map[string]interface{}{"@coll": coll}
	conds := []string{}
	keys := make([]string, 0, len(q.Filter))
	for k := range q.Filter {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		if !fieldRegex.MatchString(k) {
			return dbcommon.Page{}, errors.New("invalid field " + k)
		}
		bind := fmt.Sprintf("v%d", i)
		if _, ok := q.Filter[k].([]string); ok {
			conds = append(conds, fmt.Sprintf("d.%s IN @%s", k, bind))
		} else {
			conds = append(conds, fmt.Sprintf("d.%s == @%s", k, bind))
		}
		vars[bind] = q.Filter[k]
	}
	if q.IDs != nil {
		conds = append(conds, "d._key IN @ids")
		vars["ids"] = q.IDs
	}
	if q.Search != "" && len(q.SearchFields) > 0 {
		or := []string{}
		for _, f := range q.SearchFields {
			if !fieldRegex.MatchString(f) {
				return dbcommon.Page{}, errors.New("invalid field " + f)
			}
			if q.Prefix {
				or = append(or, fmt.Sprintf("STARTS_WITH(LOWER(TO_STRING(d.%s)), @search)", f))
			} else {
				or = append(or, fmt.Sprintf("CONTAINS(LOWER(TO_STRING(d.%s)), @search)", f))
			}
		}
		conds = append(conds, "("+strings.Join(or, " OR ")+")")
		vars["search"] = strings.ToLower(q.Search)
	}
	query := "FOR d IN @@coll"
	if len(conds) > 0 {
		query += " FILTER " + strings.Join(conds, " AND ")
	}
	order := "ASC"
	if q.Desc {
		order = "DESC"
	}
	if q.Sort != "" && q.Sort != "id" {
		if !fieldRegex.MatchString(q.Sort) {
			return dbcommon.Page{}, errors.New("invalid sort field " + q.Sort)
		}
		query += fmt.Sprintf(" SORT d.%s %s, d._key %s", q.Sort, order, order)
	} else {
		query += " SORT d._key " + order
	}
	if q.Limit > 0 {
		query += " LIMIT @offset, @limit"
		vars["offset"], vars["limit"] = q.Offset, q.Limit
	} else if q.Offset > 0 {
		query += " LIMIT @offset, 1000000000"
		vars["offset"] = q.Offset
	}
	query += " RETURN d"

	ctx := context.Background()
	if !q.NoTotal {
		ctx = arango.WithQueryFullCount(ctx)
	}
	cursor, err := d.DB().Query(ctx, query, vars)
	if err != nil {
		return dbcommon.Page{}, err
	}
	defer cursor.Close()
	ans := dbcommon.Page{Items: []dbcommon.DocItem{}}
	for {
		doc := map[string]interface{}{}
		meta, err := cursor.ReadDocument(ctx, &doc)
		if arango.IsNoMoreDocuments(err) {
			break
		} else if err != nil {
			return dbcommon.Page{}, err
		}
		ans.Items = append(ans.Items, dbcommon.DocItem{Id: meta.Key, Content: cleanArangoDoc(doc)})
	}
	if !q.NoTotal {
		ans.Total = int(cursor.Statistics().FullCount())
	}
	if ans.Total < len(ans.Items)+q.Offset {
		ans.Total = len(ans.Items) + q.Offset
	}
	return ans, nil
}

// DeleteDocumentsBefore implements dbcommon.BulkDeleter.
func (d *Database) DeleteDocumentsBefore(coll, field string, value interface{}) (int, error) {
	if !fieldRegex.MatchString(field) {
		return 0, errors.New("invalid field " + field)
	}
	n := 0
	err := d.query(`FOR d IN @@coll FILTER d.`+field+` < @value REMOVE d IN @@coll RETURN { k: OLD._key }`,
		map[string]interface{}{"@coll": coll, "value": value},
		func(string, map[string]interface{}) { n++ })
	return n, err
}
