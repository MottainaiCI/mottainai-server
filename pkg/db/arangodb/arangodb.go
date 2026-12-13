/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package arangodb

import (
	"context"
	"crypto/tls"
	"fmt"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	"github.com/MottainaiCI/mottainai-server/pkg/entities"

	arango "github.com/arangodb/go-driver"
	"github.com/arangodb/go-driver/http"
)

type Database struct {
	Endpoints                []string
	Database, DBUser, DBPass string
	CertPath, KeyPath        string
}

// Collections of the entities managed with the generic document API
// (pkg/orgmanager).
const (
	NamespaceColl = "Namespaces"
	StorageColl   = "Storages"
)

var Collections = []string{
	WebHookColl, TaskColl, SecretColl,
	UserColl, PlansColl, PipelinesColl, NodeColl, NamespaceColl,
	TokenColl, ArtefactColl, StorageColl, OrganizationColl,
	SettingColl, QueueColl, NodeQueuesColl,
	ProjectColl, TaskStatsColl, ResourceACLColl, AgentTokenColl,
	BootstrapColl,
}

func (d *Database) GetCollectionName(entity entities.MottainaiEntity) (ans string) {
	switch entity {
	case entities.Webhooks:
		ans = WebHookColl
	case entities.Tasks:
		ans = TaskColl
	case entities.Secrets:
		ans = SecretColl
	case entities.Users:
		ans = UserColl
	case entities.Plans:
		ans = PlansColl
	case entities.Pipelines:
		ans = PipelinesColl
	case entities.Nodes:
		ans = NodeColl
	case entities.Namespaces:
		ans = NamespaceColl
	case entities.Tokens:
		ans = TokenColl
	case entities.Artefacts:
		ans = ArtefactColl
	case entities.Storages:
		ans = StorageColl
	case entities.Organizations:
		ans = OrganizationColl
	case entities.Settings:
		ans = SettingColl
	case entities.Queues:
		ans = QueueColl
	case entities.NodeQueues:
		ans = NodeQueuesColl
	case entities.Projects:
		ans = ProjectColl
	}
	return
}

func New(db, u, p, cp, kp string, e []string) *Database {
	return &Database{Database: db, Endpoints: e, CertPath: cp, KeyPath: kp, DBUser: u, DBPass: p}
}

func (d *Database) createCollections() error {
	for _, c := range Collections {
		ctx := context.Background()
		found, err := d.DB().CollectionExists(ctx, c)
		if err != nil {
			return err
		}

		if !found {
			ctx := context.Background()
			// TODO: More options
			options := &arango.CreateCollectionOptions{ /* ... */ }
			_, err := d.DB().CreateCollection(ctx, c, options)
			if err != nil {
				return err
			}
		}

	}
	return nil
}
func (d *Database) Init() {

	d.createCollections()

	d.IndexPlan()
	d.IndexTask()
	d.IndexNode()
	d.IndexArtefacts()
	d.IndexUser()
	d.IndexToken()
	d.IndexOrganization()
	d.IndexSetting()
	d.IndexPipeline()
	d.IndexSecret()
	d.IndexWebHook()
	d.IndexNodeQueue()
	d.IndexQueue()
	d.IndexProject()
	d.IndexTaskStats()
	d.IndexResourceACL()
	d.IndexProjectItems()
	d.IndexAgent()
}

func (d *Database) AddIndex(coll string, i []string) error {
	ctx := context.Background()

	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}
	// TODO: More options
	_, _, err = col.EnsureSkipListIndex(ctx, i, &arango.EnsureSkipListIndexOptions{})

	return err
}

var Instance arango.Database
var Client arango.Client

func (d *Database) GetClient() arango.Client {
	if Client != nil {
		return Client
	}
	config := &tls.Config{}

	if len(d.CertPath) > 0 && len(d.KeyPath) > 0 {
		cer, err := tls.LoadX509KeyPair(d.CertPath, d.KeyPath)
		if err != nil {
			panic(err)
		}
		config = &tls.Config{Certificates: []tls.Certificate{cer}}
	}
	// for now be fatal with DB errors
	conn, err := http.NewConnection(http.ConnectionConfig{
		Endpoints: d.Endpoints,
		TLSConfig: config,
	})
	if err != nil {
		panic(err)
	}

	arangoConfig := arango.ClientConfig{Connection: conn}

	if len(d.DBUser) > 0 && len(d.DBPass) > 0 {
		arangoConfig.Authentication = arango.BasicAuthentication(d.DBUser, d.DBPass)
	}

	c, err := arango.NewClient(arangoConfig)
	if err != nil {
		panic(err)
	}

	Client = c
	return c
}

func (d *Database) DB() arango.Database {
	if Instance != nil {
		return Instance
	}
	c := d.GetClient()
	ctx := context.Background()

	ok, err := c.DatabaseExists(ctx, d.Database)
	if err != nil {
		panic(err)
	}

	if !ok {
		_, err = c.CreateDatabase(ctx, d.Database, &arango.CreateDatabaseOptions{})
		if err != nil {
			panic(err)
		}
	}

	db, err := c.Database(ctx, d.Database)
	if err != nil {
		panic(err)
	}
	Instance = db
	return db
}

func (d *Database) UseCol(coll string) (arango.Collection, error) {
	ctx := context.Background()
	col, err := d.DB().Collection(ctx, coll)
	if err != nil {
		return nil, err
	}
	return col, err
}

