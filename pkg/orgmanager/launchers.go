/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package orgmanager

import (
	"errors"
	"sort"
	"time"

	"github.com/gofrs/uuid"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	launcher "github.com/MottainaiCI/mottainai-server/pkg/launcher"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

// LauncherSpec creates or updates a launcher (on update the empty/nil
// fields aren't changed). The project is a name of the organization (or
// an id); the definition is the task or the pipeline of the type.
type LauncherSpec struct {
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Project     string          `json:"project,omitempty"`
	Type        string          `json:"type,omitempty"`
	Task        *tasks.Task     `json:"task,omitempty"`
	Pipeline    *tasks.Pipeline `json:"pipeline,omitempty"`
	Visibility  string          `json:"visibility,omitempty"`
	Entries     *[]acl.Entry    `json:"entries,omitempty"`
	Disabled    *bool           `json:"disabled,omitempty"`
	// Owner transfers the launcher to another member of the
	// organization (user id or name): only the owner can do it.
	Owner string `json:"owner,omitempty"`
}

// LauncherView is a launcher returned by the API with the permission of
// the actor.
type LauncherView struct {
	launcher.Launcher
	Organization string `json:"organization"`
	Project      string `json:"project"`
	OwnerName    string `json:"owner,omitempty"`
	// Permission of the actor: read, write (run) or admin.
	Permission string        `json:"permission"`
	LastRun    *launcher.Run `json:"last_run,omitempty"`
}

// launcherPerm returns the permission of the actor on the launcher:
// admin for superadmins, owner, managers of the organization and admins
// of the project; otherwise the ACL of the launcher.
func (m *Manager) launcherPerm(a Actor, l *launcher.Launcher) acl.Perm {
	if !a.InScope(l.OrgID, l.ProjectID) {
		return acl.PermNone
	}
	if a.SysAdmin || (a.ID != "" && a.ID == l.Owner) {
		return acl.PermAdmin
	}
	if p := m.loadProject(l.ProjectID); p != nil && p.IsAdmin(a.ID) {
		return acl.PermAdmin
	}
	return m.evaluator().Evaluate(acl.Subject{UserID: a.ID}, l.ACL())
}

// orgOfActor returns the organization if the actor is a member (or a
// superadmin).
func (m *Manager) orgOfActor(a Actor, orgName string) (*organization.Organization, error) {
	org, err := m.GetOrganization(orgName)
	if err != nil {
		return nil, err
	}
	if !a.InOrg(org.ID) {
		return nil, ErrForbidden
	}
	if !a.SysAdmin && !m.isOrgUser(org, a.ID) {
		return nil, wrap(ErrNotFound, "organization %s", orgName)
	}
	return org, nil
}

// loadLauncher returns the launcher of the key (organization, name).
func (m *Manager) loadLauncher(org *organization.Organization, name string) (*launcher.Launcher, error) {
	l, err := dbstore.Find[launcher.Launcher](m.Driver, launcher.Coll,
		dbcommon.Filter{"organization_id": org.ID, "name": name}, "")
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, wrap(ErrNotFound, "launcher %s", name)
	}
	return &l[0], nil
}

// launcherFor loads the launcher and checks the permission of the actor
// (not found when the actor can't see it).
func (m *Manager) launcherFor(a Actor, orgName, name string, need acl.Perm) (*organization.Organization, *launcher.Launcher, acl.Perm, error) {
	org, err := m.orgOfActor(a, orgName)
	if err != nil {
		return nil, nil, acl.PermNone, err
	}
	l, err := m.loadLauncher(org, name)
	if err != nil {
		return nil, nil, acl.PermNone, err
	}
	p := m.launcherPerm(a, l)
	if p < acl.PermRead {
		return nil, nil, p, wrap(ErrNotFound, "launcher %s", name)
	}
	if p < need {
		return nil, nil, p, ErrForbidden
	}
	return org, l, p, nil
}

func (m *Manager) lastRun(id string) *launcher.Run {
	runs, err := dbstore.Find[launcher.Run](m.Driver, launcher.RunsColl, dbcommon.Filter{"launcher_id": id}, "time")
	if err != nil || len(runs) == 0 {
		return nil
	}
	return &runs[len(runs)-1]
}

func (m *Manager) launcherView(org *organization.Organization, l *launcher.Launcher, p acl.Perm) LauncherView {
	v := LauncherView{Launcher: *l, Organization: org.Name, Permission: p.String(), LastRun: m.lastRun(l.ID)}
	if pr := m.loadProject(l.ProjectID); pr != nil {
		v.Project = pr.Name
	}
	if u, err := m.Driver.GetUser(l.Owner); err == nil {
		v.OwnerName = u.Name
	}
	if p < acl.PermAdmin {
		v.Task, v.Pipeline, v.Entries = nil, nil, nil
	}
	return v
}

