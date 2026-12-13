/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	executors "github.com/MottainaiCI/mottainai-server/pkg/tasks/executors"
	"time"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	taskmanager "github.com/MottainaiCI/mottainai-server/pkg/tasks/manager"
	"github.com/MottainaiCI/mottainai-server/pkg/utils"

	logrus "github.com/sirupsen/logrus"
)

const (
	MAXTIMER = 70
	MINTIMER = 5
	R        = 3.81199961
	STEPS    = 215

	keepAliveJob = "keepalive"
)

type MottainaiAgent struct {
	Config      *setting.Config
	Logger      *logging.Logger
	Runner      *runner.Runner
	Client      client.HttpClient
	TaskManager *taskmanager.TaskManager

	// Node id of the agent: stable across restarts (see
	// setting.AgentConfig.ResolveNodeID).
	ID           string
	Hostname     string
	PrivateQueue string
	// Id of the agent token.
	TokenID string

	// Effective queues configuration returned by the server.
	effectiveSource string
	// The remotes of the ssh executor are sent at the first successful
	// registration after the start.
	remotesSent bool
}

func NewAgent(config *setting.Config) *MottainaiAgent {
	return &MottainaiAgent{
		Config: config,
		Runner: runner.NewRunner("agent"),
	}
}

func (m *MottainaiAgent) GetConfig() *setting.Config { return m.Config }
func (m *MottainaiAgent) GetRunner() *runner.Runner  { return m.Runner }

// queues returns the queues of the agent configuration (with the private
// queue): the server could override them.
func (m *MottainaiAgent) queues() map[string]int {
	queues := make(map[string]int)
	for k, v := range m.Config.GetAgent().Queues {
		queues[k] = v
	}
	if m.PrivateQueue != "" {
		queues[m.PrivateQueue] = m.Config.GetAgent().PrivateQueue
	}
	return queues
}

// applyEffectiveQueues uses the queues and the concurrency defined by the
// server: an administrator could override the configuration of the agent
// for the token or for the node. The changes are applied at every
// keepalive without restart.
func (m *MottainaiAgent) applyEffectiveQueues(r *nodes.NodeRegisterResponse) {
	concurrency := m.Config.GetAgent().AgentConcurrency
	source := r.QueuesSource
	if source == "" {
		source = nodes.QueuesFromAgent
	}
	if r.Concurrency > 0 {
		concurrency = r.Concurrency
	}
	m.TaskManager.Mutex.Lock()
	m.TaskManager.MaxConcurrency = concurrency
	m.TaskManager.Mutex.Unlock()

	if source == m.effectiveSource {
		return
	}
	m.effectiveSource = source
	if source == nodes.QueuesFromAgent {
		m.Logger.WithFields(logrus.Fields{
			"component":   "agent",
			"queues":      r.Queues,
			"concurrency": concurrency,
		}).Info("Using the queues of the agent configuration")
		return
	}
	m.Logger.WithFields(logrus.Fields{
		"component":         "agent",
		"source":            source,
		"queues":            r.Queues,
		"concurrency":       concurrency,
		"local_queues":      m.queues(),
		"local_concurrency": m.Config.GetAgent().AgentConcurrency,
	}).Warn("Queues overridden by an administrator: the local configuration is ignored")
}

// sshRemotes returns the remotes of the ssh executor to send at the
// registration (nil if already sent or if the executor isn't enabled).
func (m *MottainaiAgent) sshRemotes() []nodes.Remote {
	cfg := m.Config.GetAgent()
	if m.remotesSent {
		return nil
	}
	enabled := len(cfg.SupportedExecutors) == 0
	for _, e := range cfg.SupportedExecutors {
		if e == "ssh" {
			enabled = true
		}
	}
	if !enabled {
		return nil
	}
	remotes, err := executors.AgentRemotes(cfg)
	if err != nil {
		m.Logger.WithFields(logrus.Fields{
			"component": "agent",
			"error":     err.Error(),
		}).Warn("Remotes of the ssh executor not available")
		return []nodes.Remote{}
	}
	return remotes
}

