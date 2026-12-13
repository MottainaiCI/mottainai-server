/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-playground/webhooks/v6/gitea"

	guard "github.com/geaaru/rest-guard/pkg/guard"
	rgspecs "github.com/geaaru/rest-guard/pkg/specs"
)

const (
	giteaEventHeader       = "X-Gitea-Event"
	giteaSignatureHeader   = "X-Gitea-Signature"
	forgejoEventHeader     = "X-Forgejo-Event"
	forgejoSignatureHeader = "X-Forgejo-Signature"

	giteaStatusService = "statuses"
)

// GiteaConfig is the configuration of a Gitea or Forgejo instance.
type GiteaConfig struct {
	// Base URL of the instance (ex. https://codeberg.org)
	URL string
	// API token used to set the commit statuses.
	Token string
	// Context of the commit statuses.
	StatusContext string
}

// GiteaForge implements the Forge interface for Gitea and
// Forgejo (that is a Gitea fork with a compatible API and payload).
type GiteaForge struct {
	forgeType string
	config    *GiteaConfig
	guard     *guard.RestGuard
}

// NewGiteaForge creates a Gitea forge.
func NewGiteaForge(cfg *GiteaConfig) (*GiteaForge, error) {
	return newGiteaForge(Gitea, cfg)
}

// NewForgejoForge creates a Forgejo forge.
func NewForgejoForge(cfg *GiteaConfig) (*GiteaForge, error) {
	return newGiteaForge(Forgejo, cfg)
}

func newGiteaForge(t string, cfg *GiteaConfig) (*GiteaForge, error) {
	ans := &GiteaForge{forgeType: t, config: cfg}

	if cfg.URL != "" && cfg.Token != "" {
		u, err := url.Parse(strings.TrimSuffix(cfg.URL, "/"))
		if err != nil {
			return nil, fmt.Errorf("invalid %s url %s: %s", t, cfg.URL, err.Error())
		}
		if u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("invalid %s url %s: missing schema or host", t, cfg.URL)
		}

		gcfg := rgspecs.NewConfig()
		gcfg.UserAgent = "MottainaiCI"
		gcfg.ReqsTimeout = 60
		g, err := guard.NewRestGuard(gcfg)
		if err != nil {
			return nil, err
		}

		node := rgspecs.NewRestNode(t, u.Host+u.Path, u.Scheme == "https")
		node.Schema = u.Scheme
		srv := rgspecs.NewRestService(giteaStatusService)
		srv.Retries = 1
		srv.RetryIntervalMs = 500
		srv.AddNode(node)
		g.AddService(giteaStatusService, srv)
		ans.guard = g
	}

	return ans, nil
}

func (f *GiteaForge) GetType() string            { return f.forgeType }
func (f *GiteaForge) GetConfig() *GiteaConfig    { return f.config }
func (f *GiteaForge) GetGuard() *guard.RestGuard { return f.guard }
func (f *GiteaForge) IsStatusEnabled() bool      { return f.guard != nil }

// normalizeHeaders permits to parse the Forgejo requests with the
// Gitea parser. Forgejo sends both X-Forgejo-* and X-Gitea-* headers
// but newer releases could drop the Gitea headers.
func normalizeGiteaHeaders(r *http.Request) {
	if r.Header.Get(giteaEventHeader) == "" && r.Header.Get(forgejoEventHeader) != "" {
		r.Header.Set(giteaEventHeader, r.Header.Get(forgejoEventHeader))
	}
	if r.Header.Get(giteaSignatureHeader) == "" && r.Header.Get(forgejoSignatureHeader) != "" {
		r.Header.Set(giteaSignatureHeader, r.Header.Get(forgejoSignatureHeader))
	}
}

func (f *GiteaForge) Parse(r *http.Request, opts *ParseOptions) (*GitContext, error) {
	hook, err := gitea.New(gitea.Options.Secret(opts.Secret))
	if err != nil {
		return nil, err
	}

	normalizeGiteaHeaders(r)

	events := []gitea.Event{gitea.PushEvent, gitea.CreateEvent}
	if opts.PullRequests {
		events = append(events, gitea.PullRequestEvent, gitea.PullRequestSyncEvent)
	}

	payload, err := hook.Parse(r, events...)
	if err != nil {
		switch {
		case errors.Is(err, gitea.ErrEventNotFound):
			return nil, ErrEventIgnored
		case errors.Is(err, gitea.ErrHMACVerificationFailed),
			errors.Is(err, gitea.ErrMissingGiteaSignatureHeader):
			return nil, fmt.Errorf("%w: %s", ErrInvalidSignature, err.Error())
		default:
			return nil, fmt.Errorf("%w: %s", ErrInvalidRequest, err.Error())
		}
	}

	switch pl := payload.(type) {
	case gitea.PushPayload:
		return NewGitContextFromGiteaPush(f.forgeType, &pl)
	case gitea.CreatePayload:
		return NewGitContextFromGiteaCreate(f.forgeType, &pl)
	case gitea.PullRequestPayload:
		return NewGitContextFromGiteaPR(f.forgeType, &pl)
	}
	return nil, ErrEventIgnored
}

