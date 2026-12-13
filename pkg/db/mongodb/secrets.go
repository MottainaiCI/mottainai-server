/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	secret "github.com/MottainaiCI/mottainai-server/pkg/secret"
)

func setSecretID(s *secret.Secret, id string) { s.ID = id }

func (d *Database) IndexSecret() {
	d.AddIndex(SecretColl, []string{"name"})
	d.AddIndex(SecretColl, []string{"owner_id"})
}

func (d *Database) InsertSecret(t *secret.Secret) (string, error) {
	return d.CreateSecret(t.ToMap())
}

func (d *Database) CreateSecret(t map[string]interface{}) (string, error) {
	return d.InsertDoc(SecretColl, t)
}

func (d *Database) DeleteSecret(docID string) error {
	t, err := d.GetSecret(docID)
	if err != nil {
		return err
	}
	t.Clear()
	return d.DeleteDoc(SecretColl, docID)
}

func (d *Database) UpdateSecret(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(SecretColl, docID, t)
}

func (d *Database) GetSecretByUserID(id string) (secret.Secret, error) {
	res, err := d.GetSecretsByUserID(id)
	if err != nil {
		return secret.Secret{}, err
	} else if len(res) == 0 {
		return secret.Secret{}, errors.New("No secretname found")
	}
	return res[0], nil
}

func (d *Database) GetSecretByName(name string) (secret.Secret, error) {
	res, err := d.GetSecretsByName(name)
	if err != nil {
		return secret.Secret{}, err
	} else if len(res) == 0 {
		return secret.Secret{}, errors.New("No secretname found")
	}
	return res[0], nil
}

func (d *Database) GetSecretsByField(field, name string) ([]secret.Secret, error) {
	filter, err := fieldFilter(field, name)
	if err != nil {
		return nil, err
	}
	return findAs(d, SecretColl, filter, nil, secret.NewSecretFromMap, setSecretID)
}

func (d *Database) GetSecretsByName(name string) ([]secret.Secret, error) {
	return d.GetSecretsByField("name", name)
}

func (d *Database) GetSecretsByUserID(id string) ([]secret.Secret, error) {
	return d.GetSecretsByField("owner_id", id)
}

func (d *Database) GetSecret(docID string) (secret.Secret, error) {
	doc, err := d.GetDoc(SecretColl, docID)
	if err != nil {
		return secret.Secret{}, err
	}
	t := secret.NewSecretFromMap(doc)
	t.ID = docID
	return t, nil
}

func (d *Database) ListSecrets() []dbcommon.DocItem {
	return d.ListDocs(SecretColl)
}

func (d *Database) CountSecrets() int {
	n, _ := d.Count(SecretColl, nil)
	return n
}

func (d *Database) AllSecrets() []secret.Secret {
	return allAs(d, SecretColl, nil, secret.NewSecretFromMap, setSecretID)
}
