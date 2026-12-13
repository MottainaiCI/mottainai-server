/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package launcher defines the launchers: the inventory of the
// definitions of tasks and pipelines of the projects, exposed by name in
// the organization. A launcher contains the definition of a task or of a
// pipeline (type) and it's never started automatically (creation,
// server start): the authorized users start it with the run command.
// Every run creates the task/pipeline with the identity of the user that
// defined the launcher (owner), so the users that run it get the
// permissions of the owner on the resources (namespaces, storages,
// secrets) used by the task without having them.
//
// The key of a launcher is the organization (field organization_id) and
// the name (any string, max 512 characters): an unique index of the
// database guarantees it.
//
// The access is an ACL like the ones of namespaces, storages and
// secrets (visibility and entries user/org/project) with the meaning:
// read shows the launcher, write runs it, admin changes and removes it.
// The owner, the managers of the organization and the admins of the
// project are admin.
package launcher

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

const (
	// Collections
	Coll     = "Launchers"
	RunsColl = "LauncherRuns"

	// Types of the launchers.
	TypeTask     = "task"
	TypePipeline = "pipeline"

	// MaxNameLength is the max length (characters) of a name.
	MaxNameLength = 512

	// Environment variables injected in the tasks.
	EnvLauncher = "MOTTAINAI_LAUNCHER"
	EnvRunBy    = "MOTTAINAI_LAUNCHER_USER"
	EnvRunID    = "MOTTAINAI_LAUNCHER_RUN"
)

// Launcher is the definition of a task or of a pipeline of a project.
type Launcher struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	OrgID       string `json:"organization_id"`
	ProjectID   string `json:"project_id"`
	// Owner is the user that defined the launcher: the tasks run with
	// his identity.
	Owner string `json:"owner_id"`

	// Type is task or pipeline: the definition is in Task or Pipeline.
	Type     string          `json:"type"`
	Task     *tasks.Task     `json:"task,omitempty"`
	Pipeline *tasks.Pipeline `json:"pipeline,omitempty"`

	// Access: private (only the entries) or internal (the members of the
	// organization see it). read: show, write: run, admin: manage.
	Visibility string      `json:"visibility"`
	Entries    []acl.Entry `json:"entries"`

	Disabled bool `json:"disabled,omitempty"`

	CreatedTime string `json:"created_time"`
	UpdatedTime string `json:"updated_time,omitempty"`
	UpdatedBy   string `json:"updated_by,omitempty"`
}

// ACL returns the ACL of the launcher used by the evaluator.
func (l *Launcher) ACL() *acl.ResourceACL {
	return &acl.ResourceACL{OrgID: l.OrgID, Visibility: l.Visibility, Entries: l.Entries}
}

// Run is an execution of a launcher.
type Run struct {
	ID         string `json:"id"`
	LauncherID string `json:"launcher_id"`
	Launcher   string `json:"launcher"`
	OrgID      string `json:"organization_id"`
	ProjectID  string `json:"project_id"`
	By         string `json:"by"`
	ByName     string `json:"by_name,omitempty"`
	Owner      string `json:"owner_id"`
	Type       string `json:"type"`
	// Task or pipeline created by the run.
	TaskID     string `json:"task_id,omitempty"`
	PipelineID string `json:"pipeline_id,omitempty"`
	Time       string `json:"time"`
	Error      string `json:"error,omitempty"`
}

// ValidateName checks the name: any string of max 512 characters
// without control characters (not empty).
func ValidateName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("the name is mandatory")
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxNameLength {
		return fmt.Errorf("invalid name: max %d characters", MaxNameLength)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("invalid name: control characters aren't allowed")
		}
	}
	return nil
}

// ValidateType checks the type.
func ValidateType(t string) error {
	if t != TypeTask && t != TypePipeline {
		return fmt.Errorf("invalid type %q (task, pipeline)", t)
	}
	return nil
}

// Validate checks the launcher (name, type and definition, access).
func (l *Launcher) Validate() error {
	if err := ValidateName(l.Name); err != nil {
		return err
	}
	if err := ValidateType(l.Type); err != nil {
		return err
	}
	switch {
	case l.Type == TypeTask && (l.Task == nil || l.Pipeline != nil):
		return errors.New("a launcher of type task contains only the task")
	case l.Type == TypePipeline && (l.Pipeline == nil || l.Task != nil):
		return errors.New("a launcher of type pipeline contains only the pipeline")
	}
	if l.Task != nil {
		if err := l.Task.ValidateSecrets(); err != nil {
			return fmt.Errorf("task: %w", err)
		}
	}
	if l.Pipeline != nil {
		if len(l.Pipeline.Tasks) == 0 {
			return errors.New("the pipeline has no tasks")
		}
		if err := l.Pipeline.ValidateDag(); err != nil {
			return fmt.Errorf("pipeline: %w", err)
		}
		for name, t := range l.Pipeline.Tasks {
			if err := t.ValidateSecrets(); err != nil {
				return fmt.Errorf("task %s of the pipeline: %w", name, err)
			}
		}
	}
	switch l.Visibility {
	case "", acl.VisibilityPrivate:
		l.Visibility = acl.VisibilityPrivate
	case acl.VisibilityInternal:
	default:
		return fmt.Errorf("invalid visibility %q (private, internal)", l.Visibility)
	}
	for i := range l.Entries {
		l.Entries[i].Normalize()
		if err := l.Entries[i].Validate(); err != nil {
			return err
		}
		if l.Entries[i].Subject == acl.SubjectAgent {
			return errors.New("the agents can't run the launchers")
		}
	}
	return nil
}

// Environment returns the variables injected in the tasks of a run.
func Environment(name, runID, by string) []string {
	return []string{EnvLauncher + "=" + name, EnvRunID + "=" + runID, EnvRunBy + "=" + by}
}

// withEnv returns the environment of a task with the variables of the
// run (they replace the variables with the same name).
func withEnv(base, env []string) []string {
	override := map[string]bool{}
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		override[k] = true
	}
	ans := []string{}
	for _, e := range base {
		k, _, _ := strings.Cut(e, "=")
		if !override[k] {
			ans = append(ans, e)
		}
	}
	return append(ans, env...)
}

// cleanTask prepares the copy of a task for a new execution.
func cleanTask(t tasks.Task, owner, projectID string, env []string) tasks.Task {
	t.Reset()
	t.ID, t.ArtefactsKey, t.PipelineID = "", "", ""
	t.Result = setting.TASK_RESULT_UNKNOWN
	t.Owner, t.ProjectID = owner, projectID
	t.Environment = withEnv(t.Environment, env)
	return t
}

// Instantiate returns a copy of the definition for a run: owner and
// project of the launcher and the variables of the run.
func (l *Launcher) Instantiate(env []string) (*tasks.Task, *tasks.Pipeline) {
	if l.Type == TypeTask {
		t := cleanTask(*l.Task, l.Owner, l.ProjectID, env)
		return &t, nil
	}
	p := *l.Pipeline
	p.ID = ""
	p.Reset()
	p.Tasks = make(map[string]tasks.Task, len(l.Pipeline.Tasks))
	for k, t := range l.Pipeline.Tasks {
		p.Tasks[k] = cleanTask(t, l.Owner, l.ProjectID, env)
	}
	p.Owner, p.ProjectID = l.Owner, l.ProjectID
	if p.Name == "" {
		p.Name = l.Name
	}
	return nil, &p
}
