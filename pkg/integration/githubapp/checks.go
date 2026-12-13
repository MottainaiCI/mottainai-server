/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package githubapp

import (
	"context"
	"net/http"
	"sync"

	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// ChecksForge reports the status of the tasks of an event as a GitHub
// Check Run (it implements forge.Forge for the webhook handlers and the
// watcher). A check run is created at the first status of the commit
// and updated by the next ones.
type ChecksForge struct {
	Client         *Client
	InstallationID int64
	// Name of the check run (status context).
	Name string

	mu  sync.Mutex
	ids map[string]int64
}

// NewChecksForge creates the reporter of an event.
func NewChecksForge(c *Client, installationID int64, name string) *ChecksForge {
	return &ChecksForge{Client: c, InstallationID: installationID, Name: name, ids: map[string]int64{}}
}

func (f *ChecksForge) GetType() string       { return forge.GitHub }
func (f *ChecksForge) IsStatusEnabled() bool { return true }

// Parse isn't used: the events of the apps are parsed by the handler.
func (f *ChecksForge) Parse(r *http.Request, opts *forge.ParseOptions) (*forge.GitContext, error) {
	return nil, forge.ErrEventIgnored
}

// checkRun converts a status in a check run.
func checkRun(name string, ctx *forge.GitContext, s *forge.Status) *CheckRun {
	r := &CheckRun{Name: name, HeadSHA: ctx.Commit, DetailsURL: s.TargetURL,
		Title: s.GetDescription(), Summary: s.GetDescription()}
	if s.TargetURL != "" {
		r.Summary += "\n\n" + s.TargetURL
	}
	switch s.State {
	case forge.StatePending:
		r.Status = "queued"
	case forge.StateRunning:
		r.Status = "in_progress"
	case forge.StateSuccess:
		r.Status, r.Conclusion = "completed", "success"
	default:
		r.Status, r.Conclusion = "completed", "failure"
	}
	return r
}

// SetStatus creates or updates the check run of the commit.
func (f *ChecksForge) SetStatus(ctx *forge.GitContext, s *forge.Status) error {
	if !ctx.HasCommit() {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id, err := f.Client.ReportCheckRun(context.Background(), f.InstallationID, ctx.Owner, ctx.Repo,
		f.ids[ctx.Commit], checkRun(f.Name, ctx, s))
	if err != nil {
		return err
	}
	f.ids[ctx.Commit] = id
	return nil
}