func (m *MottainaiAgent) register() (*nodes.NodeRegisterResponse, error) {
	cfg := m.Config.GetAgent()
	remotes := m.sshRemotes()
	res, err := m.Client.RegisterNode(
		m.ID, m.Hostname,
		cfg.StandAlone,
		m.queues(),
		cfg.SupportedExecutors,
		cfg.AgentConcurrency,
		remotes...,
	)
	if err != nil {
		if res.Request != nil && res.Request.Response != nil {
			return nil, fmt.Errorf("%s: error on register node: %w",
				res.Request.Response.Status, err)
		}
		return nil, fmt.Errorf("error on register node: %w", err)
	}
	if res.Request == nil || res.Request.Response == nil ||
		res.Request.Response.StatusCode != 200 || res.Status != "ok" {
		status := ""
		if res.Request != nil && res.Request.Response != nil {
			status = res.Request.Response.Status
		}
		return nil, fmt.Errorf("%s: error on register node: %s", status, res.Error)
	}

	if remotes != nil {
		m.remotesSent = true
	}
	ans := &nodes.NodeRegisterResponse{}
	if err := json.Unmarshal([]byte(res.Data), ans); err != nil {
		return nil, fmt.Errorf("error on parse server response: %w", err)
	}
	return ans, nil
}

// nextKeepAlive readjusts keepalive timer based on how many nodes are in
// the cluster.
func nextKeepAlive(r *nodes.NodeRegisterResponse) time.Duration {
	d := time.Duration(MINTIMER * time.Second)
	if r.NumNodes <= 0 {
		return d
	}
	pop := utils.FeatureScaling(
		float64(r.Position),
		float64(r.NumNodes), 0, 1,
	)
	scaleFactor := float64(r.NumNodes)
	timer := utils.FeatureScaling(
		utils.LogisticMapSteps(STEPS, R, pop)*scaleFactor,
		float64(r.NumNodes),
		MINTIMER, MAXTIMER,
	)
	if timer < MAXTIMER && timer > MINTIMER {
		d = time.Duration(timer) * time.Second
	}
	return d
}

func (m *MottainaiAgent) keepAlive(ctx context.Context, job *runner.Job) {
	resp, err := m.register()
	if err != nil {
		m.Logger.WithFields(logrus.Fields{
			"component": "agent",
			"error":     err.Error(),
		}).Error("Keepalive failed")
		return
	}

	job.After(nextKeepAlive(resp))
	m.applyEffectiveQueues(resp)

	if resp.TaskInQueue {
		m.TaskManager.NodeUniqueId = resp.NodeUniqueId
		m.TaskManager.NodeId = m.ID
		m.TaskManager.TokenId = m.TokenID
		if err := m.TaskManager.GetTasks(); err != nil {
			fmt.Println("Unexpected error on process tasks: " + err.Error())
		}
	} else {
		// Check for expired tasks
		if err := m.TaskManager.AnalyzeQueues(map[string][]string{}); err != nil {
			fmt.Println("Unexpected error on process tasks: " + err.Error())
		}
	}
}

// setupIdentity resolves the agent token and the node id. The node id is
// created (create true) on the first start and stored in the node id
// file so that the agent keeps the same node after a restart.
func (m *MottainaiAgent) setupIdentity(create bool) error {
	cfg := m.Config.GetAgent()
	token, err := cfg.GetToken()
	if err != nil {
		return err
	}
	tokenID, _, err := nodes.ParseAgentToken(token)
	if err != nil {
		return fmt.Errorf("invalid agent token: %w", err)
	}
	id, err := cfg.ResolveNodeID(create)
	if err != nil {
		return err
	}
	cfg.Token = token
	cfg.NodeID = id
	m.ID = id
	m.TokenID = tokenID
	return nil
}

func (m *MottainaiAgent) setup() error {
	m.Logger = logging.New()
	m.Logger.SetupWithConfig(true, m.Config)

	if err := m.setupIdentity(true); err != nil {
		return err
	}

	m.TaskManager = taskmanager.NewTaskManager(m.Config)
	m.TaskManager.NodeId = m.ID
	m.TaskManager.TokenId = m.TokenID
	m.TaskManager.MaxConcurrency = m.Config.GetAgent().AgentConcurrency
	m.Client = client.NewAgentClientFromConfig(m.Config)

	m.Hostname = utils.Hostname()
	if m.Config.GetAgent().PrivateQueue != 0 {
		m.PrivateQueue = m.Hostname + m.ID
	}
	return nil
}

func (m *MottainaiAgent) Run() error {
	if m.Config == nil {
		return errors.New("agent without config")
	}
	if err := m.setup(); err != nil {
		return err
	}

	m.Logger.WithFields(logrus.Fields{
		"component": "agent",
		"id":        m.ID,
		"token":     m.TokenID,
		"hostname":  m.Hostname,
	}).Info("Starting")

	if m.PrivateQueue != "" {
		m.Logger.WithFields(logrus.Fields{
			"component": "agent",
			"queue":     m.PrivateQueue,
		}).Info("Listening on private queue")
	}

	_, err := m.Runner.Every(keepAliveJob, MINTIMER*time.Second, m.keepAlive)
	if err != nil {
		return err
	}

	m.Runner.Run()
	return errors.New("Agent stopped")
}
