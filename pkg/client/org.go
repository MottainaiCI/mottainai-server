/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"encoding/json"
	"errors"
	"fmt"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
)

// ProjectSpec is the body of the project create/update requests.
type ProjectSpec struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
}

type orgSpec struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type memberSpec struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"`
}

type resourceSpec struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Action string `json:"action"`
}

type apiError struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

func orgRoute(name string) (schema.Route, error) {
	r := v1.Schema.GetOrganizationRoute(name)
	if r == nil {
		return nil, fmt.Errorf("the API route %s is not available in this client", name)
	}
	return r, nil
}

func orgOpts(org string) map[string]interface{} {
	return map[string]interface{}{":org": org}
}

func projectOpts(org, prj string) map[string]interface{} {
	return map[string]interface{}{":org": org, ":project": prj}
}

// roleValue maps the "none" role to the empty role that removes the user.
func roleValue(role string) string {
	if role == "none" {
		return ""
	}
	return role
}

// orgCall executes the request and decodes the response in target. The
// errors returned by the server as {"status":"ko","error":"..."} (or
// with an HTTP error status) are returned as error.
func orgCall(c HttpClient, route string, opts map[string]interface{}, body interface{}, target interface{}) error {
	r, err := orgRoute(route)
	if err != nil {
		return err
	}
	return routeCall(c, r, opts, body, target)
}

