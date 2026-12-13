/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	. "github.com/MottainaiCI/mottainai-server/pkg/client"
)

type recProgress struct {
	mu    sync.Mutex
	op    string
	name  string
	total int64
	bytes int64
	done  int
	err   error
}

func (r *recProgress) Add(n int64) { r.mu.Lock(); r.bytes += n; r.mu.Unlock() }
func (r *recProgress) Done(err error) {
	r.mu.Lock()
	r.done++
	r.err = err
	r.mu.Unlock()
}

func TestProgressUploadDownload(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 100000)
	file := filepath.Join(t.TempDir(), "art.bin")
	if err := os.WriteFile(file, payload, 0644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Length", "100000")
			w.Write(payload)
			return
		}
		r.ParseMultipartForm(1 << 20)
		w.Write([]byte("{}"))
	}))
	defer srv.Close()

	var recs []*recProgress
	f := newGuardTestFetcher(t, srv.URL)
	f.SetProgress(func(op, name string, total int64) Progress {
		p := &recProgress{op: op, name: name, total: total}
		recs = append(recs, p)
		return p
	})
	var logs []string
	f.SetLogger(func(s string) { logs = append(logs, s) })

	f.Doc("t1")
	if err := f.UploadArtefact(file, "/dir"); err != nil {
		t.Fatal(err)
	}
	f.Doc("")
	out := filepath.Join(t.TempDir(), "out.bin")
	if ok, err := f.Download(srv.URL+"/artefact/a/out.bin", out); !ok || err != nil {
		t.Fatal(err)
	}
	// Without a task the messages are local.
	f.AppendTaskOutput("hello\n")

	if len(recs) != 2 {
		t.Fatalf("expected 2 trackers, got %d", len(recs))
	}
	up, down := recs[0], recs[1]
	if up.op != ProgressUpload || up.name != "/dir/art.bin" || up.total != 100000 || up.bytes != 100000 || up.done != 1 || up.err != nil {
		t.Errorf("unexpected upload progress %+v", up)
	}
	if down.op != ProgressDownload || down.name != out || down.total != 100000 || down.bytes != 100000 || down.done != 1 {
		t.Errorf("unexpected download progress %+v", down)
	}
	if len(logs) != 1 || logs[0] != "hello\n" {
		t.Errorf("unexpected logs %v", logs)
	}
}
