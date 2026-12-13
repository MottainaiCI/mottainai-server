/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client_test

import (
	"net/url"
	"testing"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
)

func TestUserListPage(t *testing.T) {
	srv, got := orgServer(t, 200, `{"items":[{"id":"u1","name":"mario"}],"total":3,"page":2,"page_size":1}`)
	p, err := client.UserListPage(orgClient(t, srv.URL), client.PageOpts{Page: 2, PageSize: 1, Search: "ma"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != "GET" || got.Path != "/api/v1/users" {
		t.Fatalf("unexpected request %s %s", got.Method, got.Path)
	}
	q, _ := url.ParseQuery(got.Query)
	if q.Get("page") != "2" || q.Get("page_size") != "1" || q.Get("search") != "ma" {
		t.Fatalf("unexpected query %s", got.Query)
	}
	if p.Total != 3 || len(p.Items) != 1 || p.Items[0].Name != "mario" {
		t.Fatalf("unexpected page %+v", p)
	}
}

func TestUserListAllStopsAtTotal(t *testing.T) {
	srv, _ := orgServer(t, 200, `{"items":[{"id":"u1"},{"id":"u2"}],"total":2,"page":1,"page_size":500}`)
	l, err := client.UserListAll(orgClient(t, srv.URL), "", 0)
	if err != nil || len(l) != 2 {
		t.Fatalf("unexpected result %v %v", l, err)
	}
}
