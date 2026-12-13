/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"testing"
)

// fakeProvider records the source references.
type fakeProvider struct{ ref string }

func (f *fakeProvider) Type() string             { return "fake" }
func (f *fakeProvider) Label() string            { return "Fake" }
func (f *fakeProvider) EnsureCollections() error { return nil }
func (f *fakeProvider) List(Actor, string) ([]View, error) {
	return []View{{ID: "1", Provider: "fake"}}, nil
}
func (f *fakeProvider) Show(Actor, string, string) (*View, error) { return nil, nil }
func (f *fakeProvider) Create(context.Context, Actor, string, json.RawMessage) (*CreateResult, error) {
	return nil, nil
}
func (f *fakeProvider) Update(context.Context, Actor, string, string, json.RawMessage) (*View, error) {
	return nil, nil
}
func (f *fakeProvider) Delete(Actor, string, string) error                      { return nil }
func (f *fakeProvider) Connect(Actor, string, string) (*BrowserStep, error)     { return nil, nil }
func (f *fakeProvider) Connections(Actor, string, string) ([]Connection, error) { return nil, nil }
func (f *fakeProvider) Callback(context.Context, string, string, url.Values) (*CallbackResult, error) {
	return nil, nil
}
func (f *fakeProvider) Repositories(context.Context, Actor, string, string, string) ([]RepoView, error) {
	return nil, nil
}
func (f *fakeProvider) SetRepositories(Actor, string, string, string, []RepoSpec) (*Connection, error) {
	return nil, nil
}
func (f *fakeProvider) Disconnect(Actor, string, string, string) error { return nil }
func (f *fakeProvider) HandleEvent(context.Context, string, *http.Request, EventOptions) (*Event, error) {
	return nil, nil
}
func (f *fakeProvider) SourceCredentials(_ context.Context, ref, orgID, projectID string) ([]byte, error) {
	f.ref = ref
	return []byte("auth:u:p"), nil
}

func TestRegistry(t *testing.T) {
	f := &fakeProvider{}
	r := NewRegistry(f)
	if _, err := r.Get("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found: %v", err)
	}
	if l := r.Providers(); len(l) != 1 || l[0].Type != "fake" || l[0].Label != "Fake" {
		t.Fatalf("providers: %+v", l)
	}
	if l, err := r.List(Actor{}, "acme"); err != nil || len(l) != 1 {
		t.Fatalf("list: %+v %v", l, err)
	}

	ref := SourceRef("fake", "a:1:owner/repo")
	if !IsSourceRef(ref) || IsSourceRef("my-secret") {
		t.Fatal("IsSourceRef")
	}
	if v, err := r.SourceCredentials(context.Background(), ref, "o", "p"); err != nil || string(v) != "auth:u:p" || f.ref != "a:1:owner/repo" {
		t.Fatalf("source credentials: %q %v %q", v, err, f.ref)
	}
	if _, err := r.SourceCredentials(context.Background(), "integration:other:x", "o", "p"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown provider: %v", err)
	}
	if _, err := r.SourceCredentials(context.Background(), "integration:bad", "o", "p"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid reference: %v", err)
	}
}

func TestFindMapping(t *testing.T) {
	l := []RepoMapping{{Repo: "Acme/Site", ProjectID: "p1"}}
	if m := FindMapping(l, "acme/site"); m == nil || m.ProjectID != "p1" {
		t.Fatal("mapping not found (case insensitive)")
	}
	if FindMapping(l, "acme/other") != nil {
		t.Fatal("unexpected mapping")
	}
}
