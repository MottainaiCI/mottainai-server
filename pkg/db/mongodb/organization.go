/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func setOrganizationID(o *organization.Organization, id string) { o.ID = id }

func (d *Database) IndexOrganization() {
	d.AddIndex(OrganizationColl, []string{"name"})
}

func (d *Database) InsertOrganization(t *organization.Organization) (string, error) {
	return d.CreateOrganization(t.ToMap())
}

func (d *Database) CreateOrganization(t map[string]interface{}) (string, error) {
	return d.InsertDoc(OrganizationColl, t)
}

func (d *Database) DeleteOrganization(docID string) error {
	t, err := d.GetOrganization(docID)
	if err != nil {
		return err
	}
	t.Clear()
	return d.DeleteDoc(OrganizationColl, docID)
}

func (d *Database) UpdateOrganization(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(OrganizationColl, docID, t)
}

func (d *Database) GetOrganizationByName(name string) (organization.Organization, error) {
	res, err := d.GetOrganizationsByName(name)
	if err != nil {
		return organization.Organization{}, err
	} else if len(res) == 0 {
		return organization.Organization{}, errors.New("No organization name found")
	}
	return res[0], nil
}

func (d *Database) GetOrganizationsByName(name string) ([]organization.Organization, error) {
	res, err := findAs(d, OrganizationColl, bson.M{"name": name}, nil,
		organization.NewOrganizationFromMap, setOrganizationID)
	if err != nil {
		return []organization.Organization{}, err
	}
	return res, nil
}

func (d *Database) GetOrganization(docID string) (organization.Organization, error) {
	doc, err := d.GetDoc(OrganizationColl, docID)
	if err != nil {
		return organization.Organization{}, err
	}
	t := organization.NewOrganizationFromMap(doc)
	t.ID = docID
	return t, nil
}

func (d *Database) ListOrganizations() []dbcommon.DocItem {
	return d.ListDocs(OrganizationColl)
}

func (d *Database) CountOrganizations() int {
	n, _ := d.Count(OrganizationColl, nil)
	return n
}

func (d *Database) AllOrganizations() []organization.Organization {
	return allAs(d, OrganizationColl, nil,
		organization.NewOrganizationFromMap, setOrganizationID)
}
