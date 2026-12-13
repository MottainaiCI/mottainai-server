/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forgehooks

import (
	"context"
	"fmt"
	"sync"
	"time"

	logrus "github.com/sirupsen/logrus"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

type WatcherEvent struct {
	EventType string
	EventId   string
	Handler   WebHookCallbacks

	// true when the running status has been already reported.
	running bool
}

func NewWatcherEvent(eType, eId string, handler WebHookCallbacks) *WatcherEvent {
	return &WatcherEvent{
		EventType: eType,
		EventId:   eId,
		Handler:   handler,
	}
}

func (e *WatcherEvent) String() string { return fmt.Sprintf("%s-%s", e.EventType, e.EventId) }

func GetDefaultLogFields(pipelineId, taskId, status, err string, handler WebHookCallbacks) logrus.Fields {
	ans := handler.GetLogFields(err)
	ans["component"] = "webhook_global_watcher"
	if pipelineId != "" {
		ans["pipeline"] = pipelineId
	}
	if taskId != "" {
		ans["task"] = taskId
	}
	if status != "" {
		ans["status"] = status
	}
	return ans
}

const (
	watcherJob      = "webhook_global_watcher"
	watcherInterval = 30 * time.Second
)

// Watcher keeps track of the tasks and pipelines created by webhooks
// and updates the status of the commit/PR when they are completed.
type Watcher struct {
	DB     *database.Database
	Config *setting.Config
	Logger *logging.Logger

	mutex  sync.Mutex
	events map[string]*WatcherEvent
}

func NewWatcher(db *database.Database, config *setting.Config, logger *logging.Logger) *Watcher {
	return &Watcher{
		DB:     db,
		Config: config,
		Logger: logger,
		events: make(map[string]*WatcherEvent),
	}
}

func (w *Watcher) Add(uid string, e *WatcherEvent) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	w.Logger.WithFields(logrus.Fields{
		"component": watcherJob,
		"event":     "add",
		"id":        e.String(),
	}).Debug("Add event to global watcher")
	w.events[uid] = e
}

func (w *Watcher) Len() int {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	return len(w.events)
}

// Check processes all pending events once.
func (w *Watcher) Check() {
	w.mutex.Lock()
	pending := make(map[string]*WatcherEvent, len(w.events))
	for k, v := range w.events {
		pending[k] = v
	}
	w.mutex.Unlock()

	w.Logger.WithFields(logrus.Fields{
		"component": watcherJob,
		"pending":   len(pending),
	}).Debug("Check for pending tasks")

	for k, v := range pending {
		if w.processEvent(v) {
			w.mutex.Lock()
			// Remove the event only if it isn't been replaced in the meantime.
			if cur, ok := w.events[k]; ok && cur == v {
				delete(w.events, k)
			}
			w.mutex.Unlock()
		}
	}
}

// processEvent returns true when the event is completed and must be
// removed.
func (w *Watcher) processEvent(v *WatcherEvent) bool {
	db := w.DB
	logger := w.Logger

	switch v.EventType {
	case "pipeline":
		url := w.Config.GetWeb().BuildAbsURL("/pipeline/" + v.EventId)
		pip, err := db.Driver.GetPipeline(db.Config, v.EventId)
		if err != nil {
			return true
		}

		done := 0
		fail := false
		running := false
		for _, t := range pip.Tasks {
			ta, err := db.Driver.GetTask(db.Config, t.ID)
			if err != nil {
				return true
			}
			if ta.IsRunning() {
				running = true
			}
			if ta.IsDone() || ta.IsStopped() {
				done++
				if !ta.IsSuccess() {
					fail = true
				}
			}
		}

		if done != len(pip.Tasks) {
			if (running || done > 0) && !v.running {
				v.running = true
				v.Handler.SetStatus(forge.StateRunning, runningDesc, url)
			}
			return false
		}

		if !fail {
			fields := GetDefaultLogFields(v.EventId, "", "success", "", v.Handler)
			logger.WithFields(fields).Info("Pipeline successfully executed")
			v.Handler.SetStatus(forge.StateSuccess, successDesc, url)
		} else {
			fields := GetDefaultLogFields(v.EventId, "", "failure", "", v.Handler)
			logger.WithFields(fields).Info("Pipeline failed ")
			v.Handler.SetStatus(forge.StateFailure, failureDesc, url)
		}
		return true

	case "task":
		url := w.Config.GetWeb().BuildAbsURL("/tasks/display/" + v.EventId)
		task, err := db.Driver.GetTask(db.Config, v.EventId)
		if err != nil {
			return true
		}
		if !task.IsDone() && !task.IsStopped() {
			if task.IsRunning() && !v.running {
				v.running = true
				v.Handler.SetStatus(forge.StateRunning, runningDesc, url)
			}
			return false
		}
		if task.IsSuccess() {
			fields := GetDefaultLogFields("", v.EventId, "success", "", v.Handler)
			logger.WithFields(fields).Info("Task succeeded")
			v.Handler.SetStatus(forge.StateSuccess, successDesc, url)
		} else {
			fields := GetDefaultLogFields("", v.EventId, "failure", "", v.Handler)
			logger.WithFields(fields).Info("Task failed ")
			v.Handler.SetStatus(forge.StateFailure, failureDesc, url)
		}
		return true
	}

	logger.WithFields(logrus.Fields{
		"component": watcherJob,
	}).Errorf("Unknown event %s", v)
	return true
}

// Register adds the watcher job to the runner.
func (w *Watcher) Register(r *runner.Runner) error {
	w.Logger.WithFields(logrus.Fields{
		"component": watcherJob,
	}).Info("Starting")
	_, err := r.Every(watcherJob, watcherInterval, func(ctx context.Context, j *runner.Job) {
		w.Check()
	})
	return err
}

// watchers are the global watchers of the servers.
var (
	watchersMutex sync.Mutex
	watchers      = map[*mottainai.Mottainai]*Watcher{}
)

// watcherOf returns the global watcher of the server (nil if not set
// up).
func watcherOf(m *mottainai.Mottainai) *Watcher {
	watchersMutex.Lock()
	defer watchersMutex.Unlock()
	return watchers[m]
}

// SetupGlobalWatcher creates the watcher of the server (once) and
// registers it on the runner of the server.
func SetupGlobalWatcher(m *mottainai.Mottainai) error {
	watchersMutex.Lock()
	defer watchersMutex.Unlock()
	if _, ok := watchers[m]; ok {
		return nil
	}
	w := NewWatcher(m.DB, m.Config, m.Logger)
	if err := w.Register(m.Runner); err != nil {
		return err
	}
	watchers[m] = w
	return nil
}
