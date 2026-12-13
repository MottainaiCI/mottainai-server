/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package stats

import (
	"context"
	"sync"
	"time"

	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	logrus "github.com/sirupsen/logrus"
)

// Store is the subset of the database driver used by the collector.
type Store interface {
	// GetTasksSince returns the tasks created, started or ended
	// after the timestamp in input (task time layout).
	GetTasksSince(since string) ([]tasks.Task, error)
	UpsertTaskStatsDaily(s *DailyTaskStats) error
	GetTaskStatsDaily(q Query) ([]DailyTaskStats, error)
	AllProjects() []project.Project
}

// Collector updates periodically the collection with the daily
// statistics of the tasks.
type Collector struct {
	Config *setting.Config
	Logger *logging.Logger
	Store  Store

	// Now is used by the tests.
	Now func() time.Time

	mutex       sync.Mutex
	initialized bool
}

func NewCollector(config *setting.Config, logger *logging.Logger, store Store) *Collector {
	return &Collector{
		Config: config,
		Logger: logger,
		Store:  store,
		Now:    time.Now,
	}
}

// Collect recalculates the days of the lookback window. The first
// execution recalculates the history_days window.
func (c *Collector) Collect() (int, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	cfg := c.Config.GetStats()
	window := cfg.LookbackDays
	if !c.initialized {
		window = cfg.HistoryDays
	}
	if window < 1 {
		window = 1
	}

	now := c.Now().UTC()
	since := Since(now, window-1)
	list, err := c.Store.GetTasksSince(since.Format(TaskTimeLayout))
	if err != nil {
		return 0, err
	}

	orgs := map[string]string{}
	for _, p := range c.Store.AllProjects() {
		orgs[p.ID] = p.OrgID
	}
	days := Days(since, now)
	for _, s := range ComputeScoped(list, days, now, func(p string) string { return orgs[p] }) {
		if err := c.Store.UpsertTaskStatsDaily(s); err != nil {
			return 0, err
		}
	}
	c.initialized = true
	return len(days), nil
}

// Register adds the collector job to the runner.
func (c *Collector) Register(r *runner.Runner) error {
	interval, err := c.Config.GetStats().GetInterval()
	if err != nil {
		return err
	}
	_, err = r.Every("task-stats-daily", interval, func(ctx context.Context, job *runner.Job) {
		start := time.Now()
		n, err := c.Collect()
		fields := logrus.Fields{
			"component": "stats",
			"days":      n,
			"elapsed":   time.Since(start).String(),
		}
		if err != nil {
			c.Logger.WithFields(fields).Error("Error on update daily task stats: " + err.Error())
			return
		}
		c.Logger.WithFields(fields).Debug("Daily task stats updated")
	})
	return err
}
