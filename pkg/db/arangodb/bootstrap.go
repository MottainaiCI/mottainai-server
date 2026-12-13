/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"context"
	"errors"
	"time"

	arango "github.com/arangodb/go-driver"
)

// BootstrapColl contains the locks of the bootstrap operations.
var BootstrapColl = "Bootstrap"

// AcquireBootstrapLock creates the lock document with key name. The
// insert is atomic (unique _key): with more server instances on the
// same database only the first one gets the lock. It returns false if
// the lock is already present.
func (d *Database) AcquireBootstrapLock(name, owner string) (bool, error) {
	if name == "" {
		return false, errors.New("invalid lock name")
	}
	col, err := d.UseCol(BootstrapColl)
	if err != nil {
		return false, err
	}
	_, err = col.CreateDocument(context.Background(), map[string]interface{}{
		"_key":         name,
		"owner":        owner,
		"created_time": time.Now().UTC().Format("20060102150405"),
	})
	if err != nil {
		if arango.IsConflict(err) {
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
