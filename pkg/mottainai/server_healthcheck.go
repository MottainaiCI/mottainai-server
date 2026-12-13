/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"context"
	"fmt"
	"strconv"
	"time"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	logrus "github.com/sirupsen/logrus"
)

// Monitor state of tasks and nodes
// If a task hasn't been updated for a long time, and it's running we mark it as errored and
// we annotate in the task field the reason for the abort (agent unreachable).
// In the same way, we need to notice whenever an agent goes offline for long time, and abort all the running tasks assigned to it.

// HealthCheckRun registers the healthcheck job on the server runner.
func (m *Mottainai) HealthCheckRun(interval int) error {
	if interval <= 0 {
		return fmt.Errorf("invalid healthcheck interval %d", interval)
	}
	m.Logger.WithFields(logrus.Fields{
		"component": "server_healthcheck",
		"interval":  interval,
	}).Info("Starting")
	_, err := m.Runner.Every("server_healthcheck",
		time.Duration(interval)*time.Second,
		func(ctx context.Context, j *runner.Job) {
			if err := m.HealthCheck(m.DB, m.Config); err != nil {
				m.Logger.WithFields(logrus.Fields{
					"component": "server_healthcheck",
					"error":     err.Error(),
				}).Error("Healthcheck failed")
			}
		})
	return err
}

// Idempotent action
func (m *Mottainai) HealthCheck(d *database.Database, config *setting.Config) error {

	// In case of config reloads, service is still up, but we disable the actions if they are set to 0
	// We could also disable/enable the service as necessary, but that is low hanging fruit for later
	if config.GetWeb().TaskDeadline != 0 {
		// Deadline to 0 means to disable the check

		err := m.CheckTasksDeadline(d, config)
		if err != nil {
			return err
		}
	}

	if config.GetWeb().NodeDeadline != 0 {
		err := m.CheckNodesDeadline(d, config)
		if err != nil {
			return err
		}
	}
	return nil
}

func MarkTaskAborted(id, reason string, d *database.Database) error {
	return d.Driver.UpdateTask(id, map[string]interface{}{
		"status": setting.TASK_STATE_STOPPED,
		"result": setting.TASK_RESULT_ERROR,
		"output": "Task exceeded deadline: " + reason,
	})
}

func (m *Mottainai) CheckTasksDeadline(d *database.Database, config *setting.Config) error {

	tasks, e := d.Driver.GetTaskByStatus(config, setting.TASK_STATE_RUNNING)
	if e != nil {
		return e
	}
	for _, t := range tasks {
		now := time.Now().UTC()
		if len(t.UpdatedTime) > 0 {
			last_update, e := time.Parse(setting.Timeformat, t.UpdatedTime)
			if e != nil {
				return e
			}

			if int(now.Sub(last_update).Seconds()) > config.GetWeb().TaskDeadline {
				func() {
					l := m.Logger
					l.WithFields(logrus.Fields{
						"component": "server_healthcheck",
						"action":    "abort",
						"task":      t.ID,
					}).Info("Exceeded task deadline (" + strconv.Itoa(config.GetWeb().TaskDeadline) + "s)")
				}()
				e = MarkTaskAborted(t.ID, "No updates to the task since "+now.Sub(last_update).String(), d)
				if e != nil {
					return e
				}
			}
		}
	}

	return nil
}

func (m *Mottainai) CheckNodesDeadline(d *database.Database, config *setting.Config) error {
	// FIXME: O(n) for now, bad performance.
	//But usually this should be fine as we don't have as many hosts as tasks
	nodes := d.Driver.AllNodes()

	for _, n := range nodes {
		last_update, e := time.Parse(setting.Timeformat, n.LastReport)
		if e != nil {
			return e
		}
		now := time.Now().UTC()

		if int(now.Sub(last_update).Seconds()) > config.GetWeb().NodeDeadline {
			// If node is down, check among its tasks
			//  tasks, _ := d.Driver.AllNodeTask(db.Config, node.NodeID)
			// Probably there will be less running rather then hosts presents in the cluster
			tasks, e := d.Driver.GetTaskByStatus(config, setting.TASK_STATE_RUNNING)
			if e != nil {
				return e
			}
			for _, t := range tasks {
				if t.Node == n.ID {
					func() {
						l := m.Logger
						l.WithFields(logrus.Fields{
							"component": "server_healthcheck",
							"action":    "abort",
							"task":      t.ID,
						}).Info("Exceeded node deadline (" + strconv.Itoa(config.GetWeb().TaskDeadline) + "s)")
					}()
					e = MarkTaskAborted(t.ID, "Didn't heard from the node since "+now.Sub(last_update).String(), d)
					if e != nil {
						return e
					}
				}
			}
		}
	}
	return nil
}
