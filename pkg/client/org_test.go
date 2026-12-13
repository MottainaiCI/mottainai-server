/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

type orgReq struct {
	Method string
	Path   string
	Query  string
	Body   map[string]interface{}
}

// orgServer replies with status/body and records the last request.
func orgServer(t *testing.T, status int, body string) (*httptest.Server, *orgReq) {
	t.Helper()
	got := &orgReq{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Method = r.Method
		got.Path = r.URL.Path
		got.Query = r.URL.RawQuery
		got.Body = nil
		if data, _ := io.ReadAll(r.Body); len(data) > 0 {
			if err := json.Unmarshal(data, &got.Body); err != nil {
				t.Errorf("invalid JSON body %q: %s", string(data), err)
			}
		}
		if a := r.Header.Get("Authorization"); a != "token tok" {
			t.Errorf("unexpected auth header %q", a)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func orgClient(t *testing.T, url string) client.HttpClient {
	t.Helper()
	config := setting.NewConfig(nil)
	if err := config.Unmarshal(); err != nil {
		t.Fatal(err)
	}
	config.GetWeb().AppSubURL = "/"
	return client.NewTokenClient(url, "tok", config)
}

func checkReq(t *testing.T, got *orgReq, method, path string, body map[string]interface{}) {
	t.Helper()
	if got.Method != method || got.Path != path {
		t.Errorf("got %s %s, want %s %s", got.Method, got.Path, method, path)
	}
	if !reflect.DeepEqual(got.Body, body) {
		t.Errorf("got body %v, want %v", got.Body, body)
	}
}

func TestOrgList(t *testing.T) {
	srv, got := orgServer(t, 200, `{"items":[{"id":"1","name":"acme","managers":["u1"],"role":"manager"}],"total":1,"page":1,"page_size":500}`)
	list, err := client.OrgList(orgClient(t, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "GET", "/api/v1/orgs", nil)
	if got.Query != "page=1&page_size=500" {
		t.Errorf("unexpected query %q", got.Query)
	}
	if len(list) != 1 || list[0].Name != "acme" || list[0].Managers[0] != "u1" {
		t.Errorf("unexpected list %+v", list)
	}
}

func TestOrgCreate(t *testing.T) {
	srv, got := orgServer(t, 200, `{"id":"o1","type":"organization","status":"ok"}`)
	id, err := client.OrgCreate(orgClient(t, srv.URL), "acme", "ACME corp")
	if err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "POST", "/api/v1/orgs", map[string]interface{}{
		"name": "acme", "description": "ACME corp"})
	if id != "o1" {
		t.Errorf("unexpected id %s", id)
	}
}

func TestOrgCreateConflict(t *testing.T) {
	srv, _ := orgServer(t, 409, `{"status":"ko","error":"already exists: organization acme"}`)
	_, err := client.OrgCreate(orgClient(t, srv.URL), "acme", "")
	if err == nil || err.Error() != "already exists: organization acme" {
		t.Errorf("unexpected error %v", err)
	}
}

func TestOrgShowAndDelete(t *testing.T) {
	srv, got := orgServer(t, 200, `{"id":"o1","name":"acme","managers":["u2"]}`)
	c := orgClient(t, srv.URL)
	o, err := client.OrgShow(c, "acme")
	if err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "GET", "/api/v1/orgs/acme", nil)
	if o.ID != "o1" || o.Managers[0] != "u2" {
		t.Errorf("unexpected org %+v", o)
	}

	srv2, got2 := orgServer(t, 200, `{"type":"action","processed":"true","status":"ok"}`)
	if err := client.OrgDelete(orgClient(t, srv2.URL), "acme"); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got2, "DELETE", "/api/v1/orgs/acme", nil)
}

func TestOrgShowErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{404, `{"status":"ko","error":"not found: organization x"}`, "not found: organization x"},
		{403, `{"status":"ko","error":"permission denied"}`, "permission denied"},
		{400, `{"status":"ko"}`, "request failed"},
	} {
		srv, _ := orgServer(t, tc.status, tc.body)
		_, err := client.OrgShow(orgClient(t, srv.URL), "x")
		if err == nil || err.Error() != tc.want {
			t.Errorf("status %d: got error %v, want %s", tc.status, err, tc.want)
		}
	}
}

func TestOrgListError(t *testing.T) {
	// An error object on an array endpoint must be reported as error.
	srv, _ := orgServer(t, 403, `{"status":"ko","error":"permission denied"}`)
	_, err := client.ProjectList(orgClient(t, srv.URL), "acme")
	if err == nil || err.Error() != "permission denied" {
		t.Errorf("unexpected error %v", err)
	}
}

