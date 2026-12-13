/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"errors"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	webhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"
)

func setWebHookID(w *webhook.WebHook, id string) { w.ID = id }

func (d *Database) IndexWebHook() {
	d.AddIndex(WebHookColl, []string{"key"})
	d.AddIndex(WebHookColl, []string{"url"})
	d.AddIndex(WebHookColl, []string{"owner_id"})
}

func (d *Database) InsertWebHook(t *webhook.WebHook) (string, error) {
	return d.CreateWebHook(t.ToMap())
}

func (d *Database) CreateWebHook(t map[string]interface{}) (string, error) {
	return d.InsertDoc(WebHookColl, t)
}

func (d *Database) DeleteWebHook(docID string) error {
	t, err := d.GetWebHook(docID)
	if err != nil {
		return err
	}
	t.Clear()
	return d.DeleteDoc(WebHookColl, docID)
}

func (d *Database) UpdateWebHook(docID string, t map[string]interface{}) error {
	return d.UpdateDoc(WebHookColl, docID, t)
}

func firstWebHook(res []webhook.WebHook, err error) (webhook.WebHook, error) {
	if err != nil {
		return webhook.WebHook{}, err
	} else if len(res) == 0 {
		return webhook.WebHook{}, errors.New("No webhookname found")
	}
	return res[0], nil
}

func (d *Database) GetWebHookByKey(name string) (webhook.WebHook, error) {
	return firstWebHook(d.GetWebHooksByKey(name))
}

func (d *Database) GetWebHookByURL(url string) (webhook.WebHook, error) {
	return firstWebHook(d.GetWebHooksByURL(url))
}

func (d *Database) GetWebHookByUserID(id string) (webhook.WebHook, error) {
	return firstWebHook(d.GetWebHooksByUserID(id))
}

func (d *Database) GetWebHooksByField(field, name string) ([]webhook.WebHook, error) {
	filter, err := fieldFilter(field, name)
	if err != nil {
		return nil, err
	}
	return findAs(d, WebHookColl, filter, nil, webhook.NewWebHookFromMap, setWebHookID)
}

func (d *Database) GetWebHooksByKey(name string) ([]webhook.WebHook, error) {
	return d.GetWebHooksByField("key", name)
}

func (d *Database) GetWebHooksByURL(name string) ([]webhook.WebHook, error) {
	return d.GetWebHooksByField("url", name)
}

func (d *Database) GetWebHooksByUserID(id string) ([]webhook.WebHook, error) {
	return d.GetWebHooksByField("owner_id", id)
}

func (d *Database) GetWebHook(docID string) (webhook.WebHook, error) {
	doc, err := d.GetDoc(WebHookColl, docID)
	if err != nil {
		return webhook.WebHook{}, err
	}
	t := webhook.NewWebHookFromMap(doc)
	t.ID = docID
	return t, nil
}

func (d *Database) ListWebHooks() []dbcommon.DocItem {
	return d.ListDocs(WebHookColl)
}

func (d *Database) CountWebHooks() int {
	n, _ := d.Count(WebHookColl, nil)
	return n
}

func (d *Database) AllWebHooks() []webhook.WebHook {
	return allAs(d, WebHookColl, nil, webhook.NewWebHookFromMap, setWebHookID)
}