// routeCall executes the API route with the JSON body and decodes the
// response in target. The API errors are returned as errors.
func routeCall(c HttpClient, r schema.Route, opts map[string]interface{}, body interface{}, target interface{}) error {
	req := &schema.Request{Route: r, Options: opts}
	if body != nil {
		b, err := jsonBody(body)
		if err != nil {
			return err
		}
		req.Body = b
	}
	var raw json.RawMessage
	req.Target = &raw
	if err := c.Handle(req); err != nil {
		var e apiError
		if len(req.ResponseRaw) > 0 && json.Unmarshal(req.ResponseRaw, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return err
	}

	if len(raw) > 0 && raw[0] == '{' {
		var e apiError
		if json.Unmarshal(raw, &e) == nil && (e.Status == "ko" || e.Error != "") {
			if e.Error == "" {
				e.Error = "request failed"
			}
			return errors.New(e.Error)
		}
	}
	if req.Response != nil && req.Response.StatusCode >= 400 {
		return fmt.Errorf("%s %s: received status %s", r.GetType(), r.GetPath(), req.Response.Status)
	}
	if target == nil {
		return nil
	}
	return json.Unmarshal(raw, target)
}

// ---------------------------------------------------------------------
// Organizations
// ---------------------------------------------------------------------

// OrgItem is an organization of the paginated list (role of the user:
// manager, member or empty for the entries of the directory).
type OrgItem struct {
	organization.Organization
	Role string `json:"role,omitempty"`
}

// OrgPage is a page of the organizations.
type OrgPage struct {
	Items    []OrgItem `json:"items"`
	Total    int       `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
}

// OrgListPage returns a page of the organizations of the user; with
// directory (community mode) all the organizations of the platform.
func OrgListPage(c HttpClient, p PageOpts, directory bool) (*OrgPage, error) {
	opts := p.apply(map[string]interface{}{})
	if directory {
		opts["all"] = "true"
	}
	ans := &OrgPage{}
	err := orgCall(c, "show_all", opts, nil, ans)
	return ans, err
}

// OrgList returns all the organizations of the user (all the pages).
func OrgList(c HttpClient) ([]organization.Organization, error) {
	list := []organization.Organization{}
	for page := 1; ; page++ {
		p, err := OrgListPage(c, PageOpts{Page: page, PageSize: 500}, false)
		if err != nil {
			return list, err
		}
		for _, o := range p.Items {
			list = append(list, o.Organization)
		}
		if len(p.Items) == 0 || len(list) >= p.Total {
			return list, nil
		}
	}
}

// OrgCreate creates an organization and returns its id.
func OrgCreate(c HttpClient, name, description string) (string, error) {
	var r apiResult
	err := orgCall(c, "create", nil, orgSpec{Name: name, Description: description}, &r)
	return r.ID, err
}

func OrgShow(c HttpClient, org string) (*organization.Organization, error) {
	var o organization.Organization
	err := orgCall(c, "show", orgOpts(org), nil, &o)
	return &o, err
}

func OrgDelete(c HttpClient, org string) error {
	return orgCall(c, "delete", orgOpts(org), nil, nil)
}

// OrgSetMember sets the role (owner, admin, member) of an user. The
// role "" or "none" removes the user from the organization.
func OrgSetMember(c HttpClient, org, uid, role string) (*organization.Organization, error) {
	var o organization.Organization
	err := orgCall(c, "set_member", orgOpts(org),
		memberSpec{UserID: uid, Role: roleValue(role)}, &o)
	return &o, err
}

// ---------------------------------------------------------------------
// Projects
// ---------------------------------------------------------------------

type apiResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func ProjectList(c HttpClient, org string) ([]project.Project, error) {
	list := []project.Project{}
	err := orgCall(c, "project_show_all", orgOpts(org), nil, &list)
	return list, err
}

// ProjectCreate creates a project and returns its id.
func ProjectCreate(c HttpClient, org string, spec ProjectSpec) (string, error) {
	var r apiResult
	err := orgCall(c, "project_create", orgOpts(org), spec, &r)
	return r.ID, err
}

func ProjectShow(c HttpClient, org, prj string) (*project.Project, error) {
	var p project.Project
	err := orgCall(c, "project_show", projectOpts(org, prj), nil, &p)
	return &p, err
}

// ProjectUpdate updates description and visibility of a project. Empty
// fields are left unchanged by the server.
func ProjectUpdate(c HttpClient, org, prj string, spec ProjectSpec) (*project.Project, error) {
	var p project.Project
	spec.Name = ""
	err := orgCall(c, "project_update", projectOpts(org, prj), spec, &p)
	return &p, err
}

func ProjectDelete(c HttpClient, org, prj string) error {
	return orgCall(c, "project_delete", projectOpts(org, prj), nil, nil)
}

// ProjectSetMember sets the project role (admin, member) of an user.
// The role "" or "none" removes the user from the project.
func ProjectSetMember(c HttpClient, org, prj, uid, role string) (*project.Project, error) {
	var p project.Project
	err := orgCall(c, "project_set_member", projectOpts(org, prj),
		memberSpec{UserID: uid, Role: roleValue(role)}, &p)
	return &p, err
}

// ProjectLinkResource links (link=true) or unlinks a resource
// (namespace, storage, secret, webhook) to the project.
func ProjectLinkResource(c HttpClient, org, prj, kind, id string, link bool) (*project.Project, error) {
	action := "unlink"
	if link {
		action = "link"
	}
	var p project.Project
	err := orgCall(c, "project_resource", projectOpts(org, prj),
		resourceSpec{Kind: kind, ID: id, Action: action}, &p)
	return &p, err
}

// ProjectTasks decodes the tasks of the project in target (a pointer to
// a slice of pkg/tasks.Task: pkg/tasks can't be imported here).
func ProjectTasks(c HttpClient, org, prj string, target interface{}) error {
	return orgCall(c, "project_tasks", projectOpts(org, prj), nil, target)
}

// ProjectPipelines decodes the pipelines of the project in target (a
// pointer to a slice of pkg/tasks.Pipeline).
func ProjectPipelines(c HttpClient, org, prj string, target interface{}) error {
	return orgCall(c, "project_pipelines", projectOpts(org, prj), nil, target)
}

// RouteCall executes an API route with the JSON body and decodes the
// response in target (exported for the scheduler and the agent).
func RouteCall(c HttpClient, r schema.Route, opts map[string]interface{}, body interface{}, target interface{}) error {
	return routeCall(c, r, opts, body, target)
}
