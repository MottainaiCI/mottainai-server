/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func setSettingID(s *setting.Setting, id string) { s.ID = id }

func (d *Database) IndexSetting() {
	d.AddIndex(SettingColl, []string{"key"})
	d.AddIndex(SettingColl, []string{"value"})
}

func (d *Database) InsertSetting(t *setting.Setting) (string, error) {
	if _, e := d.GetSettingByKey(t.Key); e == nil {
		return "", errors.New("Setting already exist")
	}
	return d.CreateSetting(t.ToMap())
}

func (d *Database) CreateSetting(t map[string]interface{}) (string, error) {
	return d.InsertDoc(SettingColl, t)
}

func (d *Database) DeleteSetting(docID string) error {
	t, err := d.GetSetting(docID)
	if err != nil {
		return err
	}
	t.Clear()
	return d.DeleteDoc(SettingColl, docID)
}

func (d *Database) UpdateSetting(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(SettingColl, docID, t)
}

func (d *Database) GetSettingByKey(name string) (setting.Setting, error) {
	res, err := d.GetSettingsByKey(name)
	if err != nil {
		return setting.Setting{}, err
	} else if len(res) == 0 {
		return setting.Setting{}, errors.New("No settingname found")
	}
	return res[0], nil
}

func (d *Database) GetSettingByUserID(id string) (setting.Setting, error) {
	res, err := d.GetSettingsByUserID(id)
	if err != nil {
		return setting.Setting{}, err
	} else if len(res) == 0 {
		return setting.Setting{}, errors.New("No settingname found")
	}
	return res[0], nil
}

func (d *Database) GetSettingsByField(field, name string) ([]setting.Setting, error) {
	filter, err := fieldFilter(field, name)
	if err != nil {
		return nil, err
	}
	return findAs(d, SettingColl, filter, nil, setting.NewSettingFromMap, setSettingID)
}

func (d *Database) GetSettingsByKey(name string) ([]setting.Setting, error) {
	return d.GetSettingsByField("key", name)
}

func (d *Database) GetSettingsByUserID(id string) ([]setting.Setting, error) {
	return d.GetSettingsByField("user_id", id)
}

func (d *Database) GetSetting(docID string) (setting.Setting, error) {
	doc, err := d.GetDoc(SettingColl, docID)
	if err != nil {
		return setting.Setting{}, err
	}
	t := setting.NewSettingFromMap(doc)
	t.ID = docID
	return t, nil
}

func (d *Database) ListSettings() []dbcommon.DocItem {
	return d.ListDocs(SettingColl)
}

func (d *Database) CountSettings() int {
	n, _ := d.Count(SettingColl, nil)
	return n
}

func (d *Database) AllSettings() []setting.Setting {
	return allAs(d, SettingColl, nil, setting.NewSettingFromMap, setSettingID)
}
