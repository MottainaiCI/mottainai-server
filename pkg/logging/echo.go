/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package logging

import (
	"net/http"
	"time"

	echo "github.com/labstack/echo/v5"
	logrus "github.com/sirupsen/logrus"
)

var LogTimeFormat = "2006-01-02 15:04:05"

// IdentityKey is the key of the echo context with the identity of the
// caller (logrus.Fields: user, user_id, agent_node, ...) set by the
// authentication middleware and logged by EchoLogger.
const IdentityKey = "mottainai.log.identity"

// SetIdentity sets the identity of the caller logged with the request.
func SetIdentity(c *echo.Context, fields logrus.Fields) {
	c.Set(IdentityKey, fields)
}

// EchoLogger returns the middleware that logs the requests.
func EchoLogger(log *Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			start := time.Now()
			req := c.Request()

			log.WithFields(logrus.Fields{
				"component": "web",
				"method":    req.Method,
				"uri":       req.RequestURI,
				"from":      c.RealIP(),
				"start":     start.Format(LogTimeFormat),
			}).Info("Started")

			err := next(c)

			status := 0
			if r, uerr := echo.UnwrapResponse(c.Response()); uerr == nil {
				status = r.Status
			}
			if err != nil {
				if code := echo.StatusCode(err); code != 0 {
					status = code
				} else {
					status = http.StatusInternalServerError
				}
			}
			fields := logrus.Fields{
				"component": "web",
				"method":    req.Method,
				"uri":       req.RequestURI,
				"from":      c.RealIP(),
				"finish":    time.Now().Format(LogTimeFormat),
				"elapsed":   time.Since(start),
				"code":      status,
				"status":    http.StatusText(status),
			}
			// User or agent that executed the request.
			if id, ok := c.Get(IdentityKey).(logrus.Fields); ok {
				for k, v := range id {
					fields[k] = v
				}
			}
			log.WithFields(fields).Info("Completed")
			return err
		}
	}
}