// ListLaunchers returns the launchers of the organization visible by
// the actor.
func (m *Manager) ListLaunchers(a Actor, orgName string) ([]LauncherView, error) {
	org, err := m.orgOfActor(a, orgName)
	if err != nil {
		return nil, err
	}
	list, err := dbstore.Find[launcher.Launcher](m.Driver, launcher.Coll, dbcommon.Filter{"organization_id": org.ID}, "")
	if err != nil {
		return nil, err
	}
	ans := []LauncherView{}
	for i := range list {
		if p := m.launcherPerm(a, &list[i]); p >= acl.PermRead {
			ans = append(ans, m.launcherView(org, &list[i], p))
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Name < ans[j].Name })
	return ans, nil
}

// ShowLauncher returns a launcher.
func (m *Manager) ShowLauncher(a Actor, orgName, name string) (*LauncherView, error) {
	org, l, p, err := m.launcherFor(a, orgName, name, acl.PermRead)
	if err != nil {
		return nil, err
	}
	v := m.launcherView(org, l, p)
	if p == acl.PermWrite {
		// Executors can inspect the definition in the launcher detail.
		v.Task, v.Pipeline = l.Task, l.Pipeline
	}
	return &v, nil
}

// launcherProject returns the project (name or id) of the organization.
func (m *Manager) launcherProject(org *organization.Organization, ref string) (*project.Project, error) {
	if p, err := m.Driver.GetProjectByName(org.ID, ref); err == nil && p.ID != "" {
		return &p, nil
	}
	if p := m.loadProject(ref); p != nil && p.OrgID == org.ID {
		return p, nil
	}
	return nil, wrap(ErrInvalid, "project %s not found in the organization %s", ref, org.Name)
}

// canCreateTasks checks that the user can create tasks in the project.
func (m *Manager) canCreateTasks(a Actor, p *project.Project) error {
	if m.ProjectPermission(a, p) < project.PermWrite {
		return wrap(ErrForbidden, "no permission to create tasks in the project %s", p.Name)
	}
	return nil
}

// launcherEntries validates the entries: the subjects must belong to
// the organization of the launcher.
func (m *Manager) launcherEntries(org *organization.Organization, entries []acl.Entry) ([]acl.Entry, error) {
	for i := range entries {
		switch entries[i].Subject {
		case acl.SubjectOrg:
			if entries[i].ID != org.Name && entries[i].ID != org.ID {
				return nil, wrap(ErrInvalid, "only the organization %s could be granted", org.Name)
			}
			entries[i].ID = org.ID
		case acl.SubjectProject:
			if p, err := m.Driver.GetProjectByName(org.ID, entries[i].ID); err == nil && p.ID != "" {
				entries[i].ID = p.ID
			}
		case acl.SubjectAgent:
			return nil, wrap(ErrInvalid, "the agents can't run the launchers")
		}
	}
	return m.validateEntries(org.ID, entries)
}

func (m *Manager) applyLauncherSpec(org *organization.Organization, l *launcher.Launcher, spec LauncherSpec) error {
	if spec.Description != nil {
		l.Description = *spec.Description
	}
	if spec.Type != "" || spec.Task != nil || spec.Pipeline != nil {
		if spec.Type != "" {
			l.Type = spec.Type
		}
		l.Task, l.Pipeline = spec.Task, spec.Pipeline
	}
	if spec.Visibility != "" {
		l.Visibility = spec.Visibility
	}
	if spec.Entries != nil {
		entries, err := m.launcherEntries(org, append([]acl.Entry{}, (*spec.Entries)...))
		if err != nil {
			return err
		}
		l.Entries = entries
	}
	if spec.Disabled != nil {
		l.Disabled = *spec.Disabled
	}
	if l.Entries == nil {
		l.Entries = []acl.Entry{}
	}
	if err := l.Validate(); err != nil {
		return wrap(ErrInvalid, "%s", err.Error())
	}
	return nil
}