func giteaRepoEnvs(p string, repo *gitea.Repository) []string {
	return []string{
		p + "REPO_NAME=" + repo.Name,
		p + "REPO_FULLNAME=" + repo.FullName,
		p + "REPO_OWNER=" + giteaOwner(repo),
		p + "REPO_HOMEPAGE=" + repo.HTMLURL,
		p + "REPO_GITSSH_URL=" + repo.SSHURL,
		p + "REPO_GITHTTP_URL=" + repo.CloneURL,
	}
}

func giteaOwner(repo *gitea.Repository) string {
	if repo.Owner != nil && repo.Owner.UserName != "" {
		return repo.Owner.UserName
	}
	if idx := strings.Index(repo.FullName, "/"); idx > 0 {
		return repo.FullName[0:idx]
	}
	return ""
}

func giteaUser(u *gitea.User) (string, string) {
	if u == nil {
		return "", ""
	}
	return strconv.FormatInt(u.ID, 10), u.UserName
}

func NewGitContextFromGiteaPush(forgeType string, push *gitea.PushPayload) (*GitContext, error) {
	if push.Repo == nil || push.After == "" || push.After == zeroSha {
		// Branch deleted
		return nil, ErrEventIgnored
	}
	if strings.HasPrefix(push.Ref, "refs/tags/") {
		// Tags are processed through the create event.
		return nil, ErrEventIgnored
	}

	repo := push.Repo
	userId, userName := giteaUser(push.Sender)
	ans := &GitContext{
		Forge:        forgeType,
		KindEvent:    EventPush,
		Owner:        giteaOwner(repo),
		CloneSSHUrl:  repo.SSHURL,
		CloneHTTPUrl: repo.CloneURL,
		UserRepo:     repo.CloneURL,
		User:         userId,
		Uid:          push.After + repo.Name,
		Commit:       push.After,
		Checkout:     push.After,
		Repo:         repo.Name,
		Ref:          push.Ref,
		FilterRef:    fmt.Sprintf("%s-%s", EventPush, push.Ref),
		Title:        fmt.Sprintf("%s %s %s", repo.Name, EventPush, push.After),
	}

	p := envPrefix(forgeType)
	ans.Envs = append([]string{p + "TYPE=" + ans.KindEvent}, giteaRepoEnvs(p, repo)...)
	ans.Envs = append(ans.Envs,
		p+"USERNAME="+userName,
		p+"USERID="+userId,
		p+"REF="+push.Ref,
		p+"COMMIT="+push.After,
		p+"COMMIT_BEFORE="+push.Before,
		p+"TOT_COMMIT_COUNT="+strconv.Itoa(len(push.Commits)),
	)

	return ans, nil
}

func NewGitContextFromGiteaCreate(forgeType string, ev *gitea.CreatePayload) (*GitContext, error) {
	if ev.RefType != "tag" || ev.Repo == nil || ev.Sha == "" {
		// Branch creation is handled by the push event.
		return nil, ErrEventIgnored
	}

	repo := ev.Repo
	ref := ev.Ref
	if !strings.HasPrefix(ref, "refs/") {
		ref = "refs/tags/" + ref
	}
	userId, userName := giteaUser(ev.Sender)
	ans := &GitContext{
		Forge:        forgeType,
		KindEvent:    EventTag,
		Owner:        giteaOwner(repo),
		CloneSSHUrl:  repo.SSHURL,
		CloneHTTPUrl: repo.CloneURL,
		UserRepo:     repo.CloneURL,
		User:         userId,
		Uid:          ev.Sha + repo.Name,
		Commit:       ev.Sha,
		Checkout:     ev.Sha,
		Repo:         repo.Name,
		Ref:          ref,
		FilterRef:    fmt.Sprintf("%s-%s", EventTag, ref),
		Title:        fmt.Sprintf("%s %s %s", repo.Name, EventTag, ref),
	}

	p := envPrefix(forgeType)
	ans.Envs = append([]string{p + "TYPE=" + ans.KindEvent}, giteaRepoEnvs(p, repo)...)
	ans.Envs = append(ans.Envs,
		p+"USERNAME="+userName,
		p+"USERID="+userId,
		p+"REF="+ref,
		p+"TAG="+strings.TrimPrefix(ref, "refs/tags/"),
		p+"COMMIT="+ev.Sha,
	)

	return ans, nil
}

