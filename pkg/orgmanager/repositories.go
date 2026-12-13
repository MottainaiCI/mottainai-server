/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/uuid"

	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// Environment variables injected in the tasks of the repositories.
const (
	EnvRepository = "MOTTAINAI_REPOSITORY"
	EnvWorkflow   = "MOTTAINAI_WORKFLOW"
	EnvAction     = "MOTTAINAI_ACTION"
	EnvBranch     = "MOTTAINAI_BRANCH"
)

// EnsureRepositoryCollections creates the collections of the
// repositories (called by EnsureCollections).
func (m *Manager) EnsureRepositoryCollections() error {
	colls := map[string][][]string{
		repository.Coll:        {{"organization_id"}, {"project_id"}},
		repository.EventsColl:  {{"repository_id"}, {"organization_id"}, {"task_id"}, {"time"}},
		repository.ReportsColl: {{"repository_id"}, {"task_id"}, {"time"}},
	}
	for coll, idx := range colls {
		if err := m.Driver.EnsureCollection(coll, idx); err != nil {
			return err
		}
	}
	if u, ok := m.Driver.(dbcommon.UniqueIndexer); ok {
		return u.EnsureUniqueIndex(repository.Coll, []string{"project_id", "name"})
	}
	return nil
}

// RepositorySpec creates or updates a repository (on update the nil
// fields aren't changed).
type RepositorySpec struct {
	Name        string                         `json:"name"`
	Description *string                        `json:"description,omitempty"`
	URL         string                         `json:"url,omitempty"`
	Branch      string                         `json:"branch,omitempty"`
	Secret      *string                        `json:"secret,omitempty"`
	Integration *string                        `json:"integration,omitempty"`
	Properties  map[string]string              `json:"properties,omitempty"`
	Workflows   map[string]repository.Workflow `json:"workflows,omitempty"`
	IaC         map[string]repository.Workflow `json:"iac,omitempty"`
}

// RepositoryView is a repository returned by the API.
type RepositoryView struct {
	repository.Repository
	Organization string `json:"organization"`
	Project      string `json:"project"`
	// Permission of the actor on the project: read, write (run) or
	// admin (change).
	Permission string `json:"permission"`
}

func (m *Manager) repositoryView(org *organization.Organization, p *project.Project, r *repository.Repository, a Actor) RepositoryView {
	return RepositoryView{Repository: *r, Organization: org.Name, Project: p.Name,
		Permission: m.ProjectPermission(a, p).String()}
}

func (m *Manager) loadRepository(p *project.Project, name string) (*repository.Repository, error) {
	l, err := dbstore.Find[repository.Repository](m.Driver, repository.Coll,
		dbcommon.Filter{"project_id": p.ID, "name": name}, "")
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, wrap(ErrNotFound, "repository %s", name)
	}
	return &l[0], nil
}

// repositoryFor resolves the project with the permission and loads the
// repository.
func (m *Manager) repositoryFor(a Actor, orgName, projectName, name string, need project.Permission) (*organization.Organization, *project.Project, *repository.Repository, error) {
	org, p, err := m.resolve(a, orgName, projectName, need)
	if err != nil {
		return nil, nil, nil, err
	}
	r, err := m.loadRepository(p, name)
	if err != nil {
		return nil, nil, nil, err
	}
	return org, p, r, nil
}

// ListRepositories returns a page of the repositories of the project
// (readers of the project).
func (m *Manager) ListRepositories(a Actor, orgName, projectName string, opts ListOptions) (*PageResult[RepositoryView], error) {
	org, p, err := m.resolve(a, orgName, projectName, project.PermRead)
	if err != nil {
		return nil, err
	}
	q := opts.query()
	q.Filter = dbcommon.Filter{"project_id": p.ID}
	q.SearchFields = []string{"name", "url", "description"}
	page, err := dbcommon.FindPage(m.Driver, repository.Coll, q)
	if err != nil {
		return nil, err
	}
	ans := []RepositoryView{}
	for _, d := range page.Items {
		doc, _ := d.Content.(map[string]interface{})
		r, err := dbstore.FromDoc[repository.Repository](d.Id, doc)
		if err != nil {
			return nil, err
		}
		ans = append(ans, m.repositoryView(org, p, r, a))
	}
	return pageOf(ans, page.Total, q), nil
}

