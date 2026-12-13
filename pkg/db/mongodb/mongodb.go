/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package mongodb implements the Mottainai DatabaseDriver over MongoDB.
//
// Every document uses a string _id (an ObjectID in hex format) so that
// the IDs exposed by the API are opaque strings like with the other
// drivers. Documents returned by the helpers are normalized to the same
// types returned by the JSON based drivers (float64 numbers,
// []interface{} arrays and map[string]interface{} objects) so that the
// existing NewFromMap() functions of the entities work unchanged.
package mongodb

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	"github.com/MottainaiCI/mottainai-server/pkg/entities"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	WebHookColl      = "WebHooks"
	TaskColl         = "Tasks"
	SecretColl       = "Secrets"
	UserColl         = "Users"
	PlansColl        = "Plans"
	PipelinesColl    = "Pipelines"
	NodeColl         = "Nodes"
	NamespaceColl    = "Namespaces"
	TokenColl        = "Tokens"
	ArtefactColl     = "Artefacts"
	StorageColl      = "Storages"
	OrganizationColl = "Organizations"
	SettingColl      = "Settings"
	QueueColl        = "Queues"
	NodeQueuesColl   = "NodeQueues"
	ProjectColl      = "Projects"
	TaskStatsColl    = "TaskStatsDaily"
	ResourceACLColl  = "ResourceACLs"
)

var Collections = []string{
	WebHookColl, TaskColl, SecretColl,
	UserColl, PlansColl, PipelinesColl, NodeColl, NamespaceColl,
	TokenColl, ArtefactColl, StorageColl, OrganizationColl,
	SettingColl, QueueColl, NodeQueuesColl, ProjectColl,
	TaskStatsColl, ResourceACLColl, AgentTokenColl,
}

// Doc is a document with its id.
type Doc struct {
	ID   string
	Data map[string]interface{}
}

type Database struct {
	Config  *setting.Config
	URI     string
	Name    string
	Timeout time.Duration

	client *mongo.Client
	db     *mongo.Database
}

func New(config *setting.Config) (*Database, error) {
	dbcfg := config.GetDatabase()
	if dbcfg.MongoURI == "" {
		return nil, errors.New("db.mongo_uri is mandatory with mongodb engine")
	}
	name := dbcfg.DatabaseName
	if name == "" {
		name = "mottainai"
	}
	timeout := time.Duration(dbcfg.MongoTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	opts := options.Client().ApplyURI(dbcfg.MongoURI).
		SetConnectTimeout(timeout).
		SetServerSelectionTimeout(timeout)
	if dbcfg.MongoMaxPoolSize > 0 {
		opts.SetMaxPoolSize(dbcfg.MongoMaxPoolSize)
	}
	if dbcfg.User != "" {
		opts.SetAuth(options.Credential{
			Username: dbcfg.User,
			Password: dbcfg.Password,
		})
	}
	if dbcfg.MongoTLSCAFile != "" || (dbcfg.CertPath != "" && dbcfg.KeyPath != "") {
		tlsCfg, err := tlsConfig(dbcfg)
		if err != nil {
			return nil, err
		}
		opts.SetTLSConfig(tlsCfg)
	}

	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, fmt.Errorf("error on connect to mongodb: %w", err)
	}

	return &Database{
		Config:  config,
		URI:     dbcfg.MongoURI,
		Name:    name,
		Timeout: timeout,
		client:  client,
		db:      client.Database(name),
	}, nil
}

