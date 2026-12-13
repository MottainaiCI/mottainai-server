/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package instances

import (
	"encoding/json"
	"fmt"
	"sort"
	"testing"
	"time"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// memDocs is an in-memory document store (sorted by the sort field).
type memDocs struct {
	docs map[string]map[string]map[string]interface{}
}

func newMemDocs() *memDocs { return &memDocs{docs: map[string]map[string]map[string]interface{}{}} }

func cp(d map[string]interface{}) map[string]interface{} {
	b, _ := json.Marshal(d)
	ans := map[string]interface{}{}
	json.Unmarshal(b, &ans)
	return ans
}
func (m *memDocs) GetDocument(c, id string) (map[string]interface{}, error) {
	if d, ok := m.docs[c][id]; ok {
		return cp(d), nil
	}
	return nil, nil
}
func (m *memDocs) PutDocument(c, id string, d map[string]interface{}) error {
	if m.docs[c] == nil {
		m.docs[c] = map[string]map[string]interface{}{}
	}
	m.docs[c][id] = cp(d)
	return nil
}
func (m *memDocs) InsertDocument(c, id string, d map[string]interface{}) error {
	if _, ok := m.docs[c][id]; ok {
		return dbcommon.ErrDuplicate
	}
	return m.PutDocument(c, id, d)
}
func (m *memDocs) DeleteDocument(c, id string) error { delete(m.docs[c], id); return nil }
func (m *memDocs) FindDocuments(c string, f dbcommon.Filter, s string) ([]dbcommon.DocItem, error) {
	ans := []dbcommon.DocItem{}
	for id, d := range m.docs[c] {
		ok := true
		for k, v := range f {
			if fmt.Sprint(d[k]) != fmt.Sprint(v) {
				ok = false
			}
		}
		if ok {
			ans = append(ans, dbcommon.DocItem{Id: id, Content: cp(d)})
		}
	}
	sort.Slice(ans, func(i, j int) bool {
		if s == "" {
			return ans[i].Id < ans[j].Id
		}
		return fmt.Sprint(ans[i].Content.(map[string]interface{})[s]) <
			fmt.Sprint(ans[j].Content.(map[string]interface{})[s])
	})
	return ans, nil
}
func (m *memDocs) EnsureCollection(string, [][]string) error { return nil }

func TestRegistryLifecycle(t *testing.T) {
	s := newMemDocs()
	cfg := &setting.Config{}
	cfg.Database.Password = "secret"
	cfg.Web.AppURL = "http://ci.example.com"

	r, conflict, err := Register(s, cfg, RegisterOptions{
		Services: []string{ServiceAPI, ServiceFiles, ServiceWebHook}, URL: "http://ci.example.com", Listen: ":9090"})
	if err != nil || conflict != nil {
		t.Fatal(err, conflict)
	}

	v, err := Get(s, r.ID())
	if err != nil || v == nil {
		t.Fatalf("get: %v %v", v, err)
	}
	if v.Hostname == "" || !v.HasService(ServiceWebHook) || !v.HasService(ServiceAPI) || v.Status != StatusRunning || !v.Alive {
		t.Fatalf("unexpected instance %+v", v)
	}
	if v.Config["db"].(map[string]interface{})["db_password"] != "<redacted>" {
		t.Fatalf("password not redacted: %v", v.Config["db"])
	}
	if v.Config["web"].(map[string]interface{})["application_url"] != "http://ci.example.com" {
		t.Fatalf("config not stored: %v", v.Config["web"])
	}

	if _, alive, _ := Delete(s, r.ID()); !alive {
		t.Fatal("alive instance removed")
	}

	if err := r.Heartbeat(); err != nil {
		t.Fatal(err)
	}
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}
	// Heartbeat after the stop doesn't revive the instance.
	if err := r.Heartbeat(); err != nil {
		t.Fatal(err)
	}
	v, _ = Get(s, r.ID())
	if v.Status != StatusStopped || v.Alive || v.StoppedTime == "" {
		t.Fatalf("unexpected stopped instance %+v", v)
	}
	// A stopped instance can be removed from the history.
	stopped := v.Instance
	stopped.ID = "stopped"
	if err := dbstore.Put(s, Coll, stopped.ID, &stopped); err != nil {
		t.Fatal(err)
	}
	if found, alive, err := Delete(s, "stopped"); !found || alive || err != nil {
		t.Fatalf("delete of a stopped instance: %v %v %v", found, alive, err)
	}
	if v, _ := Get(s, "stopped"); v != nil {
		t.Fatal("stopped instance not removed")
	}

	// A running instance without heartbeat is unreachable.
	old := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	lost := Instance{ID: "lost", Hostname: "node2", Services: []string{ServiceWebHook},
		Status: StatusRunning, StartedTime: old, LastSeen: old}
	if err := dbstore.Put(s, Coll, lost.ID, &lost); err != nil {
		t.Fatal(err)
	}

	list, err := List(s, Filter{})
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v %v", list, err)
	}
	if list[0].ID != r.ID() || list[1].Status != StatusUnreachable || list[0].Config != nil {
		t.Fatalf("unexpected list %+v", list)
	}
	if list, _ := List(s, Filter{Hostname: "node2"}); len(list) != 1 || list[0].ID != "lost" {
		t.Fatalf("hostname filter: %+v", list)
	}
	if list, _ := List(s, Filter{Status: StatusUnreachable}); len(list) != 1 || list[0].ID != "lost" {
		t.Fatalf("status filter: %+v", list)
	}
	// Both the instances expose the webhooks, only one the API.
	if list, _ := List(s, Filter{Service: ServiceWebHook}); len(list) != 2 {
		t.Fatalf("service filter webhook: %+v", list)
	}
	if list, _ := List(s, Filter{Service: ServiceAPI}); len(list) != 1 || list[0].ID != r.ID() {
		t.Fatalf("service filter api: %+v", list)
	}

	if found, alive, err := Delete(s, "lost"); !found || alive || err != nil {
		t.Fatalf("delete: %v %v %v", found, alive, err)
	}
	if v, _ := Get(s, "lost"); v != nil {
		t.Fatal("instance not removed")
	}
}