// CreateLauncher defines a launcher in a project of the organization:
// the actor must be able to create tasks in the project and becomes the
// owner (the runs use his identity). Nothing is started: the launcher
// runs only with PrepareRun/run.
func (m *Manager) CreateLauncher(a Actor, orgName string, spec LauncherSpec) (*LauncherView, error) {
	org, err := m.orgOfActor(a, orgName)
	if err != nil {
		return nil, err
	}
	if err := launcher.ValidateName(spec.Name); err != nil {
		return nil, wrap(ErrInvalid, "%s", err.Error())
	}
	if spec.Project == "" {
		return nil, wrap(ErrInvalid, "the project is mandatory")
	}
	p, err := m.launcherProject(org, spec.Project)
	if err != nil {
		return nil, err
	}
	if err := m.canCreateTasks(a, p); err != nil {
		return nil, err
	}
	if _, err := m.loadLauncher(org, spec.Name); err == nil {
		return nil, wrap(ErrConflict, "launcher %s", spec.Name)
	}
	id, err := uuid.NewV4()
	if err != nil {
		return nil, err
	}
	l := &launcher.Launcher{ID: id.String(), Name: spec.Name, OrgID: org.ID, ProjectID: p.ID, Owner: a.ID,
		CreatedTime: time.Now().UTC().Format(time.RFC3339)}
	if err := m.applyLauncherSpec(org, l, spec); err != nil {
		return nil, err
	}
	// The unique index (organization_id, name) rejects a concurrent
	// insert with the same name.
	if err := dbstore.Insert(m.Driver, launcher.Coll, l.ID, l); err != nil {
		if errors.Is(err, dbcommon.ErrDuplicate) {
			return nil, wrap(ErrConflict, "launcher %s", spec.Name)
		}
		return nil, err
	}
	v := m.launcherView(org, l, acl.PermAdmin)
	return &v, nil
}

func (m *Manager) ownerActor(l *launcher.Launcher) (Actor, error) {
	u, err := m.Driver.GetUser(l.Owner)
	if err != nil || u.ID == "" {
		return Actor{}, wrap(ErrConflict, "the owner of the launcher %s doesn't exist anymore", l.Name)
	}
	return Actor{ID: u.ID, SysAdmin: u.IsAdmin()}, nil
}

// resolveUser returns the id of the user (id or name).
func (m *Manager) resolveUser(ref string) (string, error) {
	if u, err := m.Driver.GetUser(ref); err == nil && u.ID != "" {
		return u.ID, nil
	}
	if u, err := m.Driver.GetUserByName(ref); err == nil && u.ID != "" {
		return u.ID, nil
	}
	return "", wrap(ErrInvalid, "user %s not found", ref)
}

// UpdateLauncher changes a launcher (admins). The ownership is
// transferred (spec.Owner) only by the owner, to a member of the
// organization: the other admins (managers, project admins) can't
// change the owner of a launcher created by another user. A change of
// the definition, of the project or of the owner requires that the owner
// can create tasks in the project.
func (m *Manager) UpdateLauncher(a Actor, orgName, name string, spec LauncherSpec) (*LauncherView, error) {
	org, l, _, err := m.launcherFor(a, orgName, name, acl.PermAdmin)
	if err != nil {
		return nil, err
	}
	if spec.Name != "" && spec.Name != l.Name {
		return nil, wrap(ErrInvalid, "the name of a launcher can't be changed")
	}
	takeOwnership := false
	previousOwner := l.Owner
	if spec.Owner != "" {
		newOwner, err := m.resolveUser(spec.Owner)
		if err != nil {
			return nil, err
		}
		if newOwner != l.Owner {
			if a.ID == "" || a.ID != l.Owner {
				return nil, wrap(ErrForbidden, "only the owner can transfer the launcher %s", l.Name)
			}
			if !org.IsMember(newOwner) {
				return nil, wrap(ErrInvalid, "the new owner isn't a member of the organization %s", org.Name)
			}
			l.Owner = newOwner
			takeOwnership = true
		}
	}
	if spec.Project != "" {
		p, err := m.launcherProject(org, spec.Project)
		if err != nil {
			return nil, err
		}
		l.ProjectID = p.ID
	}
	if takeOwnership || spec.Project != "" || spec.Type != "" || spec.Task != nil || spec.Pipeline != nil {
		owner, err := m.ownerActor(l)
		if err != nil {
			return nil, err
		}
		p := m.loadProject(l.ProjectID)
		if p == nil {
			return nil, wrap(ErrConflict, "the project of the launcher %s doesn't exist anymore", l.Name)
		}
		if err := m.canCreateTasks(owner, p); err != nil {
			return nil, err
		}
	}
	if err := m.applyLauncherSpec(org, l, spec); err != nil {
		return nil, err
	}
	l.UpdatedTime, l.UpdatedBy = time.Now().UTC().Format(time.RFC3339), a.ID
	if err := dbstore.Put(m.Driver, launcher.Coll, l.ID, l); err != nil {
		return nil, err
	}
	if takeOwnership {
		m.audit(&audit.Event{Source: audit.SourceAPI, Action: audit.ActionLauncherOwner, UserID: a.ID,
			OrgID: l.OrgID, ProjectID: l.ProjectID, Resource: "launchers", ResourceID: l.Name,
			Details: map[string]string{"from": previousOwner, "to": l.Owner}})
	}
	v := m.launcherView(org, l, m.launcherPerm(a, l))
	return &v, nil
}