func (d *Database) InsertDoc(coll string, t map[string]interface{}) (string, error) {
	// Insert document (afterwards the docID uniquely identifies the document and will never change)
	col, err := d.UseCol(coll)
	if err != nil {
		return "", err
	}

	// FIXME: We need to get rid of this from the schema e.g. with a factory that builds object consumed here
	delete(t, "ID")
	delete(t, "id")

	ctx := context.Background()
	meta, err := col.CreateDocument(ctx, t)
	if err != nil {
		return "", err
	}
	return meta.Key, err
}

func (d *Database) RestoreDoc(coll, id string, t map[string]interface{}) error {
	// Insert document (afterwards the docID uniquely identifies the document and will never change)
	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}

	_key := ""
	if _, ok := t["ID"]; ok {
		_key = t["ID"].(string)
	} else if _, ok = t["id"]; ok {
		_key = t["id"].(string)
	}

	if _key != "" {
		t["_key"] = _key
	}

	ctx := context.Background()
	_, err = col.CreateDocument(ctx, t)
	if err != nil {
		return err
	}
	return err
}

func (d *Database) FindDoc(coll string, searchquery string) (map[string]interface{}, error) {
	return d.FindDocBind(searchquery, nil)
}

// FindDocBind runs the query with the bind variables: the values from
// the users must be always passed as bind variables.
func (d *Database) FindDocBind(searchquery string, bindVars map[string]interface{}) (map[string]interface{}, error) {
	res := make(map[string]interface{})
	ctx := context.Background()
	cursor, err := d.DB().Query(ctx, searchquery, bindVars)
	if err != nil {
		return nil, err
	}
	defer cursor.Close()
	for {
		var doc interface{}
		meta, err := cursor.ReadDocument(ctx, &doc)
		if arango.IsNoMoreDocuments(err) {
			break
		} else if err != nil {
			return nil, err
		}
		res[meta.Key] = doc
	}

	return res, nil
}

func (d *Database) FindDocSorted(query string) ([]interface{}, error) {
	res := make([]interface{}, 0)
	ctx := context.Background()
	cursor, err := d.DB().Query(ctx, query, nil)
	if err != nil {
		return nil, err
	}
	defer cursor.Close()
	for {
		var doc interface{}
		_, err := cursor.ReadDocument(ctx, &doc)
		if arango.IsNoMoreDocuments(err) {
			break
		} else if err != nil {
			return nil, err
		}
		res = append(res, doc)
	}

	return res, nil
}

func (d *Database) DeleteDoc(coll string, docID string) error {
	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}

	ctx := context.Background()
	_, err = col.RemoveDocument(ctx, docID)
	if err != nil {
		return err
	}
	return nil
}

func (d *Database) GetDoc(coll string, docID string) (map[string]interface{}, error) {
	var doc map[string]interface{}
	col, err := d.UseCol(coll)
	if err != nil {
		return doc, err
	}

	ctx := context.Background()
	_, err = col.ReadDocument(ctx, docID, &doc)
	if err != nil {
		return doc, err
	}

	return doc, nil

}

func (d *Database) UpdateDoc(coll string, docID string, t map[string]interface{}) error {
	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}
	ctx := context.Background()
	_, err = col.UpdateDocument(ctx, docID, t)
	return err
}

func (d *Database) ReplaceDoc(coll string, docID string, t map[string]interface{}) error {
	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}

	ctx := context.Background()

	_, err = col.ReplaceDocument(ctx, docID, t)
	if err != nil {
		return err
	}
	return nil
}

func (d *Database) ListDocs(coll string) []dbcommon.DocItem {
	tasks_id := make([]dbcommon.DocItem, 0)

	docs, err := d.FindDoc("", "FOR c IN "+coll+" return c")
	if err != nil {
		return []dbcommon.DocItem{}
	}

	for k, v := range docs {
		tasks_id = append(tasks_id, dbcommon.DocItem{Id: k, Content: fmt.Sprintf("%v", v)})
	}

	return tasks_id
}

func (d *Database) DropColl(coll string) error {
	col, err := d.UseCol(coll)
	if err != nil {
		return err
	}
	err = col.Remove(nil)
	if err != nil {
		return err
	}
	return nil
}

func (d *Database) Count(collection string) (int, error) {
	query := fmt.Sprintf(`RETURN LENGTH(%s)`, collection)
	ctx := context.Background()
	cursor, err := d.DB().Query(ctx, query, nil)
	if err != nil {
		return 0, err
	}
	defer cursor.Close()
	var doc interface{}
	_, err = cursor.ReadDocument(ctx, &doc)
	if err != nil {
		return 0, err
	}
	return int(doc.(float64)), nil
}

func (d *Database) CollectCount(collection string, column string) (map[string]interface{}, error) {
	query := fmt.Sprintf(`FOR t IN %[1]s
		COLLECT %[2]s = t.%[2]s WITH COUNT INTO length
		RETURN {
			"%[2]s" : %[2]s,
			"count" : length
		}
	`, collection, column)

	res := make(map[string]interface{})
	ctx := context.Background()
	cursor, err := d.DB().Query(ctx, query, nil)
	if err != nil {
		return nil, err
	}
	defer cursor.Close()

	for {
		var doc interface{}
		_, err := cursor.ReadDocument(ctx, &doc)
		if arango.IsNoMoreDocuments(err) {
			break
		} else if err != nil {
			return nil, err
		}
		row := doc.(map[string]interface{})
		res[row[column].(string)] = row["count"]
	}

	return res, nil
}
