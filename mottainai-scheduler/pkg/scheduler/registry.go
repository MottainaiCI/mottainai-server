/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scheduler

import (
	"fmt"
	"sort"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/client"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
	msetting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/MottainaiCI/mottainai-server/pkg/utils"
)

// Runtime is the configuration of the queues received from the server.
type Runtime struct {
	// Queues monitored (configuration or override of the managers).
	Queues queues.SchedulerQueues
	// Organization of the scheduler (empty: all the organizations
	// visible to the user of the scheduler).
	OrgID string
	// The queues come from an override of the managers.
	Override bool
	// Interval of the heartbeat.
	HeartbeatSec int
	// Queues monitored at the last cycle.
	Monitored []string
}

func (s *DefaultTaskScheduler) initRuntime() {
	cfg := s.Config.GetScheduler()
	s.runtime = Runtime{
		Queues: queues.SchedulerQueues{
			Queues:   append([]string{}, cfg.Queues...),
			Excluded: append([]string{}, cfg.ExcludedQueues...),
		},
		HeartbeatSec: cfg.HeartbeatSec,
		Monitored:    []string{},
	}
}

// GetRuntime returns a copy of the runtime configuration.
func (s *DefaultTaskScheduler) GetRuntime() Runtime {
	s.Mutex.Lock()
	defer s.Mutex.Unlock()
	r := s.runtime
	r.Queues.Queues = append([]string{}, r.Queues.Queues...)
	r.Queues.Excluded = append([]string{}, r.Queues.Excluded...)
	r.Monitored = append([]string{}, r.Monitored...)
	return r
}

// SchedulerID returns the id of the scheduler registered on the server.
func (s *DefaultTaskScheduler) SchedulerID() string {
	if id := s.Config.GetScheduler().ID; id != "" {
		return id
	}
	return utils.Hostname()
}

// Heartbeat registers the scheduler on the server with the queues of
// its configuration and the queues monitored, and applies the queues
// returned by the server (remapping defined at runtime by the managers
// of the organization). The api_key must be a token of the organization
// created by a manager: the organization is the one of the token.
func (s *DefaultTaskScheduler) Heartbeat() error {
	cfg := s.Config.GetScheduler()

	s.Mutex.Lock()
	monitored := append([]string{}, s.runtime.Monitored...)
	agents := len(s.Agents)
	s.Mutex.Unlock()

	hb := queues.SchedulerHeartbeat{
		Organization: cfg.Organization,
		Hostname:     utils.Hostname(),
		Version:      msetting.MOTTAINAI_VERSION,
		Config: queues.SchedulerQueues{
			Queues:   cfg.Queues,
			Excluded: cfg.ExcludedQueues,
		},
		Monitored: monitored,
		Agents:    agents,
	}
	var as queues.SchedulerAssignment
	err := client.RouteCall(s.Fetcher, v1.Schema.GetSchedulerRoute("heartbeat"),
		map[string]interface{}{":id": s.SchedulerID()}, hb, &as)
	if err != nil {
		return fmt.Errorf("heartbeat failed: %w", err)
	}

	s.Mutex.Lock()
	defer s.Mutex.Unlock()
	changed := !equalStrings(s.runtime.Queues.Queues, as.Queues) ||
		!equalStrings(s.runtime.Queues.Excluded, as.Excluded) || s.runtime.OrgID != as.OrgID
	s.runtime.Queues = as.SchedulerQueues
	s.runtime.OrgID = as.OrgID
	s.runtime.Override = as.Override
	if as.HeartbeatSec > 0 {
		s.runtime.HeartbeatSec = as.HeartbeatSec
	}
	if as.DefaultQueue != "" {
		s.DefaultQueue = as.DefaultQueue
	}
	if changed {
		fmt.Printf("Queues remapped: queues=%v excluded=%v (override=%v)\n",
			as.Queues, as.Excluded, as.Override)
	}
	return nil
}

// setMonitored records the queues monitored at the last cycle.
func (s *DefaultTaskScheduler) setMonitored(list []queues.Queue) {
	names := []string{}
	seen := map[string]bool{}
	for _, q := range list {
		if !seen[q.Name] {
			seen[q.Name] = true
			names = append(names, q.Name)
		}
	}
	sort.Strings(names)
	s.Mutex.Lock()
	s.runtime.Monitored = names
	s.Mutex.Unlock()
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
