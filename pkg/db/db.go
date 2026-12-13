/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package database

import (
	"errors"
	"fmt"
	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"

	"github.com/MottainaiCI/mottainai-server/pkg/artefact"
	arango "github.com/MottainaiCI/mottainai-server/pkg/db/arangodb"
	"github.com/MottainaiCI/mottainai-server/pkg/nodes"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
	"github.com/MottainaiCI/mottainai-server/pkg/secret"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	stats "github.com/MottainaiCI/mottainai-server/pkg/stats"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	token "github.com/MottainaiCI/mottainai-server/pkg/token"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	webhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	mongodb "github.com/MottainaiCI/mottainai-server/pkg/db/mongodb"
	"github.com/MottainaiCI/mottainai-server/pkg/entities"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
)

type DatabaseDriver interface {
	Init()
	// Generic documents (namespaces, storages, aliases, schedulers).
	dbcommon.DocumentStore
	GetCollectionName(entities.MottainaiEntity) string
	InsertDoc(string, map[string]interface{}) (string, error)
	RestoreDoc(string, string, map[string]interface{}) error
	FindDoc(string, string) (map[string]interface{}, error)
	DeleteDoc(string, string) error
	UpdateDoc(string, string, map[string]interface{}) error
	ReplaceDoc(string, string, map[string]interface{}) error
	GetDoc(string, string) (map[string]interface{}, error)
	DropColl(string) error
	ListDocs(string) []dbcommon.DocItem
	// Artefacts
	CreateArtefact(map[string]interface{}) (string, error)
	DeleteArtefact(string) error
	UpdateArtefact(string, map[string]interface{}) error
	GetArtefact(string) (artefact.Artefact, error)
	SearchArtefact(string) (artefact.Artefact, error)
	ListArtefacts() []dbcommon.DocItem
	AllArtefacts() []artefact.Artefact

	// nodes
	CreateNode(t map[string]interface{}) (string, error)
	InsertNode(n *nodes.Node) (string, error)
	DeleteNode(docID string) error
	UpdateNode(docID string, t map[string]interface{}) error
	GetNode(docID string) (nodes.Node, error)
	UpsertNode(n *nodes.Node) error
	GetNodesByOrg(orgID string) ([]nodes.Node, error)
	GetNodesByToken(tokenID string) ([]nodes.Node, error)

	// agent tokens
	GetAgentToken(id string) (*nodes.AgentToken, error)
	UpsertAgentToken(t *nodes.AgentToken) error
	DeleteAgentToken(id string) error
	GetAgentTokensByOrg(orgID string) ([]nodes.AgentToken, error)
	// TouchAgentToken updates only the last usage of the token.
	TouchAgentToken(id, lastUsed string) error
	ListNodes() []dbcommon.DocItem
	AllNodes() []nodes.Node

	// Organization
	InsertOrganization(t *organization.Organization) (string, error)
	CreateOrganization(t map[string]interface{}) (string, error)
	DeleteOrganization(docID string) error
	UpdateOrganization(docID string, t map[string]interface{}) error
	GetOrganizationByName(name string) (organization.Organization, error)
	GetOrganizationsByName(name string) ([]organization.Organization, error)
	GetOrganization(docID string) (organization.Organization, error)
	ListOrganizations() []dbcommon.DocItem
	// TODO: Change it, expensive for now
	CountOrganizations() int
	AllOrganizations() []organization.Organization

	// Pipelines
	InsertPipeline(t *agenttasks.Pipeline) (string, error)
	CreatePipeline(t map[string]interface{}) (string, error)
	ClonePipeline(config *setting.Config, t string) (string, error)
	DeletePipeline(docID string) error
	AllUserPipelines(config *setting.Config, id string) ([]agenttasks.Pipeline, error)
	UpdatePipeline(docID string, t map[string]interface{}) error
	GetPipeline(config *setting.Config, docID string) (agenttasks.Pipeline, error)
	ListPipelines() []dbcommon.DocItem
	AllPipelines(config *setting.Config) []agenttasks.Pipeline

	// settings
	InsertSetting(t *setting.Setting) (string, error)
	CreateSetting(t map[string]interface{}) (string, error)
	DeleteSetting(docID string) error
	UpdateSetting(docID string, t map[string]interface{}) error
	GetSettingByKey(name string) (setting.Setting, error)
	GetSettingByUserID(id string) (setting.Setting, error)
	GetSettingsByField(field, name string) ([]setting.Setting, error)
	GetSettingsByKey(name string) ([]setting.Setting, error)
	GetSettingsByUserID(id string) ([]setting.Setting, error)
	GetSetting(docID string) (setting.Setting, error)
	ListSettings() []dbcommon.DocItem
	// TODO: Change it, expensive for now
	CountSettings() int
	AllSettings() []setting.Setting

	// Tasks
	InsertTask(t *agenttasks.Task) (string, error)
	CreateTask(t map[string]interface{}) (string, error)
	DeleteTask(config *setting.Config, docID string) error
	UpdateTask(docID string, t map[string]interface{}) error
	GetTask(config *setting.Config, docID string) (agenttasks.Task, error)
	GetTaskArtefacts(id string) ([]artefact.Artefact, error)
	ListTasks() []dbcommon.DocItem
	AllTasks(config *setting.Config) []agenttasks.Task
	AllTasksFiltered(config *setting.Config, f dbcommon.TaskFilter) (dbcommon.TaskResult, error)
	// Tasks owned by the user id or of the projects in input.
	AllUserTask(config *setting.Config, id string, projectIDs []string) ([]agenttasks.Task, error)
	AllUserFiltered(config *setting.Config, id string, projectIDs []string, f dbcommon.TaskFilter) (dbcommon.TaskResult, error)
	AllNodeTask(config *setting.Config, id string) ([]agenttasks.Task, error)
	GetTaskByStatus(*setting.Config, string) ([]agenttasks.Task, error)
	GetTaskMetrics() (map[string]interface{}, error)

	// Token
	InsertToken(t *token.Token) (string, error)
	CreateToken(t map[string]interface{}) (string, error)
	DeleteToken(docID string) error
	UpdateToken(docID string, t map[string]interface{}) error
	GetTokenByKey(name string) (token.Token, error)
	GetTokenByUserID(id string) (token.Token, error)
	GetTokensByField(field, name string) ([]token.Token, error)
	GetTokensByKey(name string) ([]token.Token, error)
	GetTokensByUserID(id string) ([]token.Token, error)
	GetToken(docID string) (token.Token, error)
	ListTokens() []dbcommon.DocItem
	// TODO: Change it, expensive for now
	CountTokens() int
	AllTokens() []token.Token

	// User
	InsertAndSaltUser(t *user.User) (string, error)
	InsertUser(t *user.User) (string, error)
	CreateUser(t map[string]interface{}) (string, error)
	DeleteUser(docID string) error
	UpdateUser(docID string, t map[string]interface{}) error
	SignIn(name, password string) (user.User, error)
	GetUserByName(name string) (user.User, error)

	// Bootstrap locks: the insert is atomic, only the first server
	// instance gets the lock.
	AcquireBootstrapLock(name, owner string) (bool, error)
	ReleaseBootstrapLock(name string) error
	GetUserByEmail(email string) (user.User, error)
	GetUsersByEmail(email string) ([]user.User, error)
	GetUsersByName(name string) ([]user.User, error)
	// TODO: To replace with a specific collection to index search
	GetUserByIdentity(identity_type, id string) (user.User, error)
	GetUser(docID string) (user.User, error)
	ListUsers() []dbcommon.DocItem
	// TODO: Change it, expensive for now
	CountUsers() int
	AllUsers() []user.User

	// Plans
	InsertPlan(t *agenttasks.Plan) (string, error)
	CreatePlan(t map[string]interface{}) (string, error)
	ClonePlan(config *setting.Config, t string) (string, error)
	DeletePlan(docID string) error
	UpdatePlan(docID string, t map[string]interface{}) error
	GetPlan(config *setting.Config, docID string) (agenttasks.Plan, error)
	ListPlans() []dbcommon.DocItem
	AllPlans(config *setting.Config) []agenttasks.Plan

	// WebHook
	InsertWebHook(t *webhook.WebHook) (string, error)
	CreateWebHook(t map[string]interface{}) (string, error)
	DeleteWebHook(docID string) error
	UpdateWebHook(docID string, t map[string]interface{}) error
	GetWebHookByKey(name string) (webhook.WebHook, error)
	GetWebHookByUserID(id string) (webhook.WebHook, error)
	GetWebHookByURL(id string) (webhook.WebHook, error)

	GetWebHooksByField(field, name string) ([]webhook.WebHook, error)
	GetWebHooksByKey(name string) ([]webhook.WebHook, error)
	GetWebHooksByUserID(id string) ([]webhook.WebHook, error)
	GetWebHooksByURL(id string) ([]webhook.WebHook, error)

	GetWebHook(docID string) (webhook.WebHook, error)
	ListWebHooks() []dbcommon.DocItem
	// TODO: Change it, expensive for now
	CountWebHooks() int
	AllWebHooks() []webhook.WebHook

	// Secret
	InsertSecret(t *secret.Secret) (string, error)
	CreateSecret(t map[string]interface{}) (string, error)
	DeleteSecret(docID string) error
	UpdateSecret(docID string, t map[string]interface{}) error
	GetSecretByUserID(id string) (secret.Secret, error)
	GetSecretByName(id string) (secret.Secret, error)

	GetSecretsByUserID(id string) ([]secret.Secret, error)
	GetSecretsByName(id string) ([]secret.Secret, error)

	GetSecret(docID string) (secret.Secret, error)
	ListSecrets() []dbcommon.DocItem
	// TODO: Change it, expensive for now
	CountSecrets() int
	AllSecrets() []secret.Secret

	// Tasks and pipelines of a project
	GetTasksByProject(projectID string) ([]agenttasks.Task, error)
	GetPipelinesByProject(projectID string) ([]agenttasks.Pipeline, error)

	// Access control lists of namespaces, storages and secrets
	GetResourceACL(kind acl.Kind, resource string) (*acl.ResourceACL, error)
	UpsertResourceACL(a *acl.ResourceACL) error
	DeleteResourceACL(kind acl.Kind, resource string) error
	GetResourceACLsByOrg(orgID string) ([]acl.ResourceACL, error)

	// Daily task statistics
	GetTasksSince(since string) ([]agenttasks.Task, error)
	UpsertTaskStatsDaily(s *stats.DailyTaskStats) error
	GetTaskStatsDaily(q stats.Query) ([]stats.DailyTaskStats, error)

	// Projects
	InsertProject(p *project.Project) (string, error)
	CreateProject(t map[string]interface{}) (string, error)
	DeleteProject(docID string) error
	UpdateProject(docID string, t map[string]interface{}) error
	GetProject(docID string) (project.Project, error)
	GetProjectByName(orgID, name string) (project.Project, error)
	GetProjectsByOrg(orgID string) ([]project.Project, error)
	ListProjects() []dbcommon.DocItem
	AllProjects() []project.Project

	// Node Queues
	CreateNodeQueues(t map[string]interface{}) (string, error)
	DeleteNodeQueues(docId string) error
	AddNodeQueuesTask(akey, nodeid, queue, taskid string) error
	DelNodeQueuesTask(akey, nodeid, queue, taskid string) error
	GetNodeQueuesByKey(akey, nodeid string) (queues.NodeQueues, error)
	GetNodeQueues(docId string) (queues.NodeQueues, error)
	UpdateNodeQueues(docId string, t map[string]interface{}) error
	AllNodesQueues() []queues.NodeQueues

	// Queue
	AllQueues([]string) []queues.Queue
	CreateQueue(t map[string]interface{}) (string, error)
	DeleteQueue(docId string) error
	ResetQueueByQid(qid string) error
	GetQueueByQid(qid string) (queues.Queue, error)
	GetQueueByKey(name string) (queues.Queue, error)
	// GetQueueByOrgName returns the queue of the organization (an empty
	// queue without error if it doesn't exist).
	GetQueueByOrgName(orgID, name string) (queues.Queue, error)
	AddTaskInProgress2Queue(qid, taskid string) error
	DelTaskInProgress2Queue(qid, taskid string) error
	AddTaskInWaiting2Queue(qid, taskid string) error
	DelTaskInWaiting2Queue(qid, taskid string) error
	AddPipelineInProgress2Queue(qid, pipelineid string) error
	DelPipelineInProgress2Queue(qid, pipelineid string) error
	AddPipelineInWaiting2Queue(qid, pipelineid string) error
	DelPipelineInWaiting2Queue(qid, pipelineid string) error
}