// ShowRepository returns a repository (readers of the project).
func (m *Manager) ShowRepository(a Actor, orgName, projectName, name string) (*RepositoryView, error) {
	org, p, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermRead)
	if err != nil {
		return nil, err
	}
	v := m.repositoryView(org, p, r, a)
	return &v, nil
}

func applyRepositorySpec(r *repository.Repository, spec RepositorySpec) error {
	if spec.Description != nil {
		r.Description = *spec.Description
	}
	if spec.URL != "" {
		r.URL = spec.URL
	}
	if spec.Branch != "" {
		r.Branch = spec.Branch
	}
	if spec.Secret != nil {
		if tasks.LooksLikeCredentials(*spec.Secret) {
			return wrap(ErrInvalid, "secret must be the name of a secret, not the credentials")
		}
		r.Secret = *spec.Secret
	}
	if spec.Integration != nil {
		r.Integration = *spec.Integration
	}
	if spec.Properties != nil {
		r.Properties = spec.Properties
	}
	if spec.Workflows != nil {
		r.Workflows = spec.Workflows
	}
	if spec.IaC != nil {
		r.IaC = spec.IaC
	}
	if err := r.Validate(); err != nil {
		return wrap(ErrInvalid, "%s", err.Error())
	}
	return nil
}

// CreateRepository adds a repository to the project (admins of the
// project).
func (m *Manager) CreateRepository(a Actor, orgName, projectName string, spec RepositorySpec) (*RepositoryView, error) {
	org, p, err := m.resolve(a, orgName, projectName, project.PermAdmin)
	if err != nil {
		return nil, err
	}
	if _, err := m.loadRepository(p, spec.Name); err == nil {
		return nil, wrap(ErrConflict, "repository %s", spec.Name)
	}
	id, err := uuid.NewV4()
	if err != nil {
		return nil, err
	}
	r := &repository.Repository{ID: id.String(), Name: spec.Name, OrgID: org.ID, ProjectID: p.ID,
		Owner: a.ID, CreatedTime: now()}
	if err := applyRepositorySpec(r, spec); err != nil {
		return nil, err
	}
	if err := dbstore.Insert(m.Driver, repository.Coll, r.ID, r); err != nil {
		if errors.Is(err, dbcommon.ErrDuplicate) {
			return nil, wrap(ErrConflict, "repository %s", spec.Name)
		}
		return nil, err
	}
	v := m.repositoryView(org, p, r, a)
	return &v, nil
}

// UpdateRepository changes a repository (admins of the project). The
// state of the workflows is kept.
func (m *Manager) UpdateRepository(a Actor, orgName, projectName, name string, spec RepositorySpec) (*RepositoryView, error) {
	org, p, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermAdmin)
	if err != nil {
		return nil, err
	}
	if spec.Name != "" && spec.Name != r.Name {
		return nil, wrap(ErrInvalid, "the name of a repository can't be changed")
	}
	if err := applyRepositorySpec(r, spec); err != nil {
		return nil, err
	}
	r.UpdatedTime, r.UpdatedBy = now(), a.ID
	if err := dbstore.Put(m.Driver, repository.Coll, r.ID, r); err != nil {
		return nil, err
	}
	v := m.repositoryView(org, p, r, a)
	return &v, nil
}

// DeleteRepository removes a repository with its events and reports
// (admins of the project).
func (m *Manager) DeleteRepository(a Actor, orgName, projectName, name string) error {
	_, _, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermAdmin)
	if err != nil {
		return err
	}
	for _, coll := range []string{repository.EventsColl, repository.ReportsColl} {
		docs, err := m.Driver.FindDocuments(coll, dbcommon.Filter{"repository_id": r.ID}, "")
		if err != nil {
			return err
		}
		for _, d := range docs {
			if err := m.Driver.DeleteDocument(coll, d.Id); err != nil {
				return err
			}
		}
	}
	return m.Driver.DeleteDocument(repository.Coll, r.ID)
}

// RepositoryRunSpec is the request of execution of a workflow.
type RepositoryRunSpec struct {
	Workflow string `json:"workflow"`
	// Action of the tool (default: the first action of the tool, e.g.
	// plan for opentofu).
	Action string `json:"action,omitempty"`
	// Commit to check out (default: the head of the branch).
	Commit string `json:"commit,omitempty"`
	// Additional environment variables ("KEY=VALUE").
	Environment []string `json:"environment,omitempty"`
}

