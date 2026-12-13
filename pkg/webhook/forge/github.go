/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-playground/webhooks/v6/github"
	ggithub "github.com/google/go-github/v93/github"
)

type GitHubConfig struct {
	// API token used to set the commit statuses.
	Token string
	// Optional API base URL (GitHub Enterprise). Empty for github.com.
	APIURL string
	// Context of the commit statuses.
	StatusContext string
}

type GitHubForge struct {
	config *GitHubConfig
	client *ggithub.Client
}

func NewGitHubForge(cfg *GitHubConfig) (*GitHubForge, error) {
	opts := []ggithub.ClientOptionsFunc{
		ggithub.WithTimeout(60 * time.Second),
	}
	if cfg.Token != "" {
		opts = append(opts, ggithub.WithAuthToken(cfg.Token))
	}
	if cfg.APIURL != "" {
		opts = append(opts, ggithub.WithEnterpriseURLs(cfg.APIURL, cfg.APIURL))
	}
	client, err := ggithub.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	return &GitHubForge{config: cfg, client: client}, nil
}

func (f *GitHubForge) GetType() string            { return GitHub }
func (f *GitHubForge) GetConfig() *GitHubConfig   { return f.config }
func (f *GitHubForge) GetClient() *ggithub.Client { return f.client }
func (f *GitHubForge) IsStatusEnabled() bool      { return f.config.Token != "" }

func (f *GitHubForge) Parse(r *http.Request, opts *ParseOptions) (*GitContext, error) {
	hook, err := github.New(github.Options.Secret(opts.Secret))
	if err != nil {
		return nil, err
	}

	events := []github.Event{github.PushEvent}
	if opts.PullRequests {
		events = append(events, github.PullRequestEvent)
	}

	payload, err := hook.Parse(r, events...)
	if err != nil {
		switch {
		case errors.Is(err, github.ErrEventNotFound):
			return nil, ErrEventIgnored
		case errors.Is(err, github.ErrHMACVerificationFailed),
			errors.Is(err, github.ErrMissingHubSignatureHeader):
			return nil, fmt.Errorf("%w: %s", ErrInvalidSignature, err.Error())
		default:
			return nil, fmt.Errorf("%w: %s", ErrInvalidRequest, err.Error())
		}
	}

	switch pl := payload.(type) {
	case github.PushPayload:
		return NewGitContextFromGitHubPush(&pl)
	case github.PullRequestPayload:
		return NewGitContextFromGitHubPR(&pl)
	}
	return nil, ErrEventIgnored
}

func NewGitContextFromGitHubPush(push *github.PushPayload) (*GitContext, error) {
	if push.Deleted || push.HeadCommit.ID == "" || push.After == zeroSha {
		return nil, ErrEventIgnored
	}

	owner := push.Repository.Owner.Login
	ans := &GitContext{
		Forge:        GitHub,
		KindEvent:    EventPush,
		Owner:        owner,
		CloneSSHUrl:  push.Repository.CloneURL,
		CloneHTTPUrl: push.Repository.CloneURL,
		UserRepo:     push.Repository.CloneURL,
		User:         strconv.FormatInt(push.Sender.ID, 10),
		Uid:          push.HeadCommit.ID + push.Repository.Name,
		Commit:       push.HeadCommit.ID,
		Checkout:     push.HeadCommit.ID,
		Repo:         push.Repository.Name,
		Ref:          push.HeadCommit.ID,
		FilterRef:    push.Ref,
	}

	p := envPrefix(GitHub)
	ans.Envs = []string{
		p + "TYPE=" + ans.KindEvent,
		p + "REPO_NAME=" + push.Repository.Name,
		p + "REF=" + push.HeadCommit.ID,
	}

	return ans, nil
}

func NewGitContextFromGitHubPR(pl *github.PullRequestPayload) (*GitContext, error) {
	if pl.Action == "closed" {
		return nil, ErrEventIgnored
	}

	repo := pl.PullRequest.Base.Repo.Name
	number := strconv.FormatInt(pl.PullRequest.Number, 10)
	ans := &GitContext{
		Forge:        GitHub,
		KindEvent:    EventPullRequest,
		CloneSSHUrl:  pl.PullRequest.Base.Repo.CloneURL,
		CloneHTTPUrl: pl.PullRequest.Base.Repo.CloneURL,
		User:         strconv.FormatInt(pl.PullRequest.User.ID, 10),
		UserRepo:     pl.PullRequest.Head.Repo.CloneURL,
		Commit:       pl.PullRequest.Head.Sha,
		Uid:          pl.PullRequest.Head.Sha + number + repo,
		Owner:        pl.PullRequest.Base.User.Login,
		Ref:          pl.PullRequest.Head.Sha,
		PRNumber:     pl.PullRequest.Number,
		// allow to create complex filters: pull_request-develop, pull_request-master
		FilterRef: EventPullRequest + "-" + pl.PullRequest.Base.Ref,
		Repo:      repo,
		Checkout:  number,
	}

	p := envPrefix(GitHub)
	ans.Envs = []string{
		p + "TYPE=" + ans.KindEvent,
		p + "REPO_NAME=" + repo,
		p + "REPO_GITSSH_URL=" + pl.PullRequest.Base.Repo.SSHURL,
		p + "REPO_GITHTTP_URL=" + pl.PullRequest.Base.Repo.GitURL,
		p + "REF=" + pl.PullRequest.Base.Ref,
		p + "COMMIT=" + pl.PullRequest.Head.Sha,
		p + "PR_NUMBER=" + number,
	}

	return ans, nil
}

func (f *GitHubForge) SetStatus(ctx *GitContext, s *Status) error {
	if !f.IsStatusEnabled() || !ctx.HasCommit() {
		return nil
	}

	var state string
	switch s.State {
	case StateRunning:
		state = string(StatePending)
	default:
		// pending, success, failure, error are equal on GitHub
		state = string(s.State)
	}

	descr := s.GetDescription()
	status := ggithub.RepoStatus{
		State:       &state,
		Description: &descr,
		Context:     &f.config.StatusContext,
	}
	if s.TargetURL != "" {
		status.TargetURL = &s.TargetURL
	}

	_, _, err := f.client.Repositories.CreateStatus(
		context.Background(),
		ctx.Owner,
		ctx.Repo,
		ctx.Commit,
		status,
	)
	return err
}
