/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forgehooks

import (
	"errors"
	"net/http"

	logrus "github.com/sirupsen/logrus"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	mottainai "github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"

	echo "github.com/labstack/echo/v5"
)

// WebHookResponse is the body returned to the forge.
type WebHookResponse struct {
	Processed bool   `json:"processed"`
	Note      string `json:"note,omitempty"`
}

// NewForgeHandler returns the handler that processes the webhook
// requests of the forge forgeType.
func NewForgeHandler(m *mottainai.Mottainai, forgeType string) echo.HandlerFunc {
	return context.V(func(ctx *context.Context) {
		l, db, config, req := ctx.Log(), ctx.DB(), ctx.Config(), ctx.Request()
		registry := m.Forges

		uid := ctx.Param("uid")
		fields := logrus.Fields{
			"component": "webhook",
			"event":     forgeType + "_post",
			"uid":       uid,
		}
		l.WithFields(fields).Debug("Received payload")

		reply := func(status int, processed bool, note string) {
			ctx.JSON(status, &WebHookResponse{Processed: processed, Note: note})
		}

		w, err := db.Driver.GetWebHook(uid)
		if err != nil {
			l.WithFields(fields).Error("No webhook found")
			reply(http.StatusNotFound, false, "webhook not found")
			return
		}

		if w.Type != "" && w.Type != forgeType {
			l.WithFields(fields).Warnf("Webhook of type %s received from the %s endpoint",
				w.Type, forgeType)
		}

		u, err := db.Driver.GetUser(w.OwnerId)
		if err != nil {
			l.WithFields(fields).Error("No user found")
			reply(http.StatusNotFound, false, "webhook owner not found")
			return
		}

		if registry == nil {
			l.WithFields(fields).Error("Forges registry not available")
			reply(http.StatusServiceUnavailable, false, "forges not configured")
			return
		}
		f, err := registry.Get(forgeType)
		if err != nil {
			l.WithFields(fields).Error(err.Error())
			reply(http.StatusNotFound, false, err.Error())
			return
		}

		opts := &forge.ParseOptions{Secret: w.Key}
		uuu, err := db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_PR_ENABLED)
		if err == nil && !uuu.IsDisabled() {
			opts.PullRequests = true
		}

		gitCtx, err := f.Parse(req, opts)
		if err != nil {
			fields["error"] = err.Error()
			switch {
			case errors.Is(err, forge.ErrEventIgnored):
				l.WithFields(fields).Debug("Event ignored")
				reply(http.StatusOK, false, err.Error())
			case errors.Is(err, forge.ErrInvalidSignature):
				l.WithFields(fields).Warn("Invalid signature")
				reply(http.StatusUnauthorized, false, "invalid signature")
			default:
				l.WithFields(fields).Error("Invalid request")
				reply(http.StatusBadRequest, false, err.Error())
			}
			return
		}

		hook := NewGitWebHook(f, gitCtx, &w, &u, config.GetAgent().BuildPath, l)
		l.WithFields(hook.GetLogFields("")).Debug("Event received")

		// The processing requires the clone of the repository: it's done
		// in background to avoid timeouts on the forge side.
		go hook.HandleEvent(m, db)

		reply(http.StatusAccepted, true, "")
	})
}
