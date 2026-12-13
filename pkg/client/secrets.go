/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
)

// outputMaskers contains the masker of the secret values of the task
// handled by a fetcher (the agent uses a fetcher per task).
var outputMaskers sync.Map // *Fetcher -> *storagecrypt.Masker

// SetOutputMasker sets the masker applied to the task output sent by
// the client (AppendTaskOutput/SetTaskOutput). nil removes it.
func SetOutputMasker(c HttpClient, m *storagecrypt.Masker) {
	f, ok := c.(*Fetcher)
	if !ok {
		return
	}
	if m == nil {
		outputMaskers.Delete(f)
		return
	}
	outputMaskers.Store(f, m)
}

func (f *Fetcher) maskOutput(s string) string {
	if v, ok := outputMaskers.Load(f); ok {
		return v.(*storagecrypt.Masker).Mask(s)
	}
	return s
}

// ticketRequest executes a request to an agent-only task route with
// the ticket of the handshake and decodes the JSON response in target.
func (f *Fetcher) ticketRequest(method, route string, opts map[string]interface{},
	ticket string, target interface{}) error {
	path := v1.Schema.GetTaskRoute(route).InterpolatePath(opts)
	h := http.Header{}
	h.Set(storagecrypt.HeaderTicket, ticket)
	h.Set("Accept", "application/json")
	t, err := f.doRequest(&restRequest{
		Method: method,
		Url:    f.BaseURL + f.Config.GetWeb().BuildURI("") + path,
		Header: h,
		Retry:  method == http.MethodGet,
	})
	if err != nil {
		return err
	}
	defer t.Rip()
	if t.Response == nil || t.Response.Body == nil {
		return errors.New("empty response from server")
	}
	data, err := io.ReadAll(io.LimitReader(t.Response.Body, 8*1024*1024))
	if err != nil {
		return err
	}
	jerr := json.Unmarshal(data, target)
	if !responseSuccess(t.Response) {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return errors.New("Error: " + t.Response.Status)
	}
	return jerr
}

// TaskSecrets retrieves the secrets requested by the task. The payload
// is sealed by the server with a key derived from the session key of
// the handshake: the request carries the ticket of the handshake and
// the values are decrypted only in memory. The caller must wipe the
// values (storagecrypt.WipeSecrets). The warnings are messages for the
// task output.
func (f *Fetcher) TaskSecrets(taskid string, key *storagecrypt.Key) ([]storagecrypt.SecretValue, []string, error) {
	if key == nil || key.Ticket() == "" {
		return nil, nil, errors.New("no session key: handshake required")
	}
	resp := &storagecrypt.SecretsResponse{}
	if err := f.ticketRequest(http.MethodPost, "secrets",
		map[string]interface{}{":id": taskid}, key.Ticket(), resp); err != nil {
		return nil, nil, err
	}
	if resp.Status != "ok" {
		msg := resp.Error
		if msg == "" {
			msg = "secrets refused by the server"
		}
		return nil, resp.Warnings, errors.New(msg)
	}
	if resp.Scheme != storagecrypt.SecretsScheme {
		return nil, resp.Warnings, errors.New("unsupported secrets scheme " + resp.Scheme)
	}
	data, err := base64.StdEncoding.DecodeString(resp.Payload)
	if err != nil {
		return nil, resp.Warnings, errors.New("invalid secrets payload")
	}
	values, err := key.OpenSecrets(taskid, data)
	if err != nil {
		return nil, resp.Warnings, err
	}
	return values, resp.Warnings, nil
}

// taskStorageFiles returns the files of a storage of the task with the
// ticket of the handshake (the agents can't use the storage routes).
func (f *Fetcher) taskStorageFiles(storage string) ([]blobstore.Entry, error) {
	if f.storageKey == nil || f.storageKey.Ticket() == "" {
		return nil, errors.New("no storage ticket available")
	}
	var files []blobstore.Entry
	err := f.ticketRequest(http.MethodGet, "storage_files",
		map[string]interface{}{":id": f.docID, ":sid": storage, "details": "true"}, f.storageKey.Ticket(), &files)
	return files, err
}
