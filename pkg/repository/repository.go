/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package repository defines the repositories of the projects: a git
// repository and a branch with the properties that characterize the
// execution of its workflows and services.
//
// A repository has two kinds of workflows:
//   - Workflows: the executions of the native agent (task, pipeline) and
//     of the integrated CI systems (gitlab, argo);
//   - IaC: the infrastructure as code of the repository, executed with
//     opentofu, lxd-compose or ssh-compose.
//
// Every run of a workflow creates a task with the executor of the tool
// (task type) that checks out the repository and the branch. The
// executors register on the repository the events and the reports of
// the actions and the state of the deployed infrastructure (outputs and
// resources of opentofu, projects/groups of lxd-compose, ...).
//
// The key of a repository is the project and the name (unique index).
package repository

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

const (
	// Collections
	Coll        = "Repositories"
	EventsColl  = "RepositoryEvents"
	ReportsColl = "RepositoryReports"

	// Tools of the workflows: the native agent executions...
	ToolTask     = "task"
	ToolPipeline = "pipeline"
	// ...the integrated CI systems...
	ToolGitlab = "gitlab"
	ToolArgo   = "argo"
	// ...and the IaC tools.
	ToolOpenTofu   = "opentofu"
	ToolLxdCompose = "lxd-compose"
	ToolSshCompose = "ssh-compose"

	// Kinds of the workflows.
	KindWorkflow = "workflow"
	KindIaC      = "iac"

	// Types of the events.
	EventQueued    = "queued"
	EventStarted   = "started"
	EventProgress  = "progress"
	EventCompleted = "completed"
	EventFailed    = "failed"

	// Status of the state of a workflow.
	StateRunning = "running"
	StateSuccess = "success"
	StateFailed  = "failed"

	// MaxReportSize is the max size of the content of a report.
	MaxReportSize = 4 << 20
)

// Executor returns the type of the task (executor of the agent) of a
// tool: the native tools use the type of the workflow task.
var executors = map[string]string{
	ToolGitlab:     "gitlab",
	ToolArgo:       "argo",
	ToolOpenTofu:   "opentofu",
	ToolLxdCompose: "lxd-compose",
	ToolSshCompose: "ssh-compose",
}

// Actions of the tools: the first is the default.
var actions = map[string][]string{
	ToolTask:       {"run"},
	ToolPipeline:   {"run"},
	ToolGitlab:     {"pipeline"},
	ToolArgo:       {"submit", "event"},
	ToolOpenTofu:   {"plan", "apply", "destroy", "output"},
	ToolLxdCompose: {"apply", "deploy", "destroy", "validate"},
	ToolSshCompose: {"apply", "validate"},
}

var iacTools = map[string]bool{ToolOpenTofu: true, ToolLxdCompose: true, ToolSshCompose: true}

// TaskType returns the type of the task of the tool (empty for the
// native tools).
func TaskType(tool string) string { return executors[tool] }

// Actions returns the actions of the tool.
func Actions(tool string) []string { return append([]string{}, actions[tool]...) }

// IsIaCTool returns true for the IaC tools.
func IsIaCTool(tool string) bool { return iacTools[tool] }