// PreparedRepositoryRun is a run ready to be executed: the task (or the
// pipeline) of the workflow with the identity of the actor.
type PreparedRepositoryRun struct {
	Repository *repository.Repository
	Workflow   string
	Kind       string
	Tool       string
	Action     string
	Actor      Actor
	Task       *tasks.Task
	Pipeline   *tasks.Pipeline
}

// repositoryTask completes a task of a run of the repository.
func repositoryTask(t tasks.Task, r *repository.Repository, w *repository.Workflow, name, action string, a Actor, spec RepositoryRunSpec) tasks.Task {
	t.Reset()
	t.ID, t.ArtefactsKey, t.PipelineID = "", "", ""
	t.Result = setting.TASK_RESULT_UNKNOWN
	t.Owner, t.ProjectID = a.ID, r.ProjectID
	if t.Source == "" {
		t.Source, t.Branch, t.PrivKey = r.URL, r.Branch, r.Secret
	}
	if spec.Commit != "" {
		t.Commit = spec.Commit
	}
	if t.Queue == "" {
		t.Queue = w.Queue
	}
	if t.Remote == "" {
		t.Remote = w.Remote
	}
	t.RepositoryID, t.Workflow, t.Action = r.ID, name, action
	props := r.MergedProperties(w)
	t.Properties = (&repository.Workflow{Properties: props}).PropertyList()
	env := append([]string{}, w.Environment...)
	env = append(env, spec.Environment...)
	env = append(env, EnvRepository+"="+r.Name, EnvWorkflow+"="+name, EnvAction+"="+action, EnvBranch+"="+r.Branch)
	t.Environment = append(append([]string{}, t.Environment...), env...)
	t.Secrets = append(append(tasks.SecretRefs{}, t.Secrets...), w.Secrets...)
	return t
}

// PrepareRepositoryRun checks that the actor can run the workflows of
// the project (write permission) and returns the task (or the pipeline)
// of the workflow: the task runs with the identity of the actor.
func (m *Manager) PrepareRepositoryRun(a Actor, orgName, projectName, name string, spec RepositoryRunSpec) (*PreparedRepositoryRun, error) {
	_, p, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermWrite)
	if err != nil {
		return nil, err
	}
	if err := m.canCreateTasks(a, p); err != nil {
		return nil, err
	}
	w, kind, ok := r.Lookup(spec.Workflow)
	if !ok {
		return nil, wrap(ErrNotFound, "workflow %s of the repository %s", spec.Workflow, r.Name)
	}
	action := spec.Action
	if action == "" {
		action = w.DefaultAction()
	}
	if !w.HasAction(action) {
		return nil, wrap(ErrInvalid, "invalid action %s for the tool %s (%v)", action, w.Tool, repository.Actions(w.Tool))
	}
	if spec.Commit != "" && !commitRegex.MatchString(spec.Commit) {
		return nil, wrap(ErrInvalid, "invalid commit %s", spec.Commit)
	}
	for _, e := range spec.Environment {
		if len(e) == 0 || e[0] == '=' || !containsEq(e) {
			return nil, wrap(ErrInvalid, "invalid environment variable %q", e)
		}
	}
	run := &PreparedRepositoryRun{Repository: r, Workflow: spec.Workflow, Kind: kind, Tool: w.Tool,
		Action: action, Actor: a}
	switch w.Tool {
	case repository.ToolTask:
		t := repositoryTask(*w.Task, r, w, spec.Workflow, action, a, spec)
		run.Task = &t
	case repository.ToolPipeline:
		pl := *w.Pipeline
		pl.ID = ""
		pl.Reset()
		pl.Tasks = make(map[string]tasks.Task, len(w.Pipeline.Tasks))
		for k, t := range w.Pipeline.Tasks {
			pl.Tasks[k] = repositoryTask(t, r, w, spec.Workflow, action, a, spec)
		}
		pl.Owner, pl.ProjectID = a.ID, r.ProjectID
		if pl.Name == "" {
			pl.Name = r.Name + "/" + spec.Workflow
		}
		run.Pipeline = &pl
	default:
		t := repositoryTask(tasks.Task{
			Name:      r.Name + "/" + spec.Workflow + ":" + action,
			Type:      repository.TaskType(w.Tool),
			Image:     w.Image,
			Directory: w.Directory,
		}, r, w, spec.Workflow, action, a, spec)
		run.Task = &t
	}
	return run, nil
}

