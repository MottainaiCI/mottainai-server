/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	token "github.com/MottainaiCI/mottainai-server/pkg/token"
)

func setTokenID(t *token.Token, id string) { t.ID = id }

func (d *Database) IndexToken() {
	d.AddIndex(TokenColl, []string{"key"})
	d.AddIndex(TokenColl, []string{"user_id"})
}

func (d *Database) InsertToken(t *token.Token) (string, error) {
	return d.CreateToken(t.ToMap())
}

func (d *Database) CreateToken(t map[string]interface{}) (string, error) {
	return d.InsertDoc(TokenColl, t)
}

func (d *Database) DeleteToken(docID string) error {
	t, err := d.GetToken(docID)
	if err != nil {
		return err
	}
	t.Clear()
	return d.DeleteDoc(TokenColl, docID)
}

func (d *Database) UpdateToken(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(TokenColl, docID, t)
}

func (d *Database) GetTokenByKey(name string) (token.Token, error) {
	res, err := d.GetTokensByKey(name)
	if err != nil {
		return token.Token{}, err
	} else if len(res) == 0 {
		return token.Token{}, errors.New("No tokenname found")
	}
	return res[0], nil
}

func (d *Database) GetTokenByUserID(id string) (token.Token, error) {
	res, err := d.GetTokensByUserID(id)
	if err != nil {
		return token.Token{}, err
	} else if len(res) == 0 {
		return token.Token{}, errors.New("No tokenname found")
	}
	return res[0], nil
}

func (d *Database) GetTokensByField(field, name string) ([]token.Token, error) {
	filter, err := fieldFilter(field, name)
	if err != nil {
		return nil, err
	}
	return findAs(d, TokenColl, filter, nil, token.NewTokenFromMap, setTokenID)
}

func (d *Database) GetTokensByKey(name string) ([]token.Token, error) {
	return d.GetTokensByField("key", name)
}

func (d *Database) GetTokensByUserID(id string) ([]token.Token, error) {
	return d.GetTokensByField("user_id", id)
}

func (d *Database) GetToken(docID string) (token.Token, error) {
	doc, err := d.GetDoc(TokenColl, docID)
	if err != nil {
		return token.Token{}, err
	}
	t := token.NewTokenFromMap(doc)
	t.ID = docID
	return t, nil
}

func (d *Database) ListTokens() []dbcommon.DocItem {
	return d.ListDocs(TokenColl)
}

func (d *Database) CountTokens() int {
	n, _ := d.Count(TokenColl, nil)
	return n
}

func (d *Database) AllTokens() []token.Token {
	return allAs(d, TokenColl, nil, token.NewTokenFromMap, setTokenID)
}
