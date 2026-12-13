/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package audit

import (
	"strings"
	"testing"
	"time"

	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
)

// memStore is a minimal dbcommon.DocumentStore (no BulkDeleter: the
// generic cleanup is used).
type memStore map[string]map[string]map[string]interface{}

func (m memStore) GetDocument(coll, id string) (map[string]interface{}, error) {
	return m[coll][id], nil
}
func (m memStore) PutDocument(coll, id string, doc map[string]interface{}) error {
	if m[coll] == nil {
		m[coll] = map[string]map[string]interface{}{}
	}
	m[coll][id] = doc
	return nil
}
func (m memStore) InsertDocument(coll, id string, doc map[string]interface{}) error {
	return m.PutDocument(coll, id, doc)
}
func (m memStore) DeleteDocument(coll, id string) error { delete(m[coll], id); return nil }
func (m memStore) FindDocuments(coll string, _ dbcommon.Filter, _ string) ([]dbcommon.DocItem, error) {
	ans := []dbcommon.DocItem{}
	for id, d := range m[coll] {
		ans = append(ans, dbcommon.DocItem{Id: id, Content: d})
	}
	return ans, nil
}
func (m memStore) EnsureCollection(string, [][]string) error { return nil }

func TestSummary(t *testing.T) {
	body := map[string]interface{}{
		"name":     "infra",
		"url":      "https://git.example.org/acme/infra.git",
		"password": "s3cret",
		"Token":    "abc",
		"privkey":  "deploy-key",
		"secret":   "infra-git-token",
		"note":     "auth:user:pass",
		"iac": map[string]interface{}{"net": map[string]interface{}{
			"environment": []interface{}{"TF_LOG=info", "API_TOKEN=xyz"},
			"properties":  map[string]interface{}{"client_secret": "zzz", "region": "eu"},
		}},
		"long": strings.Repeat("x", 2000),
	}
	d := Summary("req.", body, false)
	for k, want := range map[string]string{
		"req.name": "infra", "req.url": "https://git.example.org/acme/infra.git",
		"req.password": Redacted, "req.Token": Redacted, "req.privkey": Redacted,
		"req.secret": "infra-git-token", "req.note": Redacted,
	} {
		if d[k] != want {
			t.Errorf("%s: got %q, want %q", k, d[k], want)
		}
	}
	for _, leak := range []string{"xyz", "zzz", "s3cret", "auth:user"} {
		for k, v := range d {
			if strings.Contains(v, leak) {
				t.Errorf("%s leaks %q: %s", k, leak, v)
			}
		}
	}
	if !strings.Contains(d["req.iac"], "TF_LOG=info") || !strings.Contains(d["req.iac"], "API_TOKEN=***") {
		t.Errorf("nested data: %s", d["req.iac"])
	}
	if len(d["req.long"]) > maxFieldLen+3 {
		t.Error("value not truncated")
	}
	// Secrets: only the fields kept.
	d = Summary("req.", map[string]interface{}{"name": "db", "value": "p4ss", "key": "k"}, true, "name")
	if d["req.name"] != "db" || d["req.value"] != Redacted || d["req.key"] != Redacted {
		t.Errorf("secret: %v", d)
	}
}

func TestCleanup(t *testing.T) {
	s := memStore{}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	for i, age := range []int{0, 5, 29, 31, 90} {
		e := &Event{Action: "x", Time: now.AddDate(0, 0, -age).Format(TimeFormat)}
		e.ID = string(rune('a' + i))
		if err := Record(s, e); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := Cleanup(s, 0, now); n != 0 || len(s[Coll]) != 5 {
		t.Fatal("cleanup disabled removed events")
	}
	n, err := Cleanup(s, 30, now)
	if err != nil || n != 2 || len(s[Coll]) != 3 {
		t.Fatalf("cleanup: %d %v %d", n, err, len(s[Coll]))
	}
	// Fixed length format: the strings are sorted like the times.
	a := time.Date(2026, 1, 1, 0, 0, 0, 500000000, time.UTC).Format(TimeFormat)
	b := time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC).Format(TimeFormat)
	if !(a < b) || len(a) != len(b) {
		t.Fatalf("time format not sortable: %s %s", a, b)
	}
}
