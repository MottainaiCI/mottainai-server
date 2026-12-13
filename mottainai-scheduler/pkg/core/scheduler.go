/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/config"
	"github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/scheduler"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	"github.com/MottainaiCI/mottainai-server/pkg/utils"

	logrus "github.com/sirupsen/logrus"
)

type MottainaiScheduler struct {
	Config    *setting.Config
	Logger    *logging.Logger
	Runner    *runner.Runner
	Scheduler *scheduler.SimpleTaskScheduler

	ID       string
	Hostname string
}

func NewScheduler(config *setting.Config) *MottainaiScheduler {
	return &MottainaiScheduler{
		Config: config,
		Runner: runner.NewRunner("scheduler"),
	}
}

func secondsDuration(name string, sec int) (time.Duration, error) {
	if sec <= 0 {
		return 0, fmt.Errorf("invalid value %d for %s", sec, name)
	}
	return time.Duration(sec) * time.Second, nil
}

func (m *MottainaiScheduler) logError(msg string, err error) {
	m.Logger.WithFields(logrus.Fields{
		"component": "scheduler",
		"error":     err.Error(),
	}).Error(msg)
}

func (m *MottainaiScheduler) InitializeTimer(sched *scheduler.SimpleTaskScheduler) error {
	if err := sched.Setup(); err != nil {
		return errors.New("Something goes wrong with scheduler setup: " + err.Error())
	}

	cfg := m.Config.GetScheduler()
	dSchedule, err := secondsDuration("schedule_timer_sec", cfg.ScheduleTimerSec)
	if err != nil {
		return err
	}
	dSyncDflQueue, err := secondsDuration("sync_default_queue_sec", cfg.SyncDefaultQueueTimerSec)
	if err != nil {
		return err
	}
	dSyncNodes, err := secondsDuration("sync_nodes_sec", cfg.SyncNodesTimerSec)
	if err != nil {
		return err
	}

	_, err = m.Runner.Every("schedule", dSchedule, func(ctx context.Context, j *runner.Job) {
		if err := sched.Schedule(); err != nil {
			m.logError("Error on schedule tasks", err)
		}
	})
	if err != nil {
		return err
	}

	_, err = m.Runner.Every("align_nodes", dSyncNodes, func(ctx context.Context, j *runner.Job) {
		if err := sched.RetrieveNodes(); err != nil {
			m.logError("Error on retrieve nodes", err)
		}
	})
	if err != nil {
		return err
	}

	hb := cfg.HeartbeatSec
	if hb <= 0 {
		hb = 30
	}
	{
		_, err = m.Runner.Every("heartbeat", time.Duration(hb)*time.Second, func(ctx context.Context, j *runner.Job) {
			if err := sched.Heartbeat(); err != nil {
				m.logError("Error on heartbeat", err)
			}
		})
		if err != nil {
			return err
		}
	}

	_, err = m.Runner.AddJob("sync_default_queue", time.Now().Add(dSyncDflQueue),
		dSyncDflQueue, true, func(ctx context.Context, j *runner.Job) {
			if err := sched.RetrieveDefaultQueue(); err != nil {
				m.logError("Error on retrieve default queue", err)
			}
		})
	return err
}

func (m *MottainaiScheduler) Run() error {
	m.Logger = logging.New()
	m.Logger.SetupWithConfig(true, m.Config.ToMottainaiConfig())
	m.Logger.WithFields(logrus.Fields{
		"component": "scheduler",
	}).Info("Starting")

	m.ID = utils.GenID()
	m.Hostname = utils.Hostname()

	s := scheduler.NewSimpleTaskScheduler(m.Config)
	m.Scheduler = s

	if err := m.InitializeTimer(s); err != nil {
		return err
	}

	m.Runner.Run()
	return errors.New("Scheduler stopped")
}