// Workflow is a workflow (or a service) of the repository.
type Workflow struct {
	Tool        string `json:"tool" yaml:"tool"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	// Directory of the repository with the definitions (e.g. the
	// opentofu module, the lxd-compose environments).
	Directory string `json:"directory,omitempty" yaml:"directory,omitempty"`
	// Service is true for the long running services (e.g. an
	// environment deployed and kept updated).
	Service bool `json:"service,omitempty" yaml:"service,omitempty"`
	// Image of the container of the tool (opentofu, gitlab runner,
	// lxd-compose/ssh-compose), queue of the tasks, remote of the agent
	// (ssh-compose).
	Image  string `json:"image,omitempty" yaml:"image,omitempty"`
	Queue  string `json:"queue,omitempty" yaml:"queue,omitempty"`
	Remote string `json:"remote,omitempty" yaml:"remote,omitempty"`
	// Environment of the tasks ("KEY=VALUE") and secrets.
	Environment []string         `json:"environment,omitempty" yaml:"environment,omitempty"`
	Secrets     tasks.SecretRefs `json:"secrets,omitempty" yaml:"secrets,omitempty"`
	// Properties of the tool, e.g.:
	//   - opentofu: workspace, var_file, vars (comma separated k=v);
	//   - lxd-compose: project, environment, group;
	//   - ssh-compose: project, environment, group;
	//   - gitlab: url, project, ref, runner_token_env, api_token_env;
	//   - argo: url, namespace, template, discriminator, token_env.
	Properties map[string]string `json:"properties,omitempty" yaml:"properties,omitempty"`
	// Task and Pipeline are the definitions of the native tools.
	Task     *tasks.Task     `json:"task,omitempty" yaml:"task,omitempty"`
	Pipeline *tasks.Pipeline `json:"pipeline,omitempty" yaml:"pipeline,omitempty"`
}

// Validate checks the workflow of the kind.
func (w *Workflow) Validate(kind string) error {
	if _, ok := actions[w.Tool]; !ok {
		return fmt.Errorf("invalid tool %q", w.Tool)
	}
	if kind == KindIaC && !IsIaCTool(w.Tool) {
		return fmt.Errorf("the tool %s isn't an IaC tool (opentofu, lxd-compose, ssh-compose)", w.Tool)
	}
	if kind == KindWorkflow && IsIaCTool(w.Tool) {
		return fmt.Errorf("the tool %s is defined in the IaC of the repository", w.Tool)
	}
	switch w.Tool {
	case ToolTask:
		if w.Task == nil || w.Pipeline != nil {
			return errors.New("a workflow of type task contains only the task")
		}
	case ToolPipeline:
		if w.Pipeline == nil || w.Task != nil || len(w.Pipeline.Tasks) == 0 {
			return errors.New("a workflow of type pipeline contains only the pipeline")
		}
		if err := w.Pipeline.ValidateDag(); err != nil {
			return err
		}
	default:
		if w.Task != nil || w.Pipeline != nil {
			return fmt.Errorf("the tool %s doesn't use a task definition", w.Tool)
		}
	}
	if strings.Contains(w.Directory, "..") || strings.HasPrefix(w.Directory, "/") {
		return fmt.Errorf("invalid directory %q", w.Directory)
	}
	for k := range w.Properties {
		if !propertyRegex.MatchString(k) {
			return fmt.Errorf("invalid property %q", k)
		}
	}
	for _, e := range w.Environment {
		if !strings.Contains(e, "=") {
			return fmt.Errorf("invalid environment variable %q (KEY=VALUE)", e)
		}
	}
	if err := tasks.ValidateSecrets(w.Secrets); err != nil {
		return err
	}
	if w.Task != nil {
		if err := w.Task.ValidateSecrets(); err != nil {
			return err
		}
	}
	return nil
}

// HasAction returns true if the action is supported by the tool.
func (w *Workflow) HasAction(a string) bool {
	for _, x := range actions[w.Tool] {
		if x == a {
			return true
		}
	}
	return false
}

// DefaultAction returns the default action of the tool.
func (w *Workflow) DefaultAction() string {
	if l := actions[w.Tool]; len(l) > 0 {
		return l[0]
	}
	return ""
}

// PropertyList returns the properties as "key=value" (sorted).
func (w *Workflow) PropertyList() []string {
	ans := []string{}
	for k, v := range w.Properties {
		ans = append(ans, k+"="+v)
	}
	sort.Strings(ans)
	return ans
}

// Repository is a git repository (and branch) of a project.
type Repository struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	OrgID       string `json:"organization_id"`
	ProjectID   string `json:"project_id"`

	URL    string `json:"url"`
	Branch string `json:"branch"`
	// Secret (name or id) with the credentials of the clone
	// ("auth:<user>:<token>" or a SSH private key): it becomes the
	// privkey of the tasks.
	Secret string `json:"secret,omitempty"`
	// Integration of the organization that provides the repository
	// (<provider>/<id>, e.g. gitea/1234): informative, used by the
	// forge integrations to map the events.
	Integration string `json:"integration,omitempty"`

	// Properties of the repository: inherited by all the workflows (the
	// properties of the workflow have priority).
	Properties map[string]string `json:"properties,omitempty"`

	Workflows map[string]Workflow `json:"workflows,omitempty"`
	IaC       map[string]Workflow `json:"iac,omitempty"`

	// State of the workflows: the last execution and the description of
	// the deployed infrastructure.
	State map[string]*State `json:"state,omitempty"`

	Owner       string `json:"owner_id"`
	CreatedTime string `json:"created_time"`
	UpdatedTime string `json:"updated_time,omitempty"`
	UpdatedBy   string `json:"updated_by,omitempty"`
}

// State is the state of a workflow: the last execution and the
// characteristics of the infrastructure deployed or updated.
type State struct {
	Workflow string `json:"workflow"`
	Kind     string `json:"kind"`
	Tool     string `json:"tool"`
	Action   string `json:"action"`
	Status   string `json:"status"`
	TaskID   string `json:"task_id,omitempty"`
	Commit   string `json:"commit,omitempty"`
	// External id of the execution (gitlab pipeline, argo workflow).
	ExternalID string `json:"external_id,omitempty"`
	// Outputs of the infrastructure (e.g. tofu output -json).
	Outputs map[string]interface{} `json:"outputs,omitempty"`
	// Resources deployed (e.g. the addresses of the opentofu state, the
	// nodes of lxd-compose).
	Resources []Resource `json:"resources,omitempty"`
	// Summary of the changes (e.g. add, change, destroy).
	Summary     map[string]int `json:"summary,omitempty"`
	UpdatedTime string         `json:"updated_time"`
}

// Resource is a resource of the deployed infrastructure.
type Resource struct {
	Address  string `json:"address"`
	Type     string `json:"type,omitempty"`
	Name     string `json:"name,omitempty"`
	Provider string `json:"provider,omitempty"`
	Mode     string `json:"mode,omitempty"`
}

// Event is an event of the actions of the tools on the repository.
type Event struct {
	ID           string                 `json:"id"`
	RepositoryID string                 `json:"repository_id"`
	OrgID        string                 `json:"organization_id"`
	ProjectID    string                 `json:"project_id"`
	Workflow     string                 `json:"workflow"`
	Tool         string                 `json:"tool"`
	Action       string                 `json:"action,omitempty"`
	Type         string                 `json:"type"`
	Message      string                 `json:"message,omitempty"`
	TaskID       string                 `json:"task_id,omitempty"`
	ExternalID   string                 `json:"external_id,omitempty"`
	By           string                 `json:"by,omitempty"`
	Time         string                 `json:"time"`
	Data         map[string]interface{} `json:"data,omitempty"`
}

// Report is the report of an action (e.g. the plan of opentofu, the
// output of lxd-compose apply).
type Report struct {
	ID           string `json:"id"`
	RepositoryID string `json:"repository_id"`
	OrgID        string `json:"organization_id"`
	ProjectID    string `json:"project_id"`
	Workflow     string `json:"workflow"`
	Tool         string `json:"tool"`
	Action       string `json:"action"`
	TaskID       string `json:"task_id,omitempty"`
	// Format of the content: text or json.
	Format  string         `json:"format"`
	Summary map[string]int `json:"summary,omitempty"`
	Content string         `json:"content,omitempty"`
	Time    string         `json:"time"`
}

var (
	nameRegex     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	propertyRegex = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	branchRegex   = regexp.MustCompile(`^[A-Za-z0-9_./-]{1,255}$`)
)

// ValidateName checks the name of a repository or of a workflow.
func ValidateName(name string) error {
	if !nameRegex.MatchString(name) {
		return fmt.Errorf("invalid name %q (letters, digits, '_', '.', '-', max 128)", name)
	}
	return nil
}

// ValidateURL checks the URL of the repository: http(s), ssh, git or
// scp-like syntax.
func ValidateURL(u string) error {
	switch {
	case u == "":
		return errors.New("the url is mandatory")
	case strings.HasPrefix(u, "-"), strings.ContainsAny(u, " \t\n\r"):
		return fmt.Errorf("invalid url %q", u)
	case strings.HasPrefix(u, "https://"), strings.HasPrefix(u, "http://"),
		strings.HasPrefix(u, "ssh://"), strings.HasPrefix(u, "git://"):
		return nil
	case strings.Contains(u, "@") && strings.Contains(u, ":"):
		return nil
	}
	return fmt.Errorf("invalid url %q (http(s), ssh, git)", u)
}

// Validate checks the repository.
func (r *Repository) Validate() error {
	if err := ValidateName(r.Name); err != nil {
		return err
	}
	if err := ValidateURL(r.URL); err != nil {
		return err
	}
	if r.Branch == "" {
		r.Branch = "main"
	}
	if !branchRegex.MatchString(r.Branch) || strings.Contains(r.Branch, "..") || strings.HasPrefix(r.Branch, "-") {
		return fmt.Errorf("invalid branch %q", r.Branch)
	}
	for k := range r.Properties {
		if !propertyRegex.MatchString(k) {
			return fmt.Errorf("invalid property %q", k)
		}
	}
	for name, w := range r.Workflows {
		if err := ValidateName(name); err != nil {
			return fmt.Errorf("workflow: %w", err)
		}
		if err := w.Validate(KindWorkflow); err != nil {
			return fmt.Errorf("workflow %s: %w", name, err)
		}
	}
	for name, w := range r.IaC {
		if err := ValidateName(name); err != nil {
			return fmt.Errorf("iac: %w", err)
		}
		if _, dup := r.Workflows[name]; dup {
			return fmt.Errorf("the name %s is used by a workflow and by an IaC workflow", name)
		}
		if err := w.Validate(KindIaC); err != nil {
			return fmt.Errorf("iac %s: %w", name, err)
		}
	}
	return nil
}

// Lookup returns the workflow (of the workflows or of the IaC) and its
// kind.
func (r *Repository) Lookup(name string) (*Workflow, string, bool) {
	if w, ok := r.Workflows[name]; ok {
		return &w, KindWorkflow, true
	}
	if w, ok := r.IaC[name]; ok {
		return &w, KindIaC, true
	}
	return nil, "", false
}

// MergedProperties returns the properties of the repository with the
// properties of the workflow.
func (r *Repository) MergedProperties(w *Workflow) map[string]string {
	ans := map[string]string{}
	for k, v := range r.Properties {
		ans[k] = v
	}
	for k, v := range w.Properties {
		ans[k] = v
	}
	return ans
}
