/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func setACLID(a *acl.ResourceACL, id string) { a.ID = id }

func (d *Database) IndexResourceACL() {
	d.AddIndex(ResourceACLColl, []string{"organization_id"})
	d.AddIndex(ResourceACLColl, []string{"kind", "resource"})
}

func (d *Database) GetResourceACL(kind acl.Kind, resource string) (*acl.ResourceACL, error) {
	doc, err := d.GetDoc(ResourceACLColl, acl.DocID(kind, resource))
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	a := acl.NewFromMap(doc)
	a.ID = acl.DocID(kind, resource)
	return &a, nil
}

func (d *Database) UpsertResourceACL(a *acl.ResourceACL) error {
	if a == nil || a.Resource == "" {
		return errors.New("invalid acl")
	}
	a.ID = acl.DocID(a.Kind, a.Resource)
	return d.RestoreDoc(ResourceACLColl, a.ID, a.ToMap())
}

func (d *Database) DeleteResourceACL(kind acl.Kind, resource string) error {
	return d.DeleteDoc(ResourceACLColl, acl.DocID(kind, resource))
}

func (d *Database) GetResourceACLsByOrg(orgID string) ([]acl.ResourceACL, error) {
	ans, err := findAs(d, ResourceACLColl, bson.M{"organization_id": orgID}, sortBy("resource"),
		acl.NewFromMap, setACLID)
	if ans == nil {
		ans = []acl.ResourceACL{}
	}
	return ans, err
}
