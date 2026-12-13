/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	"github.com/mxk/go-flowrate/flowrate"
)

// NamespaceSyncOptions is the body of the namespace sync request
// (see pkg/namespace.SyncOptions).
type NamespaceSyncOptions struct {
	From    string   `json:"from"`
	Delete  bool     `json:"delete,omitempty"`
	DryRun  bool     `json:"dry_run,omitempty"`
	Filters []string `json:"filters,omitempty"`
}

// NamespaceSyncReport is the response of the namespace sync.
type NamespaceSyncReport struct {
	Source      string   `json:"source"`
	Destination string   `json:"destination"`
	DryRun      bool     `json:"dry_run"`
	Copied      []string `json:"copied"`
	Deleted     []string `json:"deleted"`
	Unchanged   int      `json:"unchanged"`
	Skipped     int      `json:"skipped"`
	Status      string   `json:"status,omitempty"`
	Error       string   `json:"error,omitempty"`
}

func jsonBody(v interface{}) (*bytes.Reader, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

// TaskStorageKey runs the storage key handshake with the server
// (ephemeral X25519 + HKDF-SHA256) and returns the session key with the
// ticket to send on the encrypted downloads. The key must be kept only
// in memory and wiped after use.
func (f *Fetcher) TaskStorageKey(taskid string) (*storagecrypt.Key, error) {
	hs, err := storagecrypt.NewClientHandshake()
	if err != nil {
		return nil, err
	}
	body, err := jsonBody(hs.Request())
	if err != nil {
		return nil, err
	}
	resp := &storagecrypt.HandshakeResponse{}
	req := &schema.Request{
		Route:   v1.Schema.GetTaskRoute("storage_key"),
		Options: map[string]interface{}{":id": taskid},
		Body:    body,
		Target:  resp,
	}
	if err := f.Handle(req); err != nil {
		if resp.Error != "" {
			return nil, errors.New(resp.Error)
		}
		return nil, err
	}
	if resp.Status != "ok" {
		msg := resp.Error
		if msg == "" {
			msg = "storage key handshake refused"
		}
		return nil, errors.New(msg)
	}
	return hs.Finish(resp, taskid)
}

// downloadStorageEncrypted downloads a storage file encrypted with the
// session key: the ticket is sent only to the encrypted route.
func (f *Fetcher) downloadStorageEncrypted(url, where string) (bool, error) {
	if f.storageKey == nil || f.storageKey.Ticket() == "" {
		return false, errors.New("no storage ticket available")
	}
	output, err := os.Create(where)
	if err != nil {
		return false, err
	}
	defer output.Close()

	h := http.Header{}
	h.Set(storagecrypt.HeaderTicket, f.storageKey.Ticket())
	t, err := f.doRequest(&restRequest{
		Method: http.MethodGet,
		Url:    url,
		Header: h,
		Retry:  true,
	})
	if err != nil {
		return false, err
	}
	defer t.Rip()

	var body io.Reader = t.Response.Body
	if rate := f.Config.GetAgent().DownloadRateLimit; rate != 0 {
		body = flowrate.NewReader(t.Response.Body, 1024*rate)
	}
	if !responseSuccess(t.Response) {
		return false, errors.New("Error: " + t.Response.Status)
	}
	if _, err := io.Copy(output, body); err != nil {
		return false, err
	}
	return true, nil
}

// SetStorageKey enables the encrypted download of the storages.
func (f *Fetcher) SetStorageKey(k *storagecrypt.Key) { f.storageKey = k }
func (f *Fetcher) GetStorageKey() *storagecrypt.Key  { return f.storageKey }

// StatsDaily retrieves the daily task statistics (dates YYYY-MM-DD,
// empty for the default range).
func (f *Fetcher) StatsDaily(from, to string, target interface{}) error {
	opts := map[string]interface{}{}
	if from != "" {
		opts["from"] = from
	}
	if to != "" {
		opts["to"] = to
	}
	req := &schema.Request{
		Route:   v1.Schema.GetStatsRoute("daily"),
		Options: opts,
		Target:  target,
	}
	return f.Handle(req)
}
