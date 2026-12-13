/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"
	"fmt"
	"os"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"regexp"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

func setUserID(u *user.User, id string) { u.ID = id }

func (d *Database) IndexUser() {
	// The name of the users is unique in the platform.
	if err := d.AddUniqueIndex(UserColl, []string{"name"}); err != nil {
		// A non unique index of the previous versions: replaced.
		ctx, cancel := d.context()
		derr := d.Coll(UserColl).Indexes().DropOne(ctx, "name_1")
		cancel()
		if derr == nil {
			err = d.AddUniqueIndex(UserColl, []string{"name"})
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: unique index of the user names not created (duplicated names?): %s\n", err)
		}
	}
	d.AddIndex(UserColl, []string{"email"})
	d.AddIndex(UserColl, []string{"ownerid"})
	d.AddIndex(UserColl, []string{"is_admin"})
	d.AddIndex(UserColl, []string{"is_manager"})
	d.AddIndex(UserColl, []string{"identities.github.identity_id"})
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
	if mongo.IsDuplicateKeyError(err) {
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
	}
	return user.User{}, errors.New("Wrong username or password")
}

func (d *Database) GetUsersByField(field, name string) ([]user.User, error) {
	filter, err := fieldFilter(field, name)
	if err != nil {
		return nil, err
	}
	return findAs(d, UserColl, filter, nil, user.NewUserFromMap, setUserID)
}

func (d *Database) GetUserByName(name string) (user.User, error) {
	res, err := d.GetUsersByName(name)
	if err != nil {
		return user.User{}, err
	} else if len(res) == 0 {
		return user.User{}, errors.New("No username found")
	}
	return res[0], nil
}

func (d *Database) GetUserByEmail(email string) (user.User, error) {
	res, err := d.GetUsersByEmail(email)
	if err != nil {
		return user.User{}, err
	} else if len(res) == 0 {
		return user.User{}, errors.New("No username found")
	}
	return res[0], nil
}

func (d *Database) GetUsersByEmail(email string) ([]user.User, error) {
	return d.GetUsersByField("email", email)
}

func (d *Database) GetUsersByName(name string) ([]user.User, error) {
	return d.GetUsersByField("name", name)
}

var identityTypeRegex = regexp.MustCompile(`^[a-z0-9_-]+$`)

// GetUserByIdentity returns the user with the external identity (e.g.
// github) id. It fails if more users have the same identity.
func (d *Database) GetUserByIdentity(identity_type, id string) (user.User, error) {
	if !identityTypeRegex.MatchString(identity_type) || id == "" {
		return user.User{}, errors.New("invalid identity")
	}
	res, err := findAs(d, UserColl,
		bson.M{"identities." + identity_type + ".identity_id": id}, nil,
		user.NewUserFromMap, setUserID)
	if err != nil {
		return user.User{}, err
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
	return t, nil
}

func (d *Database) ListUsers() []dbcommon.DocItem {
	return d.ListDocs(UserColl)
}

func (d *Database) CountUsers() int {
	n, _ := d.Count(UserColl, nil)
	return n
}

func (d *Database) AllUsers() []user.User {
	return allAs(d, UserColl, nil, user.NewUserFromMap, setUserID)
}