type Database struct {
	Backend string
	DBName  string
	Driver  DatabaseDriver
	// TODO: Temporary insert Config. See if add a ConfigDatabase object.
	Config *setting.Config
}

var DBInstance *Database

// NewDriver returns the driver of the engine defined in the config.
func NewDriver(config *setting.Config) (DatabaseDriver, error) {
	dbcfg := config.GetDatabase()
	switch dbcfg.DBEngine {
	case "arangodb":
		return arango.New(dbcfg.DatabaseName,
			dbcfg.User, dbcfg.Password,
			dbcfg.CertPath, dbcfg.KeyPath,
			dbcfg.Endpoints), nil
	case "mongodb":
		return mongodb.New(config)
	}
	return nil, fmt.Errorf("invalid engine defined: '%s'", dbcfg.DBEngine)
}

func NewDatabase(config *setting.Config) *Database {
	driver, err := NewDriver(config)
	if err != nil {
		panic(errors.New("Error on initialize Database Driver: " + err.Error()))
	}

	if DBInstance == nil {
		DBInstance = &Database{}
	}
	DBInstance.Backend = config.GetDatabase().DBEngine
	DBInstance.Config = config
	DBInstance.Driver = driver
	DBInstance.Driver.Init()
	return DBInstance
}

func Instance() *Database {
	return DBInstance
}
