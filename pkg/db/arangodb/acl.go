/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"errors"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"

	arango "github.com/arangodb/go-driver"
)

var ResourceACLColl = "ResourceACLs"

func (d *Database) IndexResourceACL() {
	d.AddIndex(ResourceACLColl, []string{"organization_id"})
	d.AddIndex(ResourceACLColl, []string{"kind", "resource"})
}

func (d *Database) GetResourceACL(kind acl.Kind, resource string) (*acl.ResourceACL, error) {
	id := acl.DocID(kind, resource)
	doc, err := d.GetDoc(ResourceACLColl, id)
	if err != nil {
		if arango.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	a := acl.NewFromMap(doc)
	a.ID = id
	return &a, nil
}

func (d *Database) UpsertResourceACL(a *acl.ResourceACL) error {
	if a == nil || a.Resource == "" {
		return errors.New("invalid acl")
	}
	a.ID = acl.DocID(a.Kind, a.Resource)
	if _, err := d.UseCol(ResourceACLColl); err != nil {
		return err
	}
	doc := a.ToMap()
	doc["_key"] = a.ID
	return d.query(`UPSERT { _key: @key } INSERT @doc REPLACE @doc IN @@coll`,
		map[string]interface{}{"@coll": ResourceACLColl, "key": a.ID, "doc": doc},
		func(string, map[string]interface{}) {})
}

func (d *Database) DeleteResourceACL(kind acl.Kind, resource string) error {
	err := d.DeleteDoc(ResourceACLColl, acl.DocID(kind, resource))
	if err != nil && arango.IsNotFound(err) {
		return nil
	}
	return err
}

func (d *Database) GetResourceACLsByOrg(orgID string) ([]acl.ResourceACL, error) {
	ans := []acl.ResourceACL{}
	err := d.query(`FOR a IN @@coll FILTER a.organization_id == @org SORT a.resource RETURN a`,
		map[string]interface{}{"@coll": ResourceACLColl, "org": orgID},
		func(key string, doc map[string]interface{}) {
			a := acl.NewFromMap(doc)
			a.ID = key
			ans = append(ans, a)
		})
	return ans, err
}
