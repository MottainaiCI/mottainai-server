/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"context"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	taskmanager "github.com/MottainaiCI/mottainai-server/pkg/tasks/manager"
	"github.com/MottainaiCI/mottainai-server/pkg/utils"
)

const healthCheckInterval = 800 * time.Second

func (m *MottainaiAgent) HealthCheckSetup(force bool) error {
	// The healthcheck uses the node id stored by the agent: it never
	// creates a new one.
	if err := m.setupIdentity(false); err != nil {
		return err
	}
	m.Client = client.NewAgentClientFromConfig(m.Config)

	_, err := m.Runner.Every("healthcheck", healthCheckInterval,
		func(ctx context.Context, j *runner.Job) {
			m.HealthClean(force)
		})
	return err
}

func (m *MottainaiAgent) AgentIsBusy() bool {
	var tlist []agenttasks.Task

	err := m.Client.NodeSelfTasks(&tlist)
	if err != nil {
		// Error getting task running on this host - skipping deep host cleanup
		return true
	}
	for _, t := range tlist {
		if t.IsRunning() {
			return true
		}
	}
	return false
}

func (m *MottainaiAgent) HealthCheckRun(force bool) error {
	if err := m.HealthCheckSetup(force); err != nil {
		return err
	}
	return m.Runner.Run()
}

func (m *MottainaiAgent) HealthClean(force bool) {
	m.CleanBuildDir(force)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		m.CleanHealthCheckExec()
	}()
	go func() {
		defer wg.Done()
		m.CleanHealthCheckPathHost()
	}()
	wg.Wait()
}

// FIXME: temp (racy) workaround
// Cleanup periodically the paths configured in healthcheck_clean_path.
func (m *MottainaiAgent) CleanHealthCheckPathHost() {
	for _, k := range m.Config.GetAgent().HealthCheckCleanPath {
		utils.RemoveContents(k)
	}
}

func (m *MottainaiAgent) CleanHealthCheckExec() {
	for _, k := range m.Config.GetAgent().HealthCheckExec {
		args := strings.Split(k, " ")
		utils.Cmd(args[0], args[1:])
	}
}

func (m *MottainaiAgent) IsAgentBusyWith(id string) bool {
	m.Client.Doc(id)
	th := taskmanager.DefaultTaskHandler(m.Config)
	taskInfo, err := th.FetchTask(m.Client, id)
	if err != nil {
		return true
	}
	if taskInfo.IsDone() || taskInfo.ID == "" {
		return false
	}
	return true
}

func (m *MottainaiAgent) CleanBuildDir(force bool) {
	buildPath := m.Config.GetAgent().BuildPath
	stuff, err := utils.ListAll(buildPath)
	if err != nil {
		return
	}

	for _, what := range stuff {
		if what == "lxc" {
			continue
		}
		if force || !m.IsAgentBusyWith(what) {
			os.RemoveAll(path.Join(buildPath, what))
		}
	}
}
