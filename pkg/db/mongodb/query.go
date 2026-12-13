/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"
	"regexp"
	"strings"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// findAs runs a find and converts every document with conv, assigning
// the document id through setID.
func findAs[T any](d *Database, coll string, filter interface{},
	opts *options.FindOptionsBuilder,
	conv func(map[string]interface{}) T, setID func(*T, string)) ([]T, error) {
	docs, err := d.Find(coll, filter, opts)
	if err != nil {
		return nil, err
	}
	var ans []T
	for _, doc := range docs {
		t := conv(doc.Data)
		setID(&t, doc.ID)
		ans = append(ans, t)
	}
	return ans, nil
}

// allAs returns all the documents of a collection converted. It never
// returns a nil slice.
func allAs[T any](d *Database, coll string, opts *options.FindOptionsBuilder,
	conv func(map[string]interface{}) T, setID func(*T, string)) []T {
	ans, err := findAs(d, coll, nil, opts, conv, setID)
	if err != nil || ans == nil {
		return make([]T, 0)
	}
	return ans
}

// fieldFilter builds an equality filter over a single field. The field
// name could not be an operator.
func fieldFilter(field string, value interface{}) (bson.M, error) {
	if field == "" || strings.HasPrefix(field, "$") {
		return nil, errors.New("invalid field " + field)
	}
	return bson.M{field: value}, nil
}

// containsRegex returns a case sensitive "contains" filter that matches
// the AQL LIKE "%s%" semantic.
func containsRegex(s string) bson.M {
	return bson.M{"$regex": regexp.QuoteMeta(s)}
}

// taskFilterQuery translates the TaskFilter filters to a bson filter.
func taskFilterQuery(f dbcommon.TaskFilter) bson.M {
	filter := bson.M{}
	if f.Status != "" {
		filter["status"] = f.Status
	}
	if f.Result != "" {
		filter["result"] = f.Result
	}
	if f.Image != "" {
		filter["image"] = containsRegex(f.Image)
	}
	if f.ID != "" {
		filter["_id"] = containsRegex(f.ID)
	}
	if f.Name != "" {
		filter["name"] = containsRegex(f.Name)
	}
	return filter
}

// userTaskQuery restricts the filter to the tasks owned by the user and
// to the tasks of the projects in input.
func userTaskQuery(filter bson.M, uid string, projectIDs []string) bson.M {
	if len(projectIDs) == 0 {
		filter["owner_id"] = uid
		return filter
	}
	filter["$or"] = bson.A{
		bson.M{"owner_id": uid},
		bson.M{"project_id": bson.M{"$in": projectIDs}},
	}
	return filter
}

// taskFilterOptions translates sorting and pagination of a TaskFilter.
func taskFilterOptions(f dbcommon.TaskFilter) *options.FindOptionsBuilder {
	field := f.Sort
	switch field {
	case "", "_key", "ID":
		field = "_id"
	}
	order := -1
	if strings.ToUpper(f.SortOrder) == "ASC" {
		order = 1
	}
	sort := bson.D{{Key: field, Value: order}}
	if field != "_id" {
		// Stable pagination on fields with duplicate values.
		sort = append(sort, bson.E{Key: "_id", Value: order})
	}
	opts := options.Find().SetSort(sort)
	if f.PageSize > 0 {
		skip := f.PageIndex
		if skip < 0 {
			skip = 0
		}
		opts.SetSkip(int64(skip * f.PageSize)).SetLimit(int64(f.PageSize))
	}
	return opts
}

func sortBy(field string) *options.FindOptionsBuilder {
	return options.Find().SetSort(bson.D{{Key: field, Value: 1}})
}
