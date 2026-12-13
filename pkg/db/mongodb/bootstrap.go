/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// BootstrapColl contains the locks of the bootstrap operations.
var BootstrapColl = "Bootstrap"

// AcquireBootstrapLock creates the lock document with id name. The
// insert is atomic (unique _id): with more server instances on the same
// database only the first one gets the lock. It returns false if the
// lock is already present.
func (d *Database) AcquireBootstrapLock(name, owner string) (bool, error) {
	if name == "" {
		return false, errors.New("invalid lock name")
	}
	ctx, cancel := d.context()
	defer cancel()
	_, err := d.Coll(BootstrapColl).InsertOne(ctx, bson.M{
		"_id":          name,
		"owner":        owner,
		"created_time": time.Now().UTC().Format("20060102150405"),
	})
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// ReleaseBootstrapLock removes the lock (used when the bootstrap fails).
func (d *Database) ReleaseBootstrapLock(name string) error {
	return d.DeleteDoc(BootstrapColl, name)
}
