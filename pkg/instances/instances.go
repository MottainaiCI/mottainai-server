/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package instances keeps the history of the server instances: every
// mottainai-server process (daemon or webhook) has an id stored in
// web.instance_id_file and registers (on every start) a document with
// the hostname of the node, the services exposed, the version and the
// configuration (without credentials). The instance updates last_seen
// periodically and it's marked stopped on graceful shutdown.
package instances

import (
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/gofrs/uuid"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

const (
	// Coll is the collection of the server instances.
	Coll = "ServerInstances"

	// HeartbeatInterval is the interval of the update of last_seen.
	HeartbeatInterval = time.Minute

	// Services exposed by an instance.
	// ServiceAPI is the REST API (with the branding images of the
	// dashboard).
	ServiceAPI = "api"
	// ServiceFiles are the files of artefacts, namespaces, storages.
	ServiceFiles = "files"
	// ServiceWebHook are the forge webhooks.
	ServiceWebHook = "webhook"

	StatusRunning = "running"
	StatusStopped = "stopped"
	// StatusUnreachable is the computed status of an instance running
	// without heartbeat for 3 intervals (crash, kill, node down).
	StatusUnreachable = "unreachable"
)

// Instance is a start of a server.
type Instance struct {
	ID string `json:"id"`
	// IDFile is the file that stores the id on the node (empty when
	// the id is valid only for a run).
	IDFile   string `json:"id_file,omitempty"`
	Hostname string `json:"hostname"`
	// Services exposed: api, files and webhook (forge webhooks, also
	// embedded in the daemon with web.embed_webhookserver).
	Services  []string `json:"services"`
	Version   string   `json:"version"`
	Commit    string   `json:"build_commit,omitempty"`
	GoVersion string   `json:"go_version,omitempty"`
	PID       int      `json:"pid"`
	// URL and listen address of the server.
	URL    string `json:"url,omitempty"`
	Listen string `json:"listen,omitempty"`
	// Stored status: running or stopped.
	Status string `json:"status"`
	// FirstStartedTime is the first start with this id, StartedTime
	// the last one; Restarts counts the starts after the first.
	FirstStartedTime string `json:"first_started_time,omitempty"`
	Restarts         int    `json:"restarts"`
	StartedTime      string `json:"started_time"`
	LastSeen         string `json:"last_seen"`
	StoppedTime      string `json:"stopped_time,omitempty"`

	// Configuration of the instance without credentials.
	Config map[string]interface{} `json:"config,omitempty"`

	// Differences of the storage (backends) with the other running
	// instances at the start (see CheckStorage).
	StorageWarnings    []string `json:"storage_warnings,omitempty"`
	StorageCheckedTime string   `json:"storage_checked_time,omitempty"`
}

// Alive returns true if the instance is running and it sent an
// heartbeat in the last 3 intervals.
func (i *Instance) Alive(now time.Time) bool {
	if i.Status != StatusRunning {
		return false
	}
	t, err := time.Parse(time.RFC3339, i.LastSeen)
	if err != nil {
		return false
	}
	return now.Sub(t) <= 3*HeartbeatInterval
}

// EffectiveStatus returns the status with the instances running
// without heartbeat reported as unreachable.
func (i *Instance) EffectiveStatus(now time.Time) string {
	if i.Status == StatusRunning && !i.Alive(now) {
		return StatusUnreachable
	}
	return i.Status
}

// EnsureCollection creates the collection and its indexes.
func EnsureCollection(s dbcommon.DocumentStore) error {
	return s.EnsureCollection(Coll, [][]string{{"hostname"}, {"status"}})
}

func nowString() string { return time.Now().UTC().Format(time.RFC3339) }

// Registry is the registration of the running instance.
type Registry struct {
	Store dbcommon.DocumentStore

	mu       sync.Mutex
	instance Instance
}

// RegisterOptions are the data of the running instance.
type RegisterOptions struct {
	// ID of the instance (web.instance_id_file); empty to generate an
	// id valid only for this run.
	ID string
	// IDFile is the file of the id (empty for an id of the run).
	IDFile   string
	Services []string
	URL      string
	Listen   string
}

// Register creates or updates (restart with the same id) the document
// of the running instance. When the same id is alive on another node
// (the id file was copied or shared) it returns that instance as
// conflict: the registration is executed anyway.
func Register(s dbcommon.DocumentStore, cfg *setting.Config, o RegisterOptions) (r *Registry, conflict *Instance, err error) {
	if err := EnsureCollection(s); err != nil {
		return nil, nil, err
	}
	conf, err := cfg.RedactedMap()
	if err != nil {
		return nil, nil, fmt.Errorf("configuration: %w", err)
	}
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}
	id := o.ID
	if id == "" {
		u, err := uuid.NewV4()
		if err != nil {
			return nil, nil, err
		}
		id = u.String()
	}
	prev, err := dbstore.Get[Instance](s, Coll, id)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now().UTC()
	nowS := now.Format(time.RFC3339)
	inst := Instance{
		ID:               id,
		IDFile:           o.IDFile,
		Hostname:         hostname,
		Services:         o.Services,
		Version:          setting.MOTTAINAI_VERSION,
		Commit:           setting.BuildCommit,
		GoVersion:        setting.BuildGoVersion,
		PID:              os.Getpid(),
		URL:              o.URL,
		Listen:           o.Listen,
		Status:           StatusRunning,
		FirstStartedTime: nowS,
		StartedTime:      nowS,
		LastSeen:         nowS,
		Config:           conf,
	}
	if prev != nil {
		inst.Restarts = prev.Restarts + 1
		if prev.FirstStartedTime != "" {
			inst.FirstStartedTime = prev.FirstStartedTime
		}
		if prev.Alive(now) && prev.Hostname != hostname {
			conflict = prev
		}
	}
	r = &Registry{Store: s, instance: inst}
	if err := r.save(); err != nil {
		return nil, nil, err
	}
	return r, conflict, nil
}

