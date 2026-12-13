/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package tests_helpers

import (
	"fmt"
	"net"

	"github.com/pkg/errors"

	"os"
	"path/filepath"
	"time"

	token "github.com/MottainaiCI/mottainai-server/pkg/token"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	node "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	server "github.com/MottainaiCI/mottainai-server/pkg/server"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

var Config *setting.Config
var Tokens []*token.Token
var Nodes []*node.Node
var Tasks []string
var FixtureTaskData map[string]interface{}
var UserID string

// Organization/project of the fixture tasks and the agent token of the
// organization (the fixture tasks are assigned to its node).
var OrgID string
var ProjectID string
var AgentToken string
var DB *database.Database

// Server is the server started by StartServer.
var Server *mottainai.Mottainai

const AgentNodeID = "test"

func InitConfig(path string) {
	//os.RemoveAll(path)
	Config = setting.NewConfig(nil)
	// Set env variable
	Config.Viper.SetEnvPrefix(setting.MOTTAINAI_ENV_PREFIX)
	Config.Viper.AutomaticEnv()
	Config.Viper.SetDefault("config", "")
	Config.Viper.SetDefault("etcd-config", false)
	Config.Viper.SetTypeByDefaultValue(true)
	Config.Unmarshal()

	artefactspath := filepath.Join(path, "artefacts")
	namespacespath := filepath.Join(path, "namespaces")
	storagepath := filepath.Join(path, "sorage")
	lockspath := filepath.Join(path, "locks")

	os.MkdirAll(artefactspath, os.ModePerm)
	os.MkdirAll(namespacespath, os.ModePerm)
	os.MkdirAll(storagepath, os.ModePerm)
	os.MkdirAll(lockspath, os.ModePerm)

	// Free port: the test suites run in parallel.
	port := freePort()
	Config.GetWeb().HTTPAddr = "127.0.0.1"
	Config.GetWeb().HTTPPort = port
	Config.GetWeb().AppURL = "http://127.0.0.1:" + port
	Config.GetWeb().LockPath = lockspath
	Config.GetWeb().InstanceIDFile = filepath.Join(path, "mottainai-server.id")
	useTestMongo(Config)
	Config.GetStorage().ArtefactPath = artefactspath
	Config.GetStorage().NamespacePath = namespacespath
	Config.GetStorage().StoragePath = storagepath
}

func SetFixture(db *database.Database) error {
	// Reset the fixtures of a previous server (more tests in the same
	// process).
	Tokens, Nodes, Tasks = nil, nil, nil

	u := &user.User{}
	u.Name = "test"
	u.Password = "foo"
	u.Email = "foo@bar"
	u.MakeAdmin()
	id, err := db.Driver.InsertAndSaltUser(u)
	if err != nil {
		return errors.Wrap(err, "Error inserting the fixture user")
	}
	UserID = id
	u.ID = id
	DB = db

	tok, err := token.GenerateUserToken(id)
	if err != nil {
		return errors.Wrap(err, "Error generating the fixture token")
	}
	_, err = db.Driver.InsertToken(tok)
	if err != nil {
		return errors.Wrap(err, "Error inserting the fixture token")
	}

	// Organization and project of the fixture tasks (the user is the
	// owner of the organization).
	m := orgmanager.NewManager(db.Driver)
	actor := orgmanager.NewActor(u)
	org, err := m.CreateOrganization(actor, "org-test", "Organization of the tests")
	if err != nil {
		return errors.Wrap(err, "Error creating the fixture organization")
	}
	OrgID = org.ID
	p, err := m.CreateProject(actor, org.Name, orgmanager.ProjectSpec{Name: "project-test"})
	if err != nil {
		return errors.Wrap(err, "Error creating the fixture project")
	}
	ProjectID = p.ID

	// Project namespace "test" used by the fixture tasks (namespace and
	// tag_namespace are resolved in the project of the task).
	if _, err := m.CreateNamespace(actor, orgmanager.NamespaceSpec{
		Organization: org.Name, Project: p.Name, Scope: "project", Name: "test",
	}, nil); err != nil {
		return errors.Wrap(err, "Error creating the fixture namespace")
	}

	// Agent token of the organization and the node of the agent.
	agentTok, secret, err := node.GenerateAgentToken(org.ID, "test")
	if err != nil {
		return errors.Wrap(err, "Error generating the fixture agent token")
	}
	if err := db.Driver.UpsertAgentToken(agentTok); err != nil {
		return errors.Wrap(err, "Error inserting the fixture agent token")
	}
	AgentToken = secret
	n := &node.Node{NodeID: AgentNodeID, TokenID: agentTok.ID, OrgID: agentTok.OrgID, Hostname: "test"}
	if err := db.Driver.UpsertNode(n); err != nil {
		return errors.Wrap(err, "Error inserting the fixture node")
	}

	Tokens = append(Tokens, tok)
	Nodes = append(Nodes, n)

	return nil
}

// NewAgentClient returns the client of the fixture agent (agent token of
// the fixture organization).
func NewAgentClient() (client.HttpClient, error) {
	if AgentToken == "" {
		return nil, errors.New("No agent token registered in the helper")
	}
	return client.NewAgentClient(Config.GetWeb().AppURL, AgentToken, AgentNodeID, Config), nil
}

// Dup for other test suites
func NewClient() (client.HttpClient, error) {
	if len(Tokens) == 0 {
		return nil, errors.New("No tokens registered in the helper")
	}

	return client.NewTokenClient(Config.GetWeb().AppURL, Tokens[0].Key, Config), nil
}

func SetRuntimeFixture() error {

	c, err := NewClient()
	if err != nil {
		return err
	}

	dat := make(map[string]interface{})

	var flagsName []string = []string{
		"script", "storage", "source", "directory", "task", "image",
		"namespace", "storage_path", "artefact_path", "tag_namespace",
		"prune", "queue", "cache_image",
	}

	for _, n := range flagsName {
		dat[n] = "test"
	}

	// No storage (it must exist and be readable by the project).
	dat["storage"] = ""
	dat["type"] = "docker" // must be a valid one!
	dat["project_id"] = ProjectID

	res, err := c.CreateTask(dat)
	if err != nil {
		return errors.Wrap(err, "Failed to create task fixture")
	}
	tid := res.ID
	if res.Status != "ok" || tid == "" {
		return fmt.Errorf("Failed to create task fixture: %s (%s)", res.Error, res.Status)
	}
	if tid == "0" {
		return errors.New("Document not created")
	}

	// Task assigned to the node of the fixture agent.
	if err := DB.Driver.UpdateTask(tid, map[string]interface{}{"node_id": Nodes[0].ID}); err != nil {
		return errors.Wrap(err, "Failed to assign the task fixture to the node")
	}

	Tasks = append(Tasks, tid)
	FixtureTaskData = dat
	return nil
}

// BeforeStart, when set, changes the configuration before the creation
// of the server (reset after StartServer).
var BeforeStart func(*setting.Config)

func StartServer(path string) error {
	InitConfig(path)
	if BeforeStart != nil {
		BeforeStart(Config)
		BeforeStart = nil
	}

	db := InitDB(Config)

	err := SetFixture(db)
	if err != nil {
		return err
	}
	srv := server.New(Config, server.ModeAPI)
	if err := srv.Setup(); err != nil {
		return err
	}
	Server = srv.Core
	go srv.Run()
	time.Sleep(time.Duration(5 * time.Second))
	err = SetRuntimeFixture()
	if err != nil {
		return errors.Wrap(err, "While creating the runtime fixtures")
	}
	return nil
}

// freePort returns a free TCP port of the loopback interface.
func freePort() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "9020"
	}
	defer l.Close()
	return fmt.Sprintf("%d", l.Addr().(*net.TCPAddr).Port)
}

// TaskArtefactsDir returns the directory of the artefacts of the task
// (<org>/<project>/users/<user>/<task>) relative to the artefact path.
func TaskArtefactsDir(tid string) string {
	t, err := DB.Driver.GetTask(Config, tid)
	if err != nil {
		return tid
	}
	return t.ArtefactsDir()
}
