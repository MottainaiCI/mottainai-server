/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"sort"
	"time"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
)

const (
	// SchedulerHeartbeatSec is the interval of the heartbeats of the
	// schedulers.
	SchedulerHeartbeatSec = 30
	// SchedulerDeadTimeout is the time after that a scheduler without
	// heartbeat is considered not alive.
	SchedulerDeadTimeout = 3 * SchedulerHeartbeatSec * time.Second
)

func (m *Manager) orgManagedBy(a Actor, orgName string) (*organization.Organization, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	if !a.CanManageOrgScope(org.ID) {
		return nil, ErrForbidden
	}
	if !a.SysAdmin && !org.IsManager(a.ID) {
		if org.IsMember(a.ID) {
			return nil, ErrForbidden
		}
		return nil, wrap(ErrNotFound, "organization %s", orgName)
	}
	return org, nil
}

// SchedulerHeartbeat registers (or updates) a scheduler of an
// organization and returns the queues that it must monitor. The user
// of the scheduler must be a manager of the organization.
func (m *Manager) SchedulerHeartbeat(a Actor, id string, hb queues.SchedulerHeartbeat) (*queues.SchedulerAssignment, error) {
	if id == "" {
		return nil, wrap(ErrInvalid, "missing scheduler id")
	}
	// The schedulers use a token of the organization created by a
	// manager: the organization is the one of the token.
	if !a.IsScoped() || a.ScopeProject != "" {
		return nil, wrap(ErrForbidden, "the scheduler must use an API token of the organization")
	}
	if org := m.loadOrg(a.ScopeOrg); org != nil {
		if hb.Organization != "" && hb.Organization != org.Name {
			return nil, wrap(ErrInvalid, "the token belongs to the organization %s", org.Name)
		}
		hb.Organization = org.Name
	}
	org, err := m.orgManagedBy(a, hb.Organization)
	if err != nil {
		return nil, err
	}
	if err := hb.Config.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}

	now := time.Now().UTC().Format(time.RFC3339)
	s, err := dbstore.Get[queues.Scheduler](m.Driver, SchedulersColl, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		s = &queues.Scheduler{ID: id, RegisteredTime: now}
	} else if s.OrgID != org.ID && !a.SysAdmin && s.OrgID != "" {
		return nil, wrap(ErrConflict, "the scheduler %s is registered in another organization", id)
	}
	if s.OrgID != org.ID {
		// Moved to another organization: the override isn't valid.
		s.Override = nil
	}
	s.OrgID, s.OrgName = org.ID, org.Name
	s.Hostname, s.Version, s.UserID = hb.Hostname, hb.Version, a.ID
	s.Config = hb.Config
	s.Monitored = hb.Monitored
	if s.Monitored == nil {
		s.Monitored = []string{}
	}
	s.Agents = hb.Agents
	s.LastSeen = now
	if err := dbstore.Put(m.Driver, SchedulersColl, id, s); err != nil {
		return nil, err
	}
	return &queues.SchedulerAssignment{
		SchedulerQueues: s.Effective(),
		OrgID:           org.ID,
		Override:        s.Override != nil,
		HeartbeatSec:    SchedulerHeartbeatSec,
	}, nil
}

func schedulerView(s *queues.Scheduler, now time.Time) queues.SchedulerView {
	return queues.SchedulerView{
		Scheduler: *s,
		Effective: s.Effective(),
		Alive:     s.IsAlive(now, SchedulerDeadTimeout),
	}
}

// ListSchedulers returns the schedulers of the organization with the
// queues that they monitor (managers of the organization).
func (m *Manager) ListSchedulers(a Actor, orgName string) ([]queues.SchedulerView, error) {
	org, err := m.orgManagedBy(a, orgName)
	if err != nil {
		return nil, err
	}
	list, err := dbstore.Find[queues.Scheduler](m.Driver, SchedulersColl,
		dbcommon.Filter{"organization_id": org.ID}, "")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	ans := make([]queues.SchedulerView, 0, len(list))
	for i := range list {
		ans = append(ans, schedulerView(&list[i], now))
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].ID < ans[j].ID })
	return ans, nil
}

// AllSchedulers returns the schedulers of all the organizations
// (superadmin).
func (m *Manager) AllSchedulers(a Actor) ([]queues.SchedulerView, error) {
	if !a.SysAdmin {
		return nil, ErrForbidden
	}
	list, err := dbstore.Find[queues.Scheduler](m.Driver, SchedulersColl, dbcommon.Filter{}, "")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	ans := make([]queues.SchedulerView, 0, len(list))
	for i := range list {
		ans = append(ans, schedulerView(&list[i], now))
	}
	return ans, nil
}

func (m *Manager) orgScheduler(a Actor, orgName, id string) (*queues.Scheduler, error) {
	org, err := m.orgManagedBy(a, orgName)
	if err != nil {
		return nil, err
	}
	s, err := dbstore.Get[queues.Scheduler](m.Driver, SchedulersColl, id)
	if err != nil {
		return nil, err
	}
	if s == nil || s.OrgID != org.ID {
		return nil, wrap(ErrNotFound, "scheduler %s", id)
	}
	return s, nil
}

// ShowScheduler returns a scheduler of the organization.
func (m *Manager) ShowScheduler(a Actor, orgName, id string) (*queues.SchedulerView, error) {
	s, err := m.orgScheduler(a, orgName, id)
	if err != nil {
		return nil, err
	}
	v := schedulerView(s, time.Now().UTC())
	return &v, nil
}

// SetSchedulerQueues remaps at runtime the queues monitored by the
// scheduler: the scheduler applies them at the next heartbeat.
func (m *Manager) SetSchedulerQueues(a Actor, orgName, id string, spec queues.SchedulerQueues) (*queues.SchedulerView, error) {
	s, err := m.orgScheduler(a, orgName, id)
	if err != nil {
		return nil, err
	}
	if err := spec.Validate(); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	s.Override = &queues.QueuesOverride{
		SchedulerQueues: spec,
		UpdatedBy:       a.ID,
		UpdatedTime:     time.Now().UTC().Format(time.RFC3339),
	}
	if err := dbstore.Put(m.Driver, SchedulersColl, id, s); err != nil {
		return nil, err
	}
	v := schedulerView(s, time.Now().UTC())
	return &v, nil
}

// ClearSchedulerQueues removes the override: the scheduler returns to
// the queues of its configuration.
func (m *Manager) ClearSchedulerQueues(a Actor, orgName, id string) (*queues.SchedulerView, error) {
	s, err := m.orgScheduler(a, orgName, id)
	if err != nil {
		return nil, err
	}
	s.Override = nil
	if err := dbstore.Put(m.Driver, SchedulersColl, id, s); err != nil {
		return nil, err
	}
	v := schedulerView(s, time.Now().UTC())
	return &v, nil
}

// DeleteScheduler removes the registration of a scheduler (a running
// scheduler registers itself again at the next heartbeat).
func (m *Manager) DeleteScheduler(a Actor, orgName, id string) error {
	if _, err := m.orgScheduler(a, orgName, id); err != nil {
		return err
	}
	return m.Driver.DeleteDocument(SchedulersColl, id)
}
