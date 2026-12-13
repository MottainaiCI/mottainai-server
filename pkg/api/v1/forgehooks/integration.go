/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forgehooks

import (
	stdcontext "context"
	"errors"
	"net/http"

	logrus "github.com/sirupsen/logrus"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
	providers "github.com/MottainaiCI/mottainai-server/pkg/integration/providers"
	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	mhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
)

// NewIntegrationHandler processes the events of the integrations of the
// organizations (POST /api/v1/integrations/:provider/:id/webhook). The
// provider verifies the event; the events of the mapped repositories
// create the tasks/pipelines of the repository in the mapped project
// with the reporter of the provider (e.g. Check Runs).
func NewIntegrationHandler(m *mottainai.Mottainai) func(*context.Context) {
	return func(ctx *context.Context) {
		l, db, config, req := ctx.Log(), ctx.DB(), ctx.Config(), ctx.Request()
		fields := logrus.Fields{"component": "integration", "provider": ctx.Param("provider"), "id": ctx.Param("id")}
		reply := func(status int, processed bool, note string) {
			ctx.JSON(status, &WebHookResponse{Processed: processed, Note: note})
		}

		p, err := providers.NewRegistry(db.Driver, config).Get(ctx.Param("provider"))
		if err != nil {
			reply(http.StatusNotFound, false, err.Error())
			return
		}
		opts := integration.EventOptions{StatusContext: forge.GetStatusContext(config.GetWeb())}
		if s, err := db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_PR_ENABLED); err == nil && !s.IsDisabled() {
			opts.PullRequests = true
		}

		ev, err := p.HandleEvent(req.Context(), ctx.Param("id"), req, opts)
		if err != nil {
			fields["error"] = err.Error()
			switch {
			case errors.Is(err, integration.ErrIgnored):
				l.WithFields(fields).Debug("Event ignored")
				reply(http.StatusOK, false, err.Error())
			case errors.Is(err, integration.ErrInvalidSignature):
				l.WithFields(fields).Warn("Invalid signature")
				reply(http.StatusUnauthorized, false, "invalid signature")
			case errors.Is(err, integration.ErrNotFound):
				reply(http.StatusNotFound, false, err.Error())
			case errors.Is(err, integration.ErrInvalid):
				reply(http.StatusBadRequest, false, err.Error())
			default:
				l.WithFields(fields).Error("Error on the event")
				reply(http.StatusInternalServerError, false, err.Error())
			}
			return
		}
		if ev == nil {
			// Processed by the provider (e.g. installation events).
			l.WithFields(fields).Debug("Event processed")
			reply(http.StatusOK, true, "")
			return
		}

		internalOnly := false
		if s, err := db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_INTERNAL_ONLY); err == nil && s.IsEnabled() {
			internalOnly = true
		}
		owner, author, err := integration.ResolveOwner(db.Driver, ev, ev.Context.User, internalOnly)
		if err != nil {
			fields["error"] = err.Error()
			l.WithFields(fields).Warn("Event not admitted")
			ev.Reporter.SetStatus(ev.Context, forge.NewStatus(forge.StateError, noPermDesc, ""))
			reply(http.StatusOK, false, "author not admitted")
			return
		}
		fields["owner"], fields["author_linked"], fields["project"] = owner.ID, author, ev.Project.ID

		hook := NewGitWebHook(ev.Reporter, ev.Context,
			&mhook.WebHook{Type: ev.Context.Forge, OwnerId: owner.ID, Filter: ev.Filter},
			owner, config.GetAgent().BuildPath, l)
		hook.ProjectID = ev.Project.ID
		hook.PresetUser = owner
		hook.SourceRef = ev.SourceRef
		l.WithFields(fields).Debug("Event received")

		// The clone and the creation of the tasks are executed in
		// background to avoid timeouts on the platform side.
		go func() {
			if ev.CloneAuth != nil {
				u, pass, err := ev.CloneAuth(stdcontext.Background())
				if err != nil {
					fields["error"] = err.Error()
					l.WithFields(fields).Error("Clone credentials not available")
					hook.SetFailureStatus("clone credentials not available")
					return
				}
				hook.CloneUser, hook.ClonePassword = u, pass
			}
			hook.HandleEvent(m, db)
		}()
		reply(http.StatusAccepted, true, "")
	}
}