func TestRegisterStableID(t *testing.T) {
	s := newMemDocs()
	cfg := &setting.Config{}
	o := RegisterOptions{ID: "fixed-id", IDFile: "/var/lib/mottainai/mottainai-server.id", Services: []string{ServiceAPI}}

	r, _, err := Register(s, cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := Get(s, "fixed-id")
	if r.ID() != "fixed-id" || first.Restarts != 0 || first.FirstStartedTime == "" || first.IDFile != o.IDFile {
		t.Fatalf("unexpected first registration %+v", first)
	}
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}

	// Restart: same document, updated.
	o.Services = []string{ServiceAPI, ServiceWebHook}
	r2, conflict, err := Register(s, cfg, o)
	if err != nil || conflict != nil || r2.ID() != "fixed-id" {
		t.Fatalf("restart: %v %v", err, conflict)
	}
	v, _ := Get(s, "fixed-id")
	if v.Restarts != 1 || v.Status != StatusRunning || v.StoppedTime != "" ||
		v.FirstStartedTime != first.FirstStartedTime || !v.HasService(ServiceWebHook) {
		t.Fatalf("unexpected restarted instance %+v", v)
	}
	if list, _ := List(s, Filter{}); len(list) != 1 {
		t.Fatalf("restart created a new document: %d", len(list))
	}

	// The same id alive on another node is reported as conflict.
	other := v.Instance
	other.Hostname = "another-node"
	if err := dbstore.Put(s, Coll, other.ID, &other); err != nil {
		t.Fatal(err)
	}
	if _, conflict, err := Register(s, cfg, o); err != nil || conflict == nil || conflict.Hostname != "another-node" {
		t.Fatalf("conflict not detected: %v %v", conflict, err)
	}
}
