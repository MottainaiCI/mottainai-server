/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func newGuardTestFetcher(t *testing.T, url string) *client.Fetcher {
	t.Helper()
	cfg := setting.NewConfig(nil)
	if err := cfg.Unmarshal(); err != nil {
		t.Fatal(err)
	}
	f := client.NewTokenClient(url+"/mottainai", "mytoken", cfg).(*client.Fetcher)
	f.SetRetries(3, 1)
	return f
}

func TestFetcherRestGuardHandleJSON(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if r.URL.Path != "/mottainai/api/test/42" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("filter") != "abc" {
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
		if got := r.Header.Get("Authorization"); got != "token mytoken" {
			t.Errorf("unexpected auth header %q", got)
		}
		if n == 1 {
			// Temporary error: the GET request must be retried.
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"name":"foo","value":3}`))
	}))
	defer srv.Close()

	f := newGuardTestFetcher(t, srv.URL)

	var target struct {
		Name  string `json:"name"`
		Value int    `json:"value"`
	}
	req := &schema.Request{
		Route: &schema.APIRoute{
			Path: "/api/test/:id",
			Type: "get",
		},
		Options: map[string]interface{}{":id": "42", "filter": "abc"},
		Target:  &target,
	}

	if err := f.Handle(req); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if target.Name != "foo" || target.Value != 3 {
		t.Fatalf("unexpected target %+v", target)
	}
	if c := atomic.LoadInt32(&calls); c != 2 {
		t.Fatalf("expected 2 calls (1 retry), got %d", c)
	}
}

func TestFetcherRestGuardAPIErrorNotRetried(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"not found","status":"ko"}`))
	}))
	defer srv.Close()

	f := newGuardTestFetcher(t, srv.URL)
	req := &schema.Request{
		Route: &schema.APIRoute{Path: "/api/missing", Type: "get"},
	}
	resp, err := f.HandleAPIResponse(req)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if resp.Error != "not found" || resp.Status != "ko" {
		t.Fatalf("unexpected response %+v", resp)
	}
	if c := atomic.LoadInt32(&calls); c != 1 {
		t.Fatalf("expected 1 call, got %d", c)
	}
}

func TestFetcherRestGuardPostNoRetry(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %s", err)
		}
		if r.PostForm.Get("name") != "bar" {
			t.Errorf("unexpected form %v", r.PostForm)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	f := newGuardTestFetcher(t, srv.URL)
	req := &schema.Request{
		Route: &schema.APIRoute{
			Path:        "/api/create",
			Type:        "post",
			ContentType: schema.ContentTypeFormUrlEncoded,
		},
		Options: map[string]interface{}{"name": "bar"},
	}
	_, err := f.HandleAPIResponse(req)
	if err == nil {
		t.Fatal("expected error")
	}
	if c := atomic.LoadInt32(&calls); c != 1 {
		t.Fatalf("expected 1 call (no retry), got %d", c)
	}
}

func TestFetcherRestGuardGetRetriesExhausted(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	f := newGuardTestFetcher(t, srv.URL)
	_, err := f.DownloadResource(srv.URL+"/mottainai/artefact/x", io.Discard, 0)
	if err == nil {
		t.Fatal("expected error")
	}
	if c := atomic.LoadInt32(&calls); c != 4 {
		t.Fatalf("expected 4 calls (3 retries), got %d", c)
	}
}

func TestFetcherRestGuardDownloadResource(t *testing.T) {
	payload := bytes.Repeat([]byte("mottainai"), 10000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token mytoken" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/mottainai/artefact/task1/file%231" &&
			r.URL.EscapedPath() != "/mottainai/artefact/task1/file%231" {
			t.Errorf("unexpected path %s", r.URL.EscapedPath())
		}
		w.Write(payload)
	}))
	defer srv.Close()

	f := newGuardTestFetcher(t, srv.URL)
	var buf bytes.Buffer
	ok, err := f.DownloadResource(srv.URL+"/mottainai/artefact/task1/file%231", &buf, 0)
	if err != nil || !ok {
		t.Fatalf("download failed: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Fatalf("unexpected payload of %d bytes", buf.Len())
	}

	// URL outside the BaseURL: a service for the host is created.
	buf.Reset()
	f.SetBaseURL("http://127.0.0.1:1/other")
	ok, err = f.DownloadResource(srv.URL+"/mottainai/artefact/task1/file%231", &buf, 0)
	if err != nil || !ok {
		t.Fatalf("download failed: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Fatalf("unexpected payload of %d bytes", buf.Len())
	}
}

func TestFetcherRestGuardUploadLargeFile(t *testing.T) {
	payload := bytes.Repeat([]byte("artefact"), 50000)
	file := filepath.Join(t.TempDir(), "art.bin")
	if err := os.WriteFile(file, payload, 0644); err != nil {
		t.Fatal(err)
	}

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Header.Get("Authorization") != "token mytoken" {
			t.Errorf("missing auth header")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %s", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.FormValue("name") != "art.bin" || r.URL.Path != "/mottainai/api/v1/tasks/t1/artefacts" {
			t.Errorf("unexpected form values %v", r.MultipartForm.Value)
		}
		fd, _, err := r.FormFile("file")
		if err != nil {
			t.Errorf("form file: %s", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer fd.Close()
		data, _ := io.ReadAll(fd)
		if !bytes.Equal(data, payload) {
			t.Errorf("unexpected file content of %d bytes", len(data))
		}
		w.Write([]byte("{}"))
	}))
	defer srv.Close()

	f := newGuardTestFetcher(t, srv.URL)
	f.Doc("t1")
	if err := f.UploadArtefact(file, "/"); err != nil {
		t.Fatalf("upload failed: %s", err)
	}
	if c := atomic.LoadInt32(&calls); c != 1 {
		t.Fatalf("expected 1 call, got %d", c)
	}
}
