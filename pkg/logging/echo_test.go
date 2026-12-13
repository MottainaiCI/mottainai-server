/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package logging

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	echo "github.com/labstack/echo/v5"
	logrus "github.com/sirupsen/logrus"
)

func TestEchoLoggerIdentity(t *testing.T) {
	var buf bytes.Buffer
	l := New()
	l.Out = &buf
	l.SetLevel(logrus.InfoLevel)

	e := echo.New()
	e.Use(EchoLogger(l))
	// The authentication runs after the logger: the identity is read when
	// the request is completed.
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			SetIdentity(c, logrus.Fields{"auth": "token", "user": "alice", "user_id": "u1"})
			return next(c)
		}
	})
	e.GET("/api/x", func(c *echo.Context) error { return c.NoContent(http.StatusOK) })

	e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/x", nil))

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	completed := lines[len(lines)-1]
	for _, exp := range []string{"msg=Completed", "user=alice", "user_id=u1", "auth=token", "code=200"} {
		if !strings.Contains(completed, exp) {
			t.Errorf("missing %s in %q", exp, completed)
		}
	}
}
