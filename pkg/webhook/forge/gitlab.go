/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forge

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-playground/webhooks/v6/gitlab"
	gogitlab "gitlab.com/gitlab-org/api/client-go"
)

const DefaultGitLabURL = "https://gitlab.com"

type GitLabConfig struct {
	// Base URL of the GitLab instance (default https://gitlab.com)
	URL string
	// API token used to set the commit statuses.
	Token string
	// Context (name) of the commit statuses.
	StatusContext string
}

type GitLabForge struct {
	config *GitLabConfig
	client *gogitlab.Client
}

func NewGitLabForge(cfg *GitLabConfig) (*GitLabForge, error) {
	if cfg.URL == "" {
		cfg.URL = DefaultGitLabURL
	}
	ans := &GitLabForge{config: cfg}
	if cfg.Token != "" {
		client, err := gogitlab.NewClient(cfg.Token,
			gogitlab.WithBaseURL(cfg.URL),
			gogitlab.WithHTTPClient(&http.Client{Timeout: 60 * time.Second}),
		)
		if err != nil {
			return nil, err
		}
		ans.client = client
	}
	return ans, nil
}

func (f *GitLabForge) GetType() string             { return GitLab }
func (f *GitLabForge) GetConfig() *GitLabConfig    { return f.config }
func (f *GitLabForge) GetClient() *gogitlab.Client { return f.client }
func (f *GitLabForge) IsStatusEnabled() bool       { return f.client != nil }

func (f *GitLabForge) Parse(r *http.Request, opts *ParseOptions) (*GitContext, error) {
	hook, err := gitlab.New(gitlab.Options.Secret(opts.Secret))
	if err != nil {
		return nil, err
	}

	events := []gitlab.Event{
		gitlab.PushEvents, gitlab.TagEvents, gitlab.IssuesEvents,
	}
	if opts.PullRequests {
		events = append(events, gitlab.MergeRequestEvents)
	}

	payload, err := hook.Parse(r, events...)
	if err != nil {
		switch {
		case errors.Is(err, gitlab.ErrEventNotFound):
			return nil, ErrEventIgnored
		case errors.Is(err, gitlab.ErrGitLabTokenVerificationFailed):
			return nil, fmt.Errorf("%w: %s", ErrInvalidSignature, err.Error())
		default:
			return nil, fmt.Errorf("%w: %s", ErrInvalidRequest, err.Error())
		}
	}

	switch pl := payload.(type) {
	case gitlab.PushEventPayload:
		return NewGitContextFromGitLabPush(&pl)
	case gitlab.TagEventPayload:
		return NewGitContextFromGitLabTag(&pl)
	case gitlab.MergeRequestEventPayload:
		return NewGitContextFromGitLabMR(&pl)
	case gitlab.IssueEventPayload:
		return NewGitContextFromGitLabIssue(&pl)
	}
	return nil, ErrEventIgnored
}

func NewGitContextFromGitLabMR(mr *gitlab.MergeRequestEventPayload) (*GitContext, error) {
	if mr.ObjectAttributes.State == "closed" || mr.ObjectAttributes.State == "merged" {
		return nil, ErrEventIgnored
	}

	repo := mr.Project.Name
	iid := strconv.FormatInt(mr.ObjectAttributes.IID, 10)
	ans := &GitContext{
		Forge:        GitLab,
		KindEvent:    EventMergeRequest,
		Owner:        mr.User.UserName,
		CloneSSHUrl:  mr.ObjectAttributes.Source.GitSSHURL,
		CloneHTTPUrl: mr.ObjectAttributes.Source.GitHTTPURL,
		UserRepo:     mr.ObjectAttributes.Source.GitHTTPURL,
		User:         strconv.FormatInt(mr.ObjectAttributes.AuthorID, 10),
		Uid:          mr.ObjectAttributes.LastCommit.ID + repo,
		Commit:       mr.ObjectAttributes.LastCommit.ID,
		Checkout:     iid,
		Repo:         repo,
		Ref:          mr.ObjectAttributes.SourceBranch,
		ProjectID:    strconv.FormatInt(mr.Project.ID, 10),
		PRNumber:     mr.ObjectAttributes.IID,
		FilterRef:    fmt.Sprintf("%s-%s", EventMergeRequest, mr.ObjectAttributes.SourceBranch),
		Title:        fmt.Sprintf("%s %s #%d", repo, EventMergeRequest, mr.ObjectAttributes.IID),
	}

	p := envPrefix(GitLab)
	ans.Envs = []string{
		p + "MRID=" + iid,
		p + "TYPE=" + ans.KindEvent,
		p + "USERNAME=" + mr.User.UserName,
		p + "PROJECT_NAME=" + mr.Project.Name,
		p + "REPO_HOMEPAGE=" + mr.Repository.Homepage,
		p + "REPO_URL=" + mr.Repository.URL,
		p + "SOURCE_GITSSH_URL=" + mr.ObjectAttributes.Source.GitSSHURL,
		p + "SOURCE_GITHTTP_URL=" + mr.ObjectAttributes.Source.GitHTTPURL,
		p + "SOURCE_BRANCH=" + mr.ObjectAttributes.SourceBranch,
		p + "TARGET_GITSSH_URL=" + mr.ObjectAttributes.Target.GitSSHURL,
		p + "TARGET_GITHTTP_URL=" + mr.ObjectAttributes.Target.GitHTTPURL,
		p + "TARGET_BRANCH=" + mr.ObjectAttributes.TargetBranch,
		p + "MR_TITLE=" + mr.ObjectAttributes.Title,
		p + "MR_STATE=" + mr.ObjectAttributes.State,
		p + "MR_ACTION=" + mr.ObjectAttributes.Action,
		p + "LAST_COMMIT=" + mr.ObjectAttributes.LastCommit.ID,
		p + "AUTHORID=" + strconv.FormatInt(mr.ObjectAttributes.AuthorID, 10),
	}

	return ans, nil
}

