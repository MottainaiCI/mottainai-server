/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"errors"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"

	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
)

var OrganizationColl = "Organizations"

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
	} else {
		return res[0], nil
	}
}

func (d *Database) GetOrganizationsByName(name string) ([]organization.Organization, error) {
	queryResult, err := d.FindDoc("", `FOR c IN `+OrganizationColl+`
		FILTER c.name == "`+name+`"
		RETURN c`)
	if err != nil {
		return []organization.Organization{}, err
	}
	var res []organization.Organization

	// Query result are document IDs
	for id, _ := range queryResult {

		// Read document
		art, err := d.GetOrganization(id)
		if err != nil {
			return []organization.Organization{}, err
		}
		res = append(res, art)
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
	return t, err
}

func (d *Database) ListOrganizations() []dbcommon.DocItem {
	return d.ListDocs(OrganizationColl)
}

// TODO: Change it, expensive for now
func (d *Database) CountOrganizations() int {
	return len(d.ListOrganizations())
}

func (d *Database) AllOrganizations() []organization.Organization {
	Organizations_id := make([]organization.Organization, 0)

	docs, err := d.FindDoc("", "FOR c IN "+OrganizationColl+" return c")
	if err != nil {
		return []organization.Organization{}
	}

	for k, _ := range docs {
		t, err := d.GetOrganization(k)
		if err != nil {
			return []organization.Organization{}
		}
		Organizations_id = append(Organizations_id, t)
	}

	return Organizations_id
}