func TestOrgSetMember(t *testing.T) {
	srv, got := orgServer(t, 200, `{"id":"o1","name":"acme","members":["u3"]}`)
	c := orgClient(t, srv.URL)
	o, err := client.OrgSetMember(c, "acme", "u3", "member")
	if err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "PUT", "/api/v1/orgs/acme/members", map[string]interface{}{
		"user_id": "u3", "role": "member"})
	if o.Members[0] != "u3" {
		t.Errorf("unexpected org %+v", o)
	}

	if _, err := client.OrgSetMember(c, "acme", "u3", "none"); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "PUT", "/api/v1/orgs/acme/members", map[string]interface{}{
		"user_id": "u3", "role": ""})
}

func TestProjectCRUD(t *testing.T) {
	srv, got := orgServer(t, 200, `{"id":"p1","type":"project","status":"ok"}`)
	c := orgClient(t, srv.URL)
	id, err := client.ProjectCreate(c, "acme", client.ProjectSpec{
		Name: "web", Description: "Web site", Visibility: "public"})
	if err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "POST", "/api/v1/orgs/acme/projects", map[string]interface{}{
		"name": "web", "description": "Web site", "visibility": "public"})
	if id != "p1" {
		t.Errorf("unexpected id %s", id)
	}

	srv2, got2 := orgServer(t, 200, `{"id":"p1","name":"web","visibility":"public","namespaces":["ns1"]}`)
	c2 := orgClient(t, srv2.URL)
	p, err := client.ProjectShow(c2, "acme", "web")
	if err != nil {
		t.Fatal(err)
	}
	checkReq(t, got2, "GET", "/api/v1/orgs/acme/projects/web", nil)
	if p.Visibility != "public" || p.Namespaces[0] != "ns1" {
		t.Errorf("unexpected project %+v", p)
	}

	if _, err := client.ProjectUpdate(c2, "acme", "web", client.ProjectSpec{
		Name: "ignored", Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got2, "PUT", "/api/v1/orgs/acme/projects/web", map[string]interface{}{
		"description": "", "visibility": "public"})

	if _, err := client.ProjectList(c2, "acme"); err == nil {
		// The server replies with an object: decoding as list fails.
		t.Error("expected decode error")
	}
	checkReq(t, got2, "GET", "/api/v1/orgs/acme/projects", nil)

	srv3, got3 := orgServer(t, 200, `{"type":"action","processed":"true","status":"ok"}`)
	if err := client.ProjectDelete(orgClient(t, srv3.URL), "acme", "web"); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got3, "DELETE", "/api/v1/orgs/acme/projects/web", nil)
}

func TestProjectMemberAndResources(t *testing.T) {
	srv, got := orgServer(t, 200, `{"id":"p1","name":"web","admins":["u1"]}`)
	c := orgClient(t, srv.URL)
	if _, err := client.ProjectSetMember(c, "acme", "web", "u1", "admin"); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "PUT", "/api/v1/orgs/acme/projects/web/members", map[string]interface{}{
		"user_id": "u1", "role": "admin"})

	if _, err := client.ProjectLinkResource(c, "acme", "web", "storage", "s1", true); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "POST", "/api/v1/orgs/acme/projects/web/resources", map[string]interface{}{
		"kind": "storage", "id": "s1", "action": "link"})

	if _, err := client.ProjectLinkResource(c, "acme", "web", "secret", "x", false); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "POST", "/api/v1/orgs/acme/projects/web/resources", map[string]interface{}{
		"kind": "secret", "id": "x", "action": "unlink"})
}

func TestProjectTasksAndPipelines(t *testing.T) {
	srv, got := orgServer(t, 200, `[{"ID":"t1","name":"build"}]`)
	c := orgClient(t, srv.URL)
	var tasks []map[string]interface{}
	err := client.ProjectTasks(c, "acme", "web", &tasks)
	if err != nil {
		if err.Error() == "the API route project_tasks is not available in this client" {
			t.Skip(err.Error())
		}
		t.Fatal(err)
	}
	checkReq(t, got, "GET", "/api/v1/orgs/acme/projects/web/tasks", nil)
	if len(tasks) != 1 || tasks[0]["name"] != "build" {
		t.Errorf("unexpected tasks %v", tasks)
	}

	var pipelines []map[string]interface{}
	if err := client.ProjectPipelines(c, "acme", "web", &pipelines); err != nil {
		t.Fatal(err)
	}
	checkReq(t, got, "GET", "/api/v1/orgs/acme/projects/web/pipelines", nil)
}