func NewGitContextFromGitLabPush(push *gitlab.PushEventPayload) (*GitContext, error) {
	if push.CheckoutSHA == "" || push.After == zeroSha {
		// Branch deleted
		return nil, ErrEventIgnored
	}

	repo := push.Project.Name
	ans := &GitContext{
		Forge:        GitLab,
		KindEvent:    EventPush,
		Owner:        push.UserName,
		CloneSSHUrl:  push.Project.GitSSHURL,
		CloneHTTPUrl: push.Project.GitHTTPURL,
		UserRepo:     push.Project.GitHTTPURL,
		User:         strconv.FormatInt(push.UserID, 10),
		Uid:          push.CheckoutSHA + repo,
		Commit:       push.CheckoutSHA,
		Checkout:     push.CheckoutSHA,
		Repo:         repo,
		Ref:          push.Ref,
		ProjectID:    strconv.FormatInt(push.Project.ID, 10),
		FilterRef:    fmt.Sprintf("%s-%s", EventPush, push.Ref),
		Title:        fmt.Sprintf("%s %s %s", repo, EventPush, push.CheckoutSHA),
	}

	p := envPrefix(GitLab)
	ans.Envs = []string{
		p + "TYPE=" + ans.KindEvent,
		p + "USERNAME=" + push.UserName,
		p + "PROJECT_NAME=" + push.Project.Name,
		p + "REPO_HOMEPAGE=" + push.Repository.Homepage,
		p + "REPO_URL=" + push.Repository.URL,
		p + "REPO_GITSSH_URL=" + push.Project.GitSSHURL,
		p + "REPO_GITHTTP_URL=" + push.Project.GitHTTPURL,
		p + "USERID=" + strconv.FormatInt(push.UserID, 10),
		p + "REF=" + push.Ref,
		p + "COMMIT_BEFORE=" + push.Before,
		p + "CHECKOUT_SHA=" + push.CheckoutSHA,
		p + "TOT_COMMIT_COUNT=" + strconv.FormatInt(push.TotalCommitsCount, 10),
	}

	return ans, nil
}

