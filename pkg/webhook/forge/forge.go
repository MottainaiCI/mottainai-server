/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package forge contains the integration with the supported git forges
// (GitHub, GitLab, Gitea and Forgejo): the parsing of the webhook
// requests and the reporting of the commit statuses.
package forge

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

const (
	GitHub  = "github"
	GitLab  = "gitlab"
	Gitea   = "gitea"
	Forgejo = "forgejo"

	// Kind of events
	EventPush         = "push"
	EventTag          = "tag"
	EventPullRequest  = "pull_request"
	EventMergeRequest = "merge_request"
	EventIssue        = "issue"

	// Max length of the status description accepted by GitHub.
	maxDescriptionLen = 140

	zeroSha = "0000000000000000000000000000000000000000"
)

var (
	// ErrEventIgnored is returned when the event is valid but it must not
	// trigger any task (unsupported event, closed PR, deleted branch, etc.)
	ErrEventIgnored = errors.New("event ignored")
	// ErrInvalidSignature is returned when the signature/token of the
	// request doesn't match the webhook secret.
	ErrInvalidSignature = errors.New("invalid webhook signature")
	// ErrInvalidRequest is returned when the request is malformed.
	ErrInvalidRequest = errors.New("invalid webhook request")
	// ErrUnknownForge is returned for unsupported forge types.
	ErrUnknownForge = errors.New("unknown forge")
)

// State is the forge independent state of a commit status.
type State string

const (
	StatePending State = "pending"
	StateRunning State = "running"
	StateSuccess State = "success"
	// StateFailure is used when the task/pipeline is failed.
	StateFailure State = "failure"
	// StateError is used on internal errors (clone failed, missing task, ...)
	StateError State = "error"
)

// Status is the commit status to report to the forge.
type Status struct {
	State       State
	Description string
	TargetURL   string
}

func NewStatus(state State, descr, targetURL string) *Status {
	return &Status{
		State:       state,
		Description: descr,
		TargetURL:   targetURL,
	}
}

func (s *Status) GetDescription() string {
	if len(s.Description) > maxDescriptionLen {
		return s.Description[0:maxDescriptionLen-3] + "..."
	}
	return s.Description
}

// GitContext contains the forge independent data of a webhook event.
type GitContext struct {
	// Forge type (github, gitlab, gitea, forgejo)
	Forge string
	// Directory where the repository is cloned.
	Dir string
	// Unique id of the event (used by the watcher).
	Uid string
	// Commit sha to build and where the status is reported.
	Commit string
	// Owner/namespace of the repository.
	Owner    string
	UserRepo string
	// Reference to checkout: commit sha for push/tag and the PR/MR number
	// for pull_request/merge_request events.
	Checkout string
	Repo     string
	Ref      string
	// Id of the user that triggers the event.
	User string
	// GitLab project id (used for the commit status).
	ProjectID string
	// Number of the PR/MR (0 for other events).
	PRNumber int64
	// Optional title used to customize the task name.
	Title string

	CloneSSHUrl  string
	CloneHTTPUrl string
	FilterRef    string
	KindEvent    string

	// Environment variables to inject on the tasks.
	Envs []string
}

func (ctx *GitContext) IsPullRequest() bool {
	return ctx.KindEvent == EventPullRequest || ctx.KindEvent == EventMergeRequest
}

// HasCommit returns true if the event is related to a commit
// where the status could be reported.
func (ctx *GitContext) HasCommit() bool {
	return ctx.Commit != "" && ctx.KindEvent != EventIssue
}

func (ctx *GitContext) IsEventFiltered(webHookFilter string) (bool, error) {
	// Filter by ref: If hook contains a filter defined, it has to match
	// the ref of the push, or we discard it
	if len(webHookFilter) > 0 {
		includeRegex, err := regexp.Compile(webHookFilter)
		if err != nil {
			return true, errors.New("Webhook filter invalid")
		}
		if !includeRegex.Match([]byte(ctx.FilterRef)) {
			return true, nil
		}
	}

	return false, nil
}

// ParseOptions contains the options used to parse the requests.
type ParseOptions struct {
	// Secret of the webhook used to validate the request.
	Secret string
	// Enable the processing of pull/merge requests.
	PullRequests bool
}

// Forge is the interface implemented by every git forge.
type Forge interface {
	// GetType returns the forge type (github, gitlab, gitea, forgejo).
	GetType() string
	// Parse validates the request and returns the GitContext of the event.
	// It returns ErrEventIgnored when the event must not be processed.
	Parse(r *http.Request, opts *ParseOptions) (*GitContext, error)
	// SetStatus reports the commit status of the event.
	SetStatus(ctx *GitContext, s *Status) error
	// IsStatusEnabled returns true if the forge has the configuration
	// needed to report commit statuses.
	IsStatusEnabled() bool
}

// Types returns the list of the supported forge types.
func Types() []string {
	return []string{GitHub, GitLab, Gitea, Forgejo}
}

// IsValidType returns true if t is a supported forge type.
func IsValidType(t string) bool {
	for _, v := range Types() {
		if v == t {
			return true
		}
	}
	return false
}

// Registry contains the configured forges.
type Registry struct {
	forges map[string]Forge
}

func NewRegistry() *Registry {
	return &Registry{forges: make(map[string]Forge)}
}

func (r *Registry) Register(f Forge) { r.forges[f.GetType()] = f }

func (r *Registry) Get(t string) (Forge, error) {
	f, ok := r.forges[t]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownForge, t)
	}
	return f, nil
}

func (r *Registry) GetTypes() []string {
	ans := []string{}
	for k := range r.forges {
		ans = append(ans, k)
	}
	sort.Strings(ans)
	return ans
}

// envPrefix returns the prefix of the env variables of the forge.
func envPrefix(forgeType string) string {
	return strings.ToUpper(forgeType) + "_EVENT_"
}