// StartRepositoryRun records the start of a run (event queued, state
// running and audit) after the creation of the task/pipeline.
func (m *Manager) StartRepositoryRun(run *PreparedRepositoryRun, taskID, pipelineID string, runErr error) {
	r := run.Repository
	ev := &repository.Event{Workflow: run.Workflow, Tool: run.Tool, Action: run.Action,
		Type: repository.EventQueued, TaskID: taskID, By: run.Actor.ID}
	if pipelineID != "" {
		ev.Data = map[string]interface{}{"pipeline_id": pipelineID}
	}
	status := repository.StateRunning
	if runErr != nil {
		ev.Type, ev.Message, status = repository.EventFailed, runErr.Error(), repository.StateFailed
	}
	_ = m.RecordRepositoryEvent(r, ev)
	st := &repository.State{Workflow: run.Workflow, Kind: run.Kind, Tool: run.Tool, Action: run.Action,
		Status: status, TaskID: taskID}
	if prev := r.State[run.Workflow]; prev != nil {
		// Keep the description of the infrastructure until the
		// executor updates it.
		st.Outputs, st.Resources, st.Summary = prev.Outputs, prev.Resources, prev.Summary
	}
	_ = m.SetRepositoryState(r, st)
	details := map[string]string{"workflow": run.Workflow, "action": run.Action, "tool": run.Tool}
	if pipelineID != "" {
		details["pipeline"] = pipelineID
	}
	if runErr != nil {
		details["error"] = runErr.Error()
	}
	m.audit(&audit.Event{Source: audit.SourceAPI, Action: audit.ActionRepositoryRun, UserID: run.Actor.ID,
		OrgID: r.OrgID, ProjectID: r.ProjectID, Resource: "repositories", ResourceID: r.Name,
		TaskID: taskID, Details: details})
}

// GetRepositoryByID returns a repository (internal: agents).
func (m *Manager) GetRepositoryByID(id string) (*repository.Repository, error) {
	r, err := dbstore.Get[repository.Repository](m.Driver, repository.Coll, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, wrap(ErrNotFound, "repository %s", id)
	}
	return r, nil
}

// RecordRepositoryEvent stores an event of the repository (id, time,
// organization and project are set by the server).
func (m *Manager) RecordRepositoryEvent(r *repository.Repository, ev *repository.Event) error {
	id, err := uuid.NewV4()
	if err != nil {
		return err
	}
	ev.ID, ev.RepositoryID, ev.OrgID, ev.ProjectID = id.String(), r.ID, r.OrgID, r.ProjectID
	ev.Time = time.Now().UTC().Format(time.RFC3339Nano)
	if ev.Type == "" {
		ev.Type = repository.EventProgress
	}
	return dbstore.Put(m.Driver, repository.EventsColl, ev.ID, ev)
}

// AddRepositoryReport stores the report of an action.
func (m *Manager) AddRepositoryReport(r *repository.Repository, rep *repository.Report) error {
	if len(rep.Content) > repository.MaxReportSize {
		return wrap(ErrInvalid, "report too big (max %d bytes)", repository.MaxReportSize)
	}
	id, err := uuid.NewV4()
	if err != nil {
		return err
	}
	rep.ID, rep.RepositoryID, rep.OrgID, rep.ProjectID = id.String(), r.ID, r.OrgID, r.ProjectID
	rep.Time = time.Now().UTC().Format(time.RFC3339Nano)
	if rep.Format == "" {
		rep.Format = "text"
	}
	return dbstore.Put(m.Driver, repository.ReportsColl, rep.ID, rep)
}

// SetRepositoryState updates the state of a workflow of the repository
// (reloaded to avoid to lose the concurrent updates of the other
// workflows).
func (m *Manager) SetRepositoryState(r *repository.Repository, st *repository.State) error {
	cur, err := m.GetRepositoryByID(r.ID)
	if err != nil {
		return err
	}
	if cur.State == nil {
		cur.State = map[string]*repository.State{}
	}
	st.UpdatedTime = now()
	cur.State[st.Workflow] = st
	r.State = cur.State
	return dbstore.Put(m.Driver, repository.Coll, cur.ID, cur)
}