func NewGitContextFromGitLabTag(tag *gitlab.TagEventPayload) (*GitContext, error) {
	if tag.CheckoutSHA == "" || tag.After == zeroSha {
		// Tag deleted
		return nil, ErrEventIgnored
	}

	repo := tag.Project.Name
	ans := &GitContext{
		Forge:        GitLab,
		KindEvent:    EventTag,
		Owner:        tag.UserName,
		CloneSSHUrl:  tag.Project.GitSSHURL,
		CloneHTTPUrl: tag.Project.GitHTTPURL,
		UserRepo:     tag.Project.GitHTTPURL,
		User:         strconv.FormatInt(tag.UserID, 10),
		Uid:          tag.CheckoutSHA + repo,
		Commit:       tag.CheckoutSHA,
		Checkout:     tag.CheckoutSHA,
		Repo:         repo,
		Ref:          tag.Ref,
		ProjectID:    strconv.FormatInt(tag.Project.ID, 10),
		FilterRef:    fmt.Sprintf("%s-%s", EventTag, tag.Ref),
		Title:        fmt.Sprintf("%s %s %s", repo, EventTag, tag.Ref),
	}

	p := envPrefix(GitLab)
	ans.Envs = []string{
		p + "TYPE=" + ans.KindEvent,
		p + "USERNAME=" + tag.UserName,
		p + "PROJECT_NAME=" + tag.Project.Name,
		p + "REPO_HOMEPAGE=" + tag.Repository.Homepage,
		p + "REPO_URL=" + tag.Repository.URL,
		p + "REPO_GITSSH_URL=" + tag.Project.GitSSHURL,
		p + "REPO_GITHTTP_URL=" + tag.Project.GitHTTPURL,
		p + "USERID=" + strconv.FormatInt(tag.UserID, 10),
		p + "REF=" + tag.Ref,
		p + "CHECKOUT_SHA=" + tag.CheckoutSHA,
	}

	return ans, nil
}

func NewGitContextFromGitLabIssue(issue *gitlab.IssueEventPayload) (*GitContext, error) {
	repo := issue.Project.Name
	iid := strconv.FormatInt(issue.ObjectAttributes.IID, 10)
	ans := &GitContext{
		Forge:        GitLab,
		KindEvent:    EventIssue,
		Owner:        issue.Assignee.Username,
		CloneSSHUrl:  issue.Project.GitSSHURL,
		CloneHTTPUrl: issue.Project.GitHTTPURL,
		UserRepo:     issue.Project.GitHTTPURL,
		User:         strconv.FormatInt(issue.ObjectAttributes.AuthorID, 10),
		Uid:          iid + "-issue-" + repo,
		Commit:       issue.Project.DefaultBranch,
		Checkout:     issue.Project.DefaultBranch,
		Repo:         repo,
		Ref:          issue.Project.DefaultBranch,
		ProjectID:    strconv.FormatInt(issue.Project.ID, 10),
		FilterRef:    fmt.Sprintf("%s-%s", EventIssue, issue.Project.DefaultBranch),
		Title:        fmt.Sprintf("%s %s #%d", repo, EventIssue, issue.ObjectAttributes.IID),
	}

	p := envPrefix(GitLab)
	ans.Envs = []string{
		p + "TYPE=" + ans.KindEvent,
		p + "USERNAME=" + issue.User.UserName,
		p + "PROJECT_NAME=" + issue.Project.Name,
		p + "PROJECT_GITSSH_URL=" + issue.Project.GitSSHURL,
		p + "PROJECT_GITHTTP_URL=" + issue.Project.GitHTTPURL,
		p + "REPO_HOMEPAGE=" + issue.Repository.Homepage,
		p + "REPO_URL=" + issue.Repository.URL,
		p + "ISSUE_ID=" + iid,
		p + "ISSUE_TITLE=" + issue.ObjectAttributes.Title,
		p + "ISSUE_CREATION_DATE=" + fmt.Sprintf("%v", issue.ObjectAttributes.CreatedAt),
		p + "ISSUE_UPDATE_DATE=" + fmt.Sprintf("%v", issue.ObjectAttributes.UpdatedAt),
		p + "ISSUE_AUTHORID=" + strconv.FormatInt(issue.ObjectAttributes.AuthorID, 10),
		p + "ISSUE_DESCR=" + issue.ObjectAttributes.Description,
		p + "ISSUE_STATE=" + issue.ObjectAttributes.State,
		p + "ISSUE_ACTION=" + issue.ObjectAttributes.Action,
	}

	return ans, nil
}

func (f *GitLabForge) SetStatus(ctx *GitContext, s *Status) error {
	if !f.IsStatusEnabled() || !ctx.HasCommit() || ctx.ProjectID == "" {
		return nil
	}

	var state gogitlab.BuildStateValue
	switch s.State {
	case StatePending:
		state = gogitlab.Pending
	case StateRunning:
		state = gogitlab.Running
	case StateSuccess:
		state = gogitlab.Success
	default:
		state = gogitlab.Failed
	}

	descr := s.GetDescription()
	opts := &gogitlab.SetCommitStatusOptions{
		State:       state,
		Name:        &f.config.StatusContext,
		Description: &descr,
	}
	if s.TargetURL != "" {
		opts.TargetURL = &s.TargetURL
	}

	_, _, err := f.client.Commits.SetCommitStatus(ctx.ProjectID, ctx.Commit, opts)
	return err
}