func tlsConfig(dbcfg *setting.DatabaseConfig) (*tls.Config, error) {
	ans := &tls.Config{MinVersion: tls.VersionTLS12}
	if dbcfg.MongoTLSCAFile != "" {
		data, err := os.ReadFile(dbcfg.MongoTLSCAFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(data) {
			return nil, errors.New("invalid CA file " + dbcfg.MongoTLSCAFile)
		}
		ans.RootCAs = pool
	}
	if dbcfg.CertPath != "" && dbcfg.KeyPath != "" {
		cert, err := tls.LoadX509KeyPair(dbcfg.CertPath, dbcfg.KeyPath)
		if err != nil {
			return nil, err
		}
		ans.Certificates = []tls.Certificate{cert}
	}
	return ans, nil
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

func (d *Database) Init() {
	ctx, cancel := d.context()
	defer cancel()
	if err := d.client.Ping(ctx, readpref.Primary()); err != nil {
		panic(fmt.Errorf("mongodb not reachable: %w", err))
	}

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

func (d *Database) Close() error {
	ctx, cancel := d.context()
	defer cancel()
	return d.client.Disconnect(ctx)
}

// Drop removes the whole database (used by the tests).
func (d *Database) Drop() error {
	ctx, cancel := d.context()
	defer cancel()
	return d.db.Drop(ctx)
}

func (d *Database) context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d.Timeout)
}

func (d *Database) Coll(name string) *mongo.Collection {
	return d.db.Collection(name)
}

// AddIndex creates an ascending index over the fields.
func (d *Database) AddIndex(coll string, fields []string) error {
	return d.addIndex(coll, fields, false)
}

// AddUniqueIndex creates an unique ascending index over the fields.
func (d *Database) AddUniqueIndex(coll string, fields []string) error {
	return d.addIndex(coll, fields, true)
}

func (d *Database) addIndex(coll string, fields []string, unique bool) error {
	keys := bson.D{}
	for _, f := range fields {
		keys = append(keys, bson.E{Key: f, Value: 1})
	}
	ctx, cancel := d.context()
	defer cancel()
	model := mongo.IndexModel{Keys: keys}
	if unique {
		model.Options = options.Index().SetUnique(true)
	}
	_, err := d.Coll(coll).Indexes().CreateOne(ctx, model)
	return err
}

// Normalize converts a decoded bson document to the same structure
// returned by the JSON based drivers.
func Normalize(doc bson.M) (map[string]interface{}, error) {
	ans := map[string]interface{}{}
	data, err := bson.MarshalExtJSON(doc, false, false)
	if err != nil {
		return ans, err
	}
	err = json.Unmarshal(data, &ans)
	return ans, err
}

func cleanDoc(t map[string]interface{}) map[string]interface{} {
	ans := make(map[string]interface{}, len(t))
	for k, v := range t {
		switch k {
		case "ID", "id", "_id", "_key":
			continue
		}
		ans[k] = v
	}
	return ans
}

func docID(doc bson.M) string {
	switch v := doc["_id"].(type) {
	case string:
		return v
	case bson.ObjectID:
		return v.Hex()
	}
	return fmt.Sprintf("%v", doc["_id"])
}

func (d *Database) InsertDoc(coll string, t map[string]interface{}) (string, error) {
	doc := cleanDoc(t)
	id := bson.NewObjectID().Hex()
	doc["_id"] = id

	ctx, cancel := d.context()
	defer cancel()
	_, err := d.Coll(coll).InsertOne(ctx, doc)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (d *Database) RestoreDoc(coll, id string, t map[string]interface{}) error {
	if id == "" {
		return errors.New("invalid id")
	}
	doc := cleanDoc(t)
	doc["_id"] = id

	ctx, cancel := d.context()
	defer cancel()
	_, err := d.Coll(coll).ReplaceOne(ctx, bson.M{"_id": id}, doc,
		options.Replace().SetUpsert(true))
	return err
}

func (d *Database) GetDoc(coll string, docID string) (map[string]interface{}, error) {
	ctx, cancel := d.context()
	defer cancel()

	doc := bson.M{}
	err := d.Coll(coll).FindOne(ctx, bson.M{"_id": docID}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return map[string]interface{}{}, fmt.Errorf("document %s not found in %s: %w", docID, coll, err)
		}
		return map[string]interface{}{}, err
	}
	delete(doc, "_id")
	return Normalize(doc)
}

func (d *Database) UpdateDoc(coll string, docID string, t map[string]interface{}) error {
	doc := cleanDoc(t)
	if len(doc) == 0 {
		return nil
	}
	ctx, cancel := d.context()
	defer cancel()
	res, err := d.Coll(coll).UpdateOne(ctx, bson.M{"_id": docID}, bson.M{"$set": doc})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("document %s not found in %s: %w", docID, coll, mongo.ErrNoDocuments)
	}
	return nil
}

func (d *Database) ReplaceDoc(coll string, docID string, t map[string]interface{}) error {
	doc := cleanDoc(t)
	ctx, cancel := d.context()
	defer cancel()
	res, err := d.Coll(coll).ReplaceOne(ctx, bson.M{"_id": docID}, doc)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("document %s not found in %s: %w", docID, coll, mongo.ErrNoDocuments)
	}
	return nil
}