func NewGitContextFromGiteaPR(forgeType string, pl *gitea.PullRequestPayload) (*GitContext, error) {
	pr := pl.PullRequest
	if pr == nil || pr.Head == nil || pr.Base == nil || pl.Repository == nil {
		return nil, fmt.Errorf("%w: incomplete pull_request payload", ErrInvalidRequest)
	}
	if pl.Action == "closed" || pr.State == "closed" || pr.HasMerged {
		return nil, ErrEventIgnored
	}

	repo := pl.Repository
	number := strconv.FormatInt(pr.Index, 10)
	userId, userName := giteaUser(pr.Poster)
	headCloneURL := repo.CloneURL
	if pr.Head.Repository != nil && pr.Head.Repository.CloneURL != "" {
		headCloneURL = pr.Head.Repository.CloneURL
	}

	ans := &GitContext{
		Forge:     forgeType,
		KindEvent: EventPullRequest,
		Owner:     giteaOwner(repo),
		// The PR refs (refs/pull/N/head) are available on the base repository.
		CloneSSHUrl:  repo.SSHURL,
		CloneHTTPUrl: repo.CloneURL,
		UserRepo:     headCloneURL,
		User:         userId,
		Uid:          pr.Head.Sha + number + repo.Name,
		Commit:       pr.Head.Sha,
		Checkout:     number,
		Repo:         repo.Name,
		Ref:          pr.Head.Ref,
		PRNumber:     pr.Index,
		FilterRef:    EventPullRequest + "-" + pr.Base.Ref,
		Title:        fmt.Sprintf("%s %s #%d", repo.Name, EventPullRequest, pr.Index),
	}

	p := envPrefix(forgeType)
	ans.Envs = append([]string{p + "TYPE=" + ans.KindEvent}, giteaRepoEnvs(p, repo)...)
	ans.Envs = append(ans.Envs,
		p+"USERNAME="+userName,
		p+"USERID="+userId,
		p+"REF="+pr.Base.Ref,
		p+"COMMIT="+pr.Head.Sha,
		p+"PR_NUMBER="+number,
		p+"PR_TITLE="+pr.Title,
		p+"PR_ACTION="+string(pl.Action),
		p+"SOURCE_BRANCH="+pr.Head.Ref,
		p+"SOURCE_GITHTTP_URL="+headCloneURL,
		p+"TARGET_BRANCH="+pr.Base.Ref,
	)

	return ans, nil
}

// giteaStatus is the body of the Gitea/Forgejo create status API.
type giteaStatus struct {
	State       string `json:"state"`
	TargetURL   string `json:"target_url,omitempty"`
	Description string `json:"description,omitempty"`
	Context     string `json:"context,omitempty"`
}

func (f *GiteaForge) SetStatus(ctx *GitContext, s *Status) error {
	if !f.IsStatusEnabled() || !ctx.HasCommit() {
		return nil
	}

	var state string
	switch s.State {
	case StateRunning:
		state = string(StatePending)
	default:
		// pending, success, failure, error are equal on Gitea/Forgejo
		state = string(s.State)
	}

	body, err := json.Marshal(&giteaStatus{
		State:       state,
		TargetURL:   s.TargetURL,
		Description: s.GetDescription(),
		Context:     f.config.StatusContext,
	})
	if err != nil {
		return err
	}

	srv, err := f.guard.GetService(giteaStatusService)
	if err != nil {
		return err
	}

	t := srv.GetTicket()
	t.RequestBodyCb = func(t *rgspecs.RestTicket) (bool, io.ReadCloser, error) {
		t.Request.ContentLength = int64(len(body))
		t.Request.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
		return true, io.NopCloser(bytes.NewReader(body)), nil
	}

	path := fmt.Sprintf("/api/v1/repos/%s/%s/statuses/%s",
		url.PathEscape(ctx.Owner), url.PathEscape(ctx.Repo), url.PathEscape(ctx.Commit))

	req, err := f.guard.CreateRequest(t, http.MethodPost, path)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+f.config.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	err = f.guard.Do(t)
	if t.Response != nil && t.Response.Body != nil {
		defer t.Response.Body.Close()
	}
	if err != nil {
		if t.Response != nil {
			msg, _ := io.ReadAll(io.LimitReader(t.Response.Body, 512))
			return fmt.Errorf("%s status error (%d): %s %s",
				f.forgeType, t.Response.StatusCode, err.Error(), string(msg))
		}
		return err
	}

	return nil
}
