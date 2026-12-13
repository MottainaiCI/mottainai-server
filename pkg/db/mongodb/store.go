/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"
	"regexp"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Implementation of dbcommon.DocumentStore.

func (d *Database) GetDocument(coll, id string) (map[string]interface{}, error) {
	doc, err := d.GetDoc(coll, id)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return doc, nil
}

func (d *Database) PutDocument(coll, id string, doc map[string]interface{}) error {
	return d.RestoreDoc(coll, id, doc)
}

func (d *Database) InsertDocument(coll, id string, t map[string]interface{}) error {
	if id == "" {
		return errors.New("invalid id")
	}
	doc := cleanDoc(t)
	doc["_id"] = id
	ctx, cancel := d.context()
	defer cancel()
	_, err := d.Coll(coll).InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return dbcommon.ErrDuplicate
	}
	return err
}

func (d *Database) DeleteDocument(coll, id string) error {
	return d.DeleteDoc(coll, id)
}

func (d *Database) FindDocuments(coll string, filter dbcommon.Filter, sort string) ([]dbcommon.DocItem, error) {
	f := bson.M{}
	for k, v := range filter {
		if k == "" || k[0] == '$' {
			return nil, errors.New("invalid field " + k)
		}
		if l, ok := v.([]string); ok {
			f[k] = bson.M{"$in": l}
		} else {
			f[k] = v
		}
	}
	opts := options.Find()
	if sort != "" {
		opts = sortBy(sort)
	}
	docs, err := d.Find(coll, f, opts)
	if err != nil {
		return nil, err
	}
	ans := make([]dbcommon.DocItem, 0, len(docs))
	for _, doc := range docs {
		ans = append(ans, dbcommon.DocItem{Id: doc.ID, Content: doc.Data})
	}
	return ans, nil
}

func (d *Database) EnsureCollection(coll string, indexes [][]string) error {
	for _, i := range indexes {
		if err := d.AddIndex(coll, i); err != nil {
			return err
		}
	}
	return nil
}

// EnsureUniqueIndex creates an unique index over the fields.
func (d *Database) EnsureUniqueIndex(coll string, fields []string) error {
	return d.AddUniqueIndex(coll, fields)
}

// FindDocumentsPage implements dbcommon.PageFinder: count and
// skip/limit run on the server.
func (d *Database) FindDocumentsPage(coll string, q dbcommon.PageQuery) (dbcommon.Page, error) {
	f := bson.M{}
	for k, v := range q.Filter {
		if k == "" || k[0] == '$' {
			return dbcommon.Page{}, errors.New("invalid field " + k)
		}
		if l, ok := v.([]string); ok {
			f[k] = bson.M{"$in": l}
		} else {
			f[k] = v
		}
	}
	if q.IDs != nil {
		f["_id"] = bson.M{"$in": q.IDs}
	}
	if q.Search != "" && len(q.SearchFields) > 0 {
		or := bson.A{}
		for _, field := range q.SearchFields {
			if field == "" || field[0] == '$' {
				return dbcommon.Page{}, errors.New("invalid field " + field)
			}
			re := regexp.QuoteMeta(q.Search)
			if q.Prefix {
				re = "^" + re
			}
			or = append(or, bson.M{field: bson.M{"$regex": re, "$options": "i"}})
		}
		f["$or"] = or
	}
	total := -1
	if !q.NoTotal {
		n, err := d.Count(coll, f)
		if err != nil {
			return dbcommon.Page{}, err
		}
		total = n
	}
	order := 1
	if q.Desc {
		order = -1
	}
	sort := bson.D{}
	if q.Sort != "" && q.Sort != "id" {
		if q.Sort[0] == '$' {
			return dbcommon.Page{}, errors.New("invalid sort field " + q.Sort)
		}
		sort = append(sort, bson.E{Key: q.Sort, Value: order})
	}
	sort = append(sort, bson.E{Key: "_id", Value: order})
	opts := options.Find().SetSort(sort)
	if q.Offset > 0 {
		opts.SetSkip(int64(q.Offset))
	}
	if q.Limit > 0 {
		opts.SetLimit(int64(q.Limit))
	}
	docs, err := d.Find(coll, f, opts)
	if err != nil {
		return dbcommon.Page{}, err
	}
	ans := dbcommon.Page{Items: make([]dbcommon.DocItem, 0, len(docs)), Total: total}
	for _, doc := range docs {
		ans.Items = append(ans.Items, dbcommon.DocItem{Id: doc.ID, Content: doc.Data})
	}
	if total < 0 {
		ans.Total = q.Offset + len(ans.Items)
	}
	return ans, nil
}

// DeleteDocumentsBefore implements dbcommon.BulkDeleter.
func (d *Database) DeleteDocumentsBefore(coll, field string, value interface{}) (int, error) {
	if field == "" || field[0] == '$' {
		return 0, errors.New("invalid field " + field)
	}
	ctx, cancel := d.context()
	defer cancel()
	res, err := d.Coll(coll).DeleteMany(ctx, bson.M{field: bson.M{"$lt": value}})
	if err != nil {
		return 0, err
	}
	return int(res.DeletedCount), nil
}
