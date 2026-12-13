/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"net/http"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// PasswordForm is the change of the password of the signed in user.
type PasswordForm struct {
	CurrentPassword string `json:"current_password" form:"current_password" binding:"Required;MaxSize(255)"`
	Password        string `json:"password" form:"password" binding:"Required;MinSize(8);MaxSize(255)"`
	PasswordConfirm string `json:"password_confirm" form:"password_confirm"`
}

// ChangePassword changes the password of the signed in user (every
// profile): the current password is required, so a stolen API token or
// session isn't enough to take the account.
func ChangePassword(f PasswordForm, c *context.Context, db *database.Database) error {
	if !c.IsLogged || c.User == nil {
		c.NoPermission()
		return nil
	}

	// With the validation of the users done outside (reverse proxy) the
	// password isn't used.
	if s, err := db.Driver.GetSettingByKey(setting.SYSTEM_SIGNIN_ONLY_USERVALIDATION); err == nil && s.IsEnabled() {
		c.APIActionFailed(c.User.ID, "user",
			"The passwords are managed outside of Mottainai.", "", http.StatusConflict)
		return nil
	}

	if f.PasswordConfirm != "" && f.Password != f.PasswordConfirm {
		c.APIActionFailed(c.User.ID, "user", "Passwords don't match", "", http.StatusBadRequest)
		return nil
	}

	u, err := db.Driver.GetUser(c.User.ID)
	if err != nil {
		c.NotFound()
		return nil
	}
	if ok, _ := u.VerifyPassword(f.CurrentPassword); !ok {
		c.APIActionFailed(u.ID, "user", "Wrong current password", "", http.StatusForbidden)
		return nil
	}
	if f.Password == f.CurrentPassword {
		c.APIActionFailed(u.ID, "user", "The new password must be different", "", http.StatusBadRequest)
		return nil
	}

	u.Password = f.Password
	if err := u.SaltPassword(); err != nil {
		return err
	}
	if err := db.Driver.UpdateUser(u.ID, map[string]interface{}{"password": u.Password}); err != nil {
		return err
	}
	c.APIActionSuccess()
	return nil
}
