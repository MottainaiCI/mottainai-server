/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package settingsapi

import (
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

func ShowAll(ctx *context.Context, db *database.Database) {
	ctx.JSON(200, db.Driver.AllSettings())
}

func APICreate(ctx *context.Context, db *database.Database, s Setting) error {

	id, err := db.Driver.InsertSetting(&setting.Setting{Key: s.Key, Value: s.Value})
	if err != nil {
		return err
	}

	ctx.APICreationSuccess(id, "setting")
	return nil
}

func APIRemove(db *database.Database, ctx *context.Context) error {
	key := ctx.Param("key")
	uuu, err := db.Driver.GetSettingByKey(key)
	if err != nil {
		return err
	}

	err = db.Driver.DeleteSetting(uuu.ID)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}

func APIUpdate(ctx *context.Context, db *database.Database, s Setting) error {
	uuu, err := db.Driver.GetSettingByKey(s.Key)
	if err != nil {
		return err
	}

	uuu.Key = s.Key
	uuu.Value = s.Value
	err = db.Driver.UpdateSetting(uuu.ID, uuu.ToMap())
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