// RepositoryQuery is the filter of the events and of the reports.
type RepositoryQuery struct {
	Workflow string
	TaskID   string
	Type     string
	Page     int
	PageSize int
}

func (q RepositoryQuery) pageQuery(repoID string) dbcommon.PageQuery {
	pq := dbcommon.NewPageQuery(q.Page, q.PageSize)
	pq.Filter = dbcommon.Filter{"repository_id": repoID}
	if q.Workflow != "" {
		pq.Filter["workflow"] = q.Workflow
	}
	if q.TaskID != "" {
		pq.Filter["task_id"] = q.TaskID
	}
	if q.Type != "" {
		pq.Filter["type"] = q.Type
	}
	pq.Sort, pq.Desc = "time", true
	return pq
}

func findPageAs[T any](s dbcommon.DocumentStore, coll string, q dbcommon.PageQuery) (*PageResult[T], error) {
	page, err := dbcommon.FindPage(s, coll, q)
	if err != nil {
		return nil, err
	}
	ans := make([]T, 0, len(page.Items))
	for _, d := range page.Items {
		doc, _ := d.Content.(map[string]interface{})
		e, err := dbstore.FromDoc[T](d.Id, doc)
		if err != nil {
			return nil, err
		}
		ans = append(ans, *e)
	}
	return pageOf(ans, page.Total, q), nil
}

// ListRepositoryEvents returns a page of the events (newest first).
func (m *Manager) ListRepositoryEvents(a Actor, orgName, projectName, name string, q RepositoryQuery) (*PageResult[repository.Event], error) {
	_, _, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermRead)
	if err != nil {
		return nil, err
	}
	return findPageAs[repository.Event](m.Driver, repository.EventsColl, q.pageQuery(r.ID))
}

// ListRepositoryReports returns a page of the reports (newest first)
// without the content.
func (m *Manager) ListRepositoryReports(a Actor, orgName, projectName, name string, q RepositoryQuery) (*PageResult[repository.Report], error) {
	_, _, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermRead)
	if err != nil {
		return nil, err
	}
	pq := q.pageQuery(r.ID)
	delete(pq.Filter, "type")
	ans, err := findPageAs[repository.Report](m.Driver, repository.ReportsColl, pq)
	if err != nil {
		return nil, err
	}
	for i := range ans.Items {
		ans.Items[i].Content = ""
	}
	return ans, nil
}

// ShowRepositoryReport returns a report with its content.
func (m *Manager) ShowRepositoryReport(a Actor, orgName, projectName, name, id string) (*repository.Report, error) {
	_, _, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermRead)
	if err != nil {
		return nil, err
	}
	rep, err := dbstore.Get[repository.Report](m.Driver, repository.ReportsColl, id)
	if err != nil {
		return nil, err
	}
	if rep == nil || rep.RepositoryID != r.ID {
		return nil, wrap(ErrNotFound, "report %s", id)
	}
	return rep, nil
}

// RepositoryStates returns the state of the workflows (sorted by name).
func (m *Manager) RepositoryStates(a Actor, orgName, projectName, name string) ([]repository.State, error) {
	_, _, r, err := m.repositoryFor(a, orgName, projectName, name, project.PermRead)
	if err != nil {
		return nil, err
	}
	ans := []repository.State{}
	for _, s := range r.State {
		if s != nil {
			ans = append(ans, *s)
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Workflow < ans[j].Workflow })
	return ans, nil
}

// TaskRepository returns the repository of a task executed by an agent:
// the task must be a run of the repository (repository_id).
func (m *Manager) TaskRepository(t *tasks.Task, repoID string) (*repository.Repository, error) {
	if t == nil || t.RepositoryID == "" || t.RepositoryID != repoID {
		return nil, ErrForbidden
	}
	r, err := m.GetRepositoryByID(repoID)
	if err != nil {
		return nil, err
	}
	if r.ProjectID != t.ProjectID {
		return nil, ErrForbidden
	}
	return r, nil
}

var commitRegex = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

func containsEq(s string) bool { return strings.Contains(s, "=") }