func (d *Database) DeleteDoc(coll string, docID string) error {
	ctx, cancel := d.context()
	defer cancel()
	_, err := d.Coll(coll).DeleteOne(ctx, bson.M{"_id": docID})
	return err
}

// Find returns the documents matching the filter. opts could be nil.
func (d *Database) Find(coll string, filter interface{}, opts *options.FindOptionsBuilder) ([]Doc, error) {
	ans := []Doc{}
	if filter == nil {
		filter = bson.M{}
	}
	if opts == nil {
		opts = options.Find()
	}

	ctx, cancel := d.context()
	defer cancel()

	cursor, err := d.Coll(coll).Find(ctx, filter, opts)
	if err != nil {
		return ans, err
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		doc := bson.M{}
		if err := cursor.Decode(&doc); err != nil {
			return ans, err
		}
		id := docID(doc)
		delete(doc, "_id")
		m, err := Normalize(doc)
		if err != nil {
			return ans, err
		}
		ans = append(ans, Doc{ID: id, Data: m})
	}
	return ans, cursor.Err()
}

// FindOne returns the first document matching the filter.
func (d *Database) FindOne(coll string, filter interface{}) (*Doc, error) {
	docs, err := d.Find(coll, filter, options.Find().SetLimit(1))
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, nil
	}
	return &docs[0], nil
}

// FindDoc implements the generic DatabaseDriver method. The query is a
// MongoDB filter in Extended JSON format, for example: {"name": "foo"}
func (d *Database) FindDoc(coll string, searchquery string) (map[string]interface{}, error) {
	ans := map[string]interface{}{}
	filter := bson.M{}
	if searchquery != "" {
		if err := bson.UnmarshalExtJSON([]byte(searchquery), false, &filter); err != nil {
			return ans, fmt.Errorf("invalid query: %w", err)
		}
	}
	docs, err := d.Find(coll, filter, nil)
	if err != nil {
		return ans, err
	}
	for _, doc := range docs {
		ans[doc.ID] = doc.Data
	}
	return ans, nil
}

func (d *Database) Count(coll string, filter interface{}) (int, error) {
	if filter == nil {
		filter = bson.M{}
	}
	ctx, cancel := d.context()
	defer cancel()
	n, err := d.Coll(coll).CountDocuments(ctx, filter)
	return int(n), err
}

// CollectCount returns the number of documents grouped by field.
func (d *Database) CollectCount(coll, field string) (map[string]interface{}, error) {
	ans := map[string]interface{}{}
	ctx, cancel := d.context()
	defer cancel()

	cursor, err := d.Coll(coll).Aggregate(ctx, mongo.Pipeline{
		{{Key: "$group", Value: bson.M{
			"_id":   "$" + field,
			"count": bson.M{"$sum": 1},
		}}},
	})
	if err != nil {
		return ans, err
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		row := bson.M{}
		if err := cursor.Decode(&row); err != nil {
			return ans, err
		}
		key := fmt.Sprintf("%v", row["_id"])
		if row["_id"] == nil {
			key = ""
		}
		switch v := row["count"].(type) {
		case int32:
			ans[key] = float64(v)
		case int64:
			ans[key] = float64(v)
		default:
			ans[key] = v
		}
	}
	return ans, cursor.Err()
}

func (d *Database) ListDocs(coll string) []dbcommon.DocItem {
	ans := make([]dbcommon.DocItem, 0)
	docs, err := d.Find(coll, nil, nil)
	if err != nil {
		return ans
	}
	for _, doc := range docs {
		ans = append(ans, dbcommon.DocItem{Id: doc.ID, Content: fmt.Sprintf("%v", doc.Data)})
	}
	return ans
}

func (d *Database) DropColl(coll string) error {
	ctx, cancel := d.context()
	defer cancel()
	return d.Coll(coll).Drop(ctx)
}

// AddToSet adds value to the array field of the document only if not present.
func (d *Database) AddToSet(coll, docID, field string, value interface{}) error {
	ctx, cancel := d.context()
	defer cancel()
	_, err := d.Coll(coll).UpdateOne(ctx, bson.M{"_id": docID},
		bson.M{"$addToSet": bson.M{field: value}})
	return err
}

// Pull removes value from the array field of the document.
func (d *Database) Pull(coll, docID, field string, value interface{}) error {
	ctx, cancel := d.context()
	defer cancel()
	_, err := d.Coll(coll).UpdateOne(ctx, bson.M{"_id": docID},
		bson.M{"$pull": bson.M{field: value}})
	return err
}