// ID returns the id of the running instance.
func (r *Registry) ID() string { return r.instance.ID }

func (r *Registry) save() error {
	return dbstore.Put(r.Store, Coll, r.instance.ID, &r.instance)
}

// Heartbeat updates last_seen.
func (r *Registry) Heartbeat() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.instance.Status != StatusRunning {
		return nil
	}
	r.instance.LastSeen = nowString()
	return r.save()
}

// Stop marks the instance stopped.
func (r *Registry) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.instance.Status == StatusStopped {
		return nil
	}
	now := nowString()
	r.instance.Status = StatusStopped
	r.instance.LastSeen = now
	r.instance.StoppedTime = now
	return r.save()
}

// View is an instance returned by the API with the computed status.
type View struct {
	Instance
	Alive bool `json:"alive"`
}

func view(i Instance, now time.Time, withConfig bool) View {
	if !withConfig {
		i.Config = nil
	}
	alive := i.Alive(now)
	i.Status = i.EffectiveStatus(now)
	return View{Instance: i, Alive: alive}
}

// Filter of the list of the instances.
type Filter struct {
	Hostname string
	// running, stopped or unreachable (computed status).
	Status string
	// Service exposed (api, files, webhook).
	Service string
}

// HasService returns true if the instance exposes the service.
func (i *Instance) HasService(s string) bool {
	for _, x := range i.Services {
		if x == s {
			return true
		}
	}
	return false
}

// List returns the instances (without configuration) sorted by start
// time, newest first.
func List(s dbcommon.DocumentStore, f Filter) ([]View, error) {
	q := dbcommon.Filter{}
	if f.Hostname != "" {
		q["hostname"] = f.Hostname
	}
	list, err := dbstore.Find[Instance](s, Coll, q, "started_time")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	ans := make([]View, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		v := view(list[i], now, false)
		if f.Status != "" && v.Status != f.Status {
			continue
		}
		if f.Service != "" && !v.HasService(f.Service) {
			continue
		}
		ans = append(ans, v)
	}
	return ans, nil
}

// Get returns the instance with its configuration (nil if missing).
func Get(s dbcommon.DocumentStore, id string) (*View, error) {
	i, err := dbstore.Get[Instance](s, Coll, id)
	if err != nil || i == nil {
		return nil, err
	}
	v := view(*i, time.Now().UTC(), true)
	return &v, nil
}

// Delete removes the document of an instance. The instances alive
// can't be removed.
func Delete(s dbcommon.DocumentStore, id string) (found bool, alive bool, err error) {
	i, err := dbstore.Get[Instance](s, Coll, id)
	if err != nil || i == nil {
		return false, false, err
	}
	if i.Alive(time.Now().UTC()) {
		return true, true, nil
	}
	return true, false, s.DeleteDocument(Coll, id)
}