// DeleteLauncher removes a launcher and its runs (admins).
func (m *Manager) DeleteLauncher(a Actor, orgName, name string) error {
	_, l, _, err := m.launcherFor(a, orgName, name, acl.PermAdmin)
	if err != nil {
		return err
	}
	runs, err := dbstore.Find[launcher.Run](m.Driver, launcher.RunsColl, dbcommon.Filter{"launcher_id": l.ID}, "")
	if err != nil {
		return err
	}
	for _, r := range runs {
		if err := m.Driver.DeleteDocument(launcher.RunsColl, r.ID); err != nil {
			return err
		}
	}
	return m.Driver.DeleteDocument(launcher.Coll, l.ID)
}

// PreparedRun is a run ready to be executed: the copy of the definition
// with the owner, the project and the variables of the run, the actor of
// the owner (resolution of the resources) and the record of the run.
type PreparedRun struct {
	Launcher *launcher.Launcher
	Owner    Actor
	Task     *tasks.Task
	Pipeline *tasks.Pipeline
	Run      *launcher.Run
}

// PrepareRun checks that the actor can run the launcher (write
// permission and member of the organization) and that the owner can
// still create tasks in the project, and returns the copy of the
// definition to create.
func (m *Manager) PrepareRun(a Actor, orgName, name string) (*PreparedRun, error) {
	org, l, _, err := m.launcherFor(a, orgName, name, acl.PermWrite)
	if err != nil {
		return nil, err
	}
	if l.Disabled {
		return nil, wrap(ErrConflict, "the launcher %s is disabled", l.Name)
	}
	if !a.SysAdmin && !m.isOrgUser(org, a.ID) {
		return nil, ErrForbidden
	}
	owner, err := m.ownerActor(l)
	if err != nil {
		return nil, err
	}
	p := m.loadProject(l.ProjectID)
	if p == nil || m.canCreateTasks(owner, p) != nil {
		return nil, wrap(ErrConflict, "the owner of the launcher %s can't create tasks in the project anymore", l.Name)
	}
	id, err := uuid.NewV4()
	if err != nil {
		return nil, err
	}
	by, byName := a.ID, ""
	if u, err := m.Driver.GetUser(a.ID); err == nil && u.ID != "" {
		by, byName = u.ID, u.Name
	}
	run := &launcher.Run{ID: id.String(), LauncherID: l.ID, Launcher: l.Name, OrgID: l.OrgID,
		ProjectID: l.ProjectID, By: by, ByName: byName, Owner: l.Owner, Type: l.Type,
		Time: time.Now().UTC().Format(time.RFC3339Nano)}
	who := byName
	if who == "" {
		who = by
	}
	t, pl := l.Instantiate(launcher.Environment(l.Name, run.ID, who))
	return &PreparedRun{Launcher: l, Owner: owner, Task: t, Pipeline: pl, Run: run}, nil
}

// SaveRun stores the record of a run.
func (m *Manager) SaveRun(r *launcher.Run) error {
	details := map[string]string{"run": r.ID, "owner": r.Owner}
	if r.TaskID != "" {
		details["task"] = r.TaskID
	}
	if r.PipelineID != "" {
		details["pipeline"] = r.PipelineID
	}
	if r.Error != "" {
		details["error"] = r.Error
	}
	m.audit(&audit.Event{Source: audit.SourceAPI, Action: audit.ActionLauncherRun, UserID: r.By,
		OrgID: r.OrgID, ProjectID: r.ProjectID, Resource: "launchers", ResourceID: r.Launcher,
		TaskID: r.TaskID, Details: details})
	return dbstore.Put(m.Driver, launcher.RunsColl, r.ID, r)
}

// ListLauncherRuns returns the runs of a launcher, newest first (max
// limit).
func (m *Manager) ListLauncherRuns(a Actor, orgName, name string, limit int) ([]launcher.Run, error) {
	_, l, _, err := m.launcherFor(a, orgName, name, acl.PermRead)
	if err != nil {
		return nil, err
	}
	runs, err := dbstore.Find[launcher.Run](m.Driver, launcher.RunsColl, dbcommon.Filter{"launcher_id": l.ID}, "time")
	if err != nil {
		return nil, err
	}
	ans := []launcher.Run{}
	for i := len(runs) - 1; i >= 0 && (limit <= 0 || len(ans) < limit); i-- {
		ans = append(ans, runs[i])
	}
	return ans, nil
}
