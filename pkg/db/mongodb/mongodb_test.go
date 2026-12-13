/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mongodb

import (
	"fmt"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestNormalize(t *testing.T) {
	m, err := Normalize(bson.M{
		"i":   int32(3),
		"l":   int64(4),
		"arr": bson.A{"a", "b"},
		"sub": bson.M{"x": []string{"y"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if m["i"] != float64(3) || m["l"] != float64(4) {
		t.Fatalf("numbers not normalized: %#v", m)
	}
	if !reflect.DeepEqual(m["arr"], []interface{}{"a", "b"}) {
		t.Fatalf("array not normalized: %#v", m["arr"])
	}
	sub, ok := m["sub"].(map[string]interface{})
	if !ok || !reflect.DeepEqual(sub["x"], []interface{}{"y"}) {
		t.Fatalf("sub doc not normalized: %#v", m["sub"])
	}
}

func TestCleanDoc(t *testing.T) {
	in := map[string]interface{}{"ID": "1", "id": "2", "_id": "3", "_key": "4", "name": "n"}
	out := cleanDoc(in)
	if !reflect.DeepEqual(out, map[string]interface{}{"name": "n"}) {
		t.Fatalf("unexpected %#v", out)
	}
	if len(in) != 5 {
		t.Fatal("input map modified")
	}
}

func TestFieldFilter(t *testing.T) {
	if f, err := fieldFilter("key", "v"); err != nil || f["key"] != "v" {
		t.Fatalf("unexpected %v %v", f, err)
	}
	for _, bad := range []string{"", "$where"} {
		if _, err := fieldFilter(bad, "v"); err == nil {
			t.Fatalf("field %q accepted", bad)
		}
	}
}

func TestTaskFilterQuery(t *testing.T) {
	f := dbcommon.CreateTaskFilter(50, 2, 10, "ID", "ASC",
		setting.TASK_STATE_RUNNING, setting.TASK_RESULT_SUCCESS, "img.x", "na(me", "ab")
	q := taskFilterQuery(f)
	exp := bson.M{
		"status": setting.TASK_STATE_RUNNING,
		"result": setting.TASK_RESULT_SUCCESS,
		"image":  bson.M{"$regex": `img\.x`},
		"name":   bson.M{"$regex": `na\(me`},
		"_id":    bson.M{"$regex": "ab"},
	}
	if !reflect.DeepEqual(q, exp) {
		t.Fatalf("unexpected filter %#v", q)
	}
	if len(taskFilterQuery(dbcommon.TaskFilter{})) != 0 {
		t.Fatal("empty filter expected")
	}
}

func TestTaskFilterOptions(t *testing.T) {
	f := dbcommon.CreateTaskFilter(50, 2, 10, "ID", "ASC", "", "", "", "", "")
	sort, skip, limit := probeFindOptions(t, taskFilterOptions(f))
	if !reflect.DeepEqual(sort, bson.D{{Key: "_id", Value: 1}}) {
		t.Fatalf("unexpected sort %#v", sort)
	}
	if skip == nil || *skip != 20 || limit == nil || *limit != 10 {
		t.Fatalf("unexpected skip/limit %v %v", skip, limit)
	}

	f = dbcommon.CreateTaskFilter(50, 0, 5, "name", "bad", "", "", "", "", "")
	sort, _, _ = probeFindOptions(t, taskFilterOptions(f))
	if !reflect.DeepEqual(sort, bson.D{{Key: "name", Value: -1}, {Key: "_id", Value: -1}}) {
		t.Fatalf("unexpected sort %#v", sort)
	}
}

func probeFindOptions(t *testing.T, b *options.FindOptionsBuilder) (interface{}, *int64, *int64) {
	o := &options.FindOptions{}
	for _, set := range b.List() {
		if err := set(o); err != nil {
			t.Fatal(err)
		}
	}
	return o.Sort, o.Skip, o.Limit
}

func TestNodeQueueField(t *testing.T) {
	cases := map[string]string{
		"lxd": "queues.lxd", "": "", "a.b": "", "$x": "",
	}
	for in, exp := range cases {
		if got := nodeQueueField(in); got != exp {
			t.Fatalf("%q: got %q expected %q", in, got, exp)
		}
	}
}

func TestArrayExpr(t *testing.T) {
	add := arrayAppendExpr("f", "v")
	exp := bson.M{"$concatArrays": bson.A{
		bson.M{"$ifNull": bson.A{"$f", bson.A{}}},
		bson.A{bson.M{"$literal": "v"}},
	}}
	if !reflect.DeepEqual(add, exp) {
		t.Fatalf("unexpected %#v", add)
	}
	if _, ok := arrayRemoveExpr("f", "v")["$filter"]; !ok {
		t.Fatal("missing $filter")
	}
}

// Integration test, enabled only with MOTTAINAI_TEST_MONGO_URI.
func TestMongoIntegration(t *testing.T) {
	uri := os.Getenv("MOTTAINAI_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("MOTTAINAI_TEST_MONGO_URI not set")
	}
	cfg := setting.NewConfig(nil)
	cfg.GetDatabase().MongoURI = uri
	cfg.GetDatabase().DatabaseName = fmt.Sprintf("mottainai_test_%d", time.Now().UnixNano())

	d, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	d.Init()
	defer func() {
		d.Drop()
		d.Close()
	}()

	// Projects
	p := project.NewProject("proj", "org1", "owner1")
	id, err := d.InsertProject(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.GetProjectByName("org1", "proj")
	if err != nil || got.ID != id || got.Owner != "owner1" {
		t.Fatalf("unexpected project %#v %v", got, err)
	}
	if err := d.UpdateProject(id, map[string]interface{}{"description": "d"}); err != nil {
		t.Fatal(err)
	}
	if l, err := d.GetProjectsByOrg("org1"); err != nil || len(l) != 1 {
		t.Fatalf("unexpected %v %v", l, err)
	}
	if err := d.DeleteProject(id); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetProject(id); err == nil {
		t.Fatal("project not deleted")
	}

	// Queues
	q := &queues.Queue{Qid: "q1", Name: "lxd"}
	if _, err := d.InsertQueue(q); err != nil {
		t.Fatal(err)
	}
	if err := d.AddTaskInWaiting2Queue("q1", "t1"); err != nil {
		t.Fatal(err)
	}
	if err := d.AddTaskInWaiting2Queue("q1", "t1"); err == nil {
		t.Fatal("expected already present error")
	}
	if err := d.AddPipelineInWaiting2Queue("q1", "p1"); err != nil {
		t.Fatal(err)
	}
	if err := d.AddPipelineInProgress2Queue("q1", "p1"); err != nil {
		t.Fatal(err)
	}
	gq, err := d.GetQueueByKey("lxd")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gq.Waiting, []string{"t1"}) ||
		!reflect.DeepEqual(gq.PipelinesInProgress, []string{"p1"}) ||
		len(gq.PipelinesWaiting) != 0 {
		t.Fatalf("unexpected queue %#v", gq)
	}
	if err := d.DelTaskInWaiting2Queue("q1", "t1"); err != nil {
		t.Fatal(err)
	}
	if err := d.ResetQueueByQid("q1"); err != nil {
		t.Fatal(err)
	}
	gq, _ = d.GetQueueByQid("q1")
	if len(gq.Waiting) != 0 || len(gq.PipelinesInProgress) != 0 {
		t.Fatalf("queue not reset %#v", gq)
	}

	// Node queues
	if _, err := d.CreateNodeQueues(map[string]interface{}{
		"akey": "k", "nodeid": "n", "queues": map[string]interface{}{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.AddNodeQueuesTask("k", "n", "lxd", "t1"); err != nil {
		t.Fatal(err)
	}
	if err := d.AddNodeQueuesTask("k", "n", "lxd", "t1"); err != nil {
		t.Fatal(err)
	}
	nq, err := d.GetNodeQueuesByKey("k", "n")
	if err != nil || !reflect.DeepEqual(nq.Queues["lxd"], []string{"t1"}) {
		t.Fatalf("unexpected node queues %#v %v", nq, err)
	}
	if err := d.DelNodeQueuesTask("k", "n", "lxd", "t1"); err != nil {
		t.Fatal(err)
	}
	nq, _ = d.GetNodeQueuesByKey("k", "n")
	if len(nq.Queues["lxd"]) != 0 {
		t.Fatalf("task not removed %#v", nq)
	}

	// Bootstrap lock: only one of the concurrent instances gets it.
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ok, err := d.AcquireBootstrapLock("superadmin", fmt.Sprintf("i%d", i))
			if err != nil {
				t.Error(err)
				return
			}
			if ok {
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("expected one lock owner, got %d", winners)
	}
	if err := d.ReleaseBootstrapLock("superadmin"); err != nil {
		t.Fatal(err)
	}
	if ok, err := d.AcquireBootstrapLock("superadmin", "again"); err != nil || !ok {
		t.Fatalf("lock not acquired after release: %v %v", ok, err)
	}

	// Tasks of the user: owned and of the associated projects.
	for _, tk := range []map[string]interface{}{
		{"name": "mine", "owner_id": "u1", "project_id": "p0"},
		{"name": "project", "owner_id": "u2", "project_id": "p1"},
		{"name": "other", "owner_id": "u2", "project_id": "p2"},
	} {
		if _, err := d.InsertDoc(TaskColl, tk); err != nil {
			t.Fatal(err)
		}
	}
	names := func(l []agenttasks.Task) map[string]bool {
		ans := map[string]bool{}
		for _, t := range l {
			ans[t.Name] = true
		}
		return ans
	}
	l, err := d.AllUserTask(cfg, "u1", nil)
	if err != nil || !reflect.DeepEqual(names(l), map[string]bool{"mine": true}) {
		t.Fatalf("unexpected tasks %v %v", names(l), err)
	}
	l, err = d.AllUserTask(cfg, "u1", []string{"p1"})
	if err != nil || !reflect.DeepEqual(names(l), map[string]bool{"mine": true, "project": true}) {
		t.Fatalf("unexpected tasks %v %v", names(l), err)
	}
	res, err := d.AllUserFiltered(cfg, "u1", []string{"p1"},
		dbcommon.CreateTaskFilter(50, 0, 10, "name", "ASC", "", "", "", "", ""))
	if err != nil || res.Total != 2 || len(res.Tasks) != 2 {
		t.Fatalf("unexpected filtered tasks %+v %v", res, err)
	}
}
