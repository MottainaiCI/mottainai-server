/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"errors"
	"fmt"
	"os"

	arango "github.com/arangodb/go-driver"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"

	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

var UserColl = "Users"

func (d *Database) IndexUser() {
	// The name of the users is unique in the platform.
	if err := d.EnsureUniqueIndex(UserColl, []string{"name"}); err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: unique index of the user names not created (duplicated names?): %s\n", err)
	}
	d.AddIndex(UserColl, []string{"email"})
	d.AddIndex(UserColl, []string{"ownerid"}) // TODO: Display MY tasks and public (global) if admin0
	d.AddIndex(UserColl, []string{"is_admin"})
	d.AddIndex(UserColl, []string{"is_manager"})
}

func (d *Database) InsertAndSaltUser(t *user.User) (string, error) {
	if err := t.SaltPassword(); err != nil {
		return "", err
	}

	return d.InsertUser(t)
}

func (d *Database) InsertUser(t *user.User) (string, error) {
	// The users of the external providers (LDAP, OAuth) don't have a
	// local password: they have at least an identity.
	if len(t.Name) == 0 || (len(t.Password) == 0 && len(t.Identities) == 0) {
		return "", errors.New("No username or password for user")
	}
	if u, e := d.GetUserByName(t.Name); e == nil && len(u.Name) != 0 {
		return "", errors.New("User already exists")
	}

	if u, e := d.GetUserByEmail(t.Email); e == nil && len(u.Name) != 0 {
		return "", errors.New("E-mail belongs to another account")
	}

	return d.CreateUser(t.ToMap())
}

func (d *Database) CreateUser(t map[string]interface{}) (string, error) {
	id, err := d.InsertDoc(UserColl, t)
	if arango.IsConflict(err) {
		// Unique index: concurrent creation of the same name.
		return "", errors.New("User already exists")
	}
	return id, err
}

func (d *Database) DeleteUser(docID string) error {

	t, err := d.GetUser(docID)
	if err != nil {
		return err
	}

	t.Clear()
	return d.DeleteDoc(UserColl, docID)
}

func (d *Database) UpdateUser(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(UserColl, docID, t)
}

func (d *Database) SignIn(name, password string) (user.User, error) {
	res, err := d.GetUsersByName(name)
	if err != nil {
		return user.User{}, err
	}
	if len(res) == 0 {
		return user.User{}, errors.New("Wrong username or password")
	}

	u := res[0]
	if ok, newSalt := u.VerifyPassword(password); ok {
		if len(newSalt) > 0 {
			err := d.UpdateUser(u.ID, map[string]interface{}{"password": newSalt})
			if err != nil {
				return u, errors.New("Error while updating salt:" + newSalt)
			}
		}
		return u, nil
	} else {
		return user.User{}, errors.New("Wrong username or password")
	}
}

func (d *Database) GetUsersByField(field, name string) ([]user.User, error) {
	var res []user.User
	// The value is a bind variable: the names come from the API.
	if !fieldRegex.MatchString(field) {
		return res, errors.New("invalid field " + field)
	}
	err := d.query(`FOR c IN @@coll FILTER c.`+field+` == @value RETURN c`,
		map[string]interface{}{"@coll": UserColl, "value": name},
		func(id string, doc map[string]interface{}) {
			u := user.NewUserFromMap(cleanArangoDoc(doc))
			u.ID = id
			res = append(res, u)
		})
	return res, err
}

func (d *Database) GetUserByName(name string) (user.User, error) {
	res, err := d.GetUsersByName(name)
	if err != nil {
		return user.User{}, err
	} else if len(res) == 0 {
		return user.User{}, errors.New("No username found")
	} else {
		return res[0], nil
	}
}

func (d *Database) GetUserByEmail(email string) (user.User, error) {
	res, err := d.GetUsersByEmail(email)
	if err != nil {
		return user.User{}, err
	} else if len(res) == 0 {
		return user.User{}, errors.New("No username found")
	} else {
		return res[0], nil
	}
}

func (d *Database) GetUsersByEmail(email string) ([]user.User, error) {
	return d.GetUsersByField("email", email)
}

func (d *Database) GetUsersByName(name string) ([]user.User, error) {
	return d.GetUsersByField("name", name)
}

// TODO: To replace with a specific collection to index search
func (d *Database) GetUserByIdentity(identity_type, id string) (user.User, error) {
	all := d.AllUsers()
	var res []user.User
	for _, u := range all {
		if i, ok := u.Identities[identity_type]; ok && i.ID == id {
			res = append(res, u)
		}
	}
	if len(res) > 1 {
		return user.User{}, errors.New("More than one user match with same id")
	}
	if len(res) == 0 {
		return user.User{}, errors.New("No user id found")
	}
	return res[0], nil
}

func (d *Database) GetUser(docID string) (user.User, error) {
	doc, err := d.GetDoc(UserColl, docID)
	if err != nil {
		return user.User{}, err
	}
	t := user.NewUserFromMap(doc)
	t.ID = docID
	return t, err
}

func (d *Database) ListUsers() []dbcommon.DocItem {
	return d.ListDocs(UserColl)
}

// TODO: Change it, expensive for now
func (d *Database) CountUsers() int {
	return len(d.ListUsers())
}

func (d *Database) AllUsers() []user.User {
	Users_id := make([]user.User, 0)

	docs, err := d.FindDoc("", "FOR c IN "+UserColl+" return c")
	if err != nil {
		return Users_id
	}

	for k, _ := range docs {
		t, err := d.GetUser(k)
		if err != nil {
			return Users_id
		}
		Users_id = append(Users_id, t)
	}

	return Users_id
}
