/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"strconv"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	executors "github.com/MottainaiCI/mottainai-server/pkg/tasks/executors"

	"github.com/MottainaiCI/mottainai-server/pkg/client"
)

type TaskHandler struct {
	Tasks  map[string]interface{}
	Config *setting.Config
}
type Handler func(string, string) (*Player, executors.Executor)

func (h *TaskHandler) AddHandler(s string, handler Handler) {
	h.Tasks[s] = handler
}
func (h *TaskHandler) RemoveHandler(s string) {
	delete(h.Tasks, s)
}
func (h *TaskHandler) Exists(s string) bool {
	if _, ok := h.Tasks[s]; ok {
		return true
	}
	return false
}

func (h *TaskHandler) Handler(s string) Handler {
	if f, ok := h.Tasks[s]; ok {
		return f.(Handler)
	}
	panic(errors.New("No task handler found!"))
}

var singletonTaskHandler *TaskHandler

func SetSingleton(th *TaskHandler) {
	singletonTaskHandler = th
}

func DefaultTaskHandler(config *setting.Config) *TaskHandler {
	if singletonTaskHandler != nil {
		return singletonTaskHandler
	}
	th := GenDefaultTaskHandler(config)
	SetSingleton(th)
	return th
}

func DockerPlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		player := NewPlayer(tid, nodeUid)
		executor := executors.NewDockerExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)
		return player, executor
	}
}

/*
func KubernetesPlayer(config *setting.Config) func(args ...interface{}) (int, error) {
	return func(args ...interface{}) (int, error) {
		docID, e, err := HandleArgs(args...)
		player := NewPlayer(docID)
		executor := executors.NewKubernetesExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)
		if err != nil {
			player.EarlyFail(executor, docID, err.Error())
			return e, err
		}

		return player.Start(executor)
	}
}
*/

func LxdPlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		player := NewPlayer(tid, nodeUid)
		executor := executors.NewLxdExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)

		return player, executor
	}
}

// IncusPlayer executes the tasks in Incus containers: the same executor
// of LXD with the Incus backend of lxd-compose.
func IncusPlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		player := NewPlayer(tid, nodeUid)
		executor := executors.NewLxdExecutor(config)
		executor.TaskType = executors.TaskTypeIncus
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)

		return player, executor
	}
}

// SshPlayer executes the tasks on a remote host over SSH (ssh-compose).
func SshPlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		player := NewPlayer(tid, nodeUid)
		executor := executors.NewSshExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)

		return player, executor
	}
}

// The executors of the repositories (pkg/repository): IaC tools and
// integrated CI systems.

func OpenTofuPlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		executor := executors.NewOpenTofuExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)
		return NewPlayer(tid, nodeUid), executor
	}
}

func LxdComposePlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		executor := executors.NewLxdComposeExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)
		return NewPlayer(tid, nodeUid), executor
	}
}

func SshComposePlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		executor := executors.NewSshComposeExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)
		return NewPlayer(tid, nodeUid), executor
	}
}

func GitlabPlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		executor := executors.NewGitlabExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)
		return NewPlayer(tid, nodeUid), executor
	}
}

func ArgoPlayer(config *setting.Config) Handler {
	return func(tid, nodeUid string) (*Player, executors.Executor) {
		executor := executors.NewArgoExecutor(config)
		executor.MottainaiClient = client.NewAgentClientFromConfig(config)
		return NewPlayer(tid, nodeUid), executor
	}
}

func (h *TaskHandler) FetchTask(fetcher client.HttpClient, tid string) (tasks.Task, error) {
	return tasks.FetchTask(fetcher, tid)
}

func (h *TaskHandler) HandleSuccess(docID string, result int) error {
	fetcher := client.NewAgentFetcher(docID, h.Config)
	res := strconv.Itoa(result)
	fetcher.SetTaskField("exit_status", res)
	if result != 0 {
		fetcher.FailTask("Exited with " + res)
	} else {
		fetcher.SuccessTask()
	}

	task_info, err := h.FetchTask(fetcher, docID)
	if err != nil {
		return err
	}
	if task_info.Status != setting.TASK_STATE_ASK_STOP {
		fetcher.FinishTask()
	} else {
		fetcher.AbortTask()
	}
	return nil
}

func (h *TaskHandler) HandleErr(errstring, docID string) error {
	fetcher := client.NewAgentFetcher(docID, h.Config)

	fetcher.AppendTaskOutput(errstring)

	task_info, err := h.FetchTask(fetcher, docID)
	if err != nil {
		return err
	}
	if task_info.Status != setting.TASK_STATE_ASK_STOP {
		fetcher.FinishTask()
	} else {
		fetcher.AbortTask()
	}

	fetcher.ErrorTask()
	return nil
}
