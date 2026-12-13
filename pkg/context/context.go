/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	auth "github.com/MottainaiCI/mottainai-server/pkg/auth"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	quota "github.com/MottainaiCI/mottainai-server/pkg/quota"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	token "github.com/MottainaiCI/mottainai-server/pkg/token"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	echo "github.com/labstack/echo/v5"
	logrus "github.com/sirupsen/logrus"
)

// Services are the shared services of the server available to the
// handlers through the Context.
type Services struct {
	Config   *setting.Config
	DB       *database.Database
	Logger   *logging.Logger
	Backend  blobstore.Backend
	Sessions *SessionStore
}

// Context is the context of a request: the echo context with the
// services of the server and the authenticated user or agent.
type Context struct {
	*echo.Context
	Services *Services
	Session  *Session
	// Current request path
	Link        string
	IsLogged    bool
	User        *user.User
	IsBasicAuth bool
	// Token is the API token of the request (nil for sessions, basic
	// auth and agents).
	Token *token.Token
	// InvalidToken is true when the request has an API token not valid
	// (unknown or expired).
	InvalidToken bool
	// Agent authenticated with an agent token. Agents are never users.
	Agent *AgentIdentity
}

// HandlerFunc is the signature of the handlers of the server.
type HandlerFunc func(*Context) error

const contextKey = "mottainai.context"

// FromEcho returns the Context created by the Contexter middleware.
func FromEcho(c *echo.Context) *Context {
	if v, ok := c.Get(contextKey).(*Context); ok {
		return v
	}
	return &Context{Context: c, Link: c.Request().URL.Path}
}

// H adapts a HandlerFunc to an echo handler.
func H(h HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return h(FromEcho(c))
	}
}

// V adapts a handler without return value.
func V(h func(*Context)) echo.HandlerFunc {
	return func(c *echo.Context) error {
		h(FromEcho(c))
		return nil
	}
}

// S adapts a handler that returns the body of the response (text/plain).
func S(h func(*Context) string) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := FromEcho(c)
		body := h(ctx)
		if ctx.Written() {
			return nil
		}
		return c.String(http.StatusOK, body)
	}
}

// Config returns the configuration of the server.
func (c *Context) Config() *setting.Config {
	if c.Services != nil && c.Services.Config != nil {
		return c.Services.Config
	}
	if db := database.Instance(); db != nil {
		return db.Config
	}
	return nil
}

// DB returns the database.
func (c *Context) DB() *database.Database {
	if c.Services != nil && c.Services.DB != nil {
		return c.Services.DB
	}
	return database.Instance()
}

// Log returns the logger of the server.
func (c *Context) Log() *logging.Logger {
	if c.Services != nil && c.Services.Logger != nil {
		return c.Services.Logger
	}
	return logging.New()
}

// Backend returns the blobstore backend.
func (c *Context) Backend() blobstore.Backend {
	if c.Services != nil && c.Services.Backend != nil {
		return c.Services.Backend
	}
	return blobstore.Default()
}

// Req returns the request.
func (c *Context) Req() *http.Request { return c.Request() }

// Resp returns the response writer.
func (c *Context) Resp() http.ResponseWriter { return c.Response() }

// Written returns true if the response has been already written.
func (c *Context) Written() bool {
	r, err := echo.UnwrapResponse(c.Response())
	return err == nil && r.Committed
}

// Status returns the status code of the response (0 if not written).
func (c *Context) Status() int {
	if r, err := echo.UnwrapResponse(c.Response()); err == nil {
		return r.Status
	}
	return 0
}

// QueryInt returns the query parameter as int (0 if invalid).
func (c *Context) QueryInt(name string) int {
	n, _ := strconv.Atoi(c.QueryParam(name))
	return n
}

// ParamInt returns the path parameter as int (0 if invalid).
func (c *Context) ParamInt(name string) int {
	n, _ := strconv.Atoi(c.Param(name))
	return n
}

// Redirect302 redirects with http.StatusFound.
func (c *Context) Redirect302(location string) {
	c.Redirect(http.StatusFound, location)
}

// SubURLRedirect redirects to the location prefixed with the
// application sub URL.
func (c *Context) SubURLRedirect(location string) {
	c.Redirect302(c.Config().GetWeb().BuildURI(location))
}

// IsAPIPath returns true if the request is for an API.
func (c *Context) IsAPIPath() bool {
	return auth.IsAPIPath(c.Request().URL.Path, c.Config().GetWeb())
}

func (c *Context) errorResponse(status int, msg string) {
	if c.Written() {
		return
	}
	c.JSON(status, event.APIResponse{
		Error:     msg,
		Status:    "error",
		Processed: "true",
	})
}

// ServerError writes the error 500.
func (c *Context) ServerError(title string, err error) {
	if err == nil {
		err = errors.New(title)
	}
	c.Log().WithFields(logrus.Fields{
		"component": "core",
		"error":     err.Error(),
	}).Error("Error on ", title)
	c.errorResponse(http.StatusInternalServerError, err.Error())
}

// NotFound writes the error 404.
func (c *Context) NotFound() {
	c.errorResponse(http.StatusNotFound, "Page not found")
}

// NoPermission writes the error 403.
func (c *Context) NoPermission() {
	if c.Written() {
		return
	}
	c.JSON(http.StatusForbidden, noperm)
}

// JSONSuccess responses JSON with status http.StatusOK.
func (c *Context) JSONSuccess(data interface{}) {
	c.JSON(http.StatusOK, data)
}

// ServeContent sends the content as attachment.
func (c *Context) ServeContent(name string, r io.ReadSeeker, params ...interface{}) {
	modtime := time.Now().UTC()
	for _, p := range params {
		switch v := p.(type) {
		case time.Time:
			modtime = v
		}
	}
	h := c.Response().Header()
	h.Set("Content-Description", "File Transfer")
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", "attachment; filename="+name)
	h.Set("Content-Transfer-Encoding", "binary")
	h.Set("Expires", "0")
	h.Set("Cache-Control", "must-revalidate")
	h.Set("Pragma", "public")
	http.ServeContent(c.Response(), c.Request(), name, modtime, r)
}

// Contexter creates the Context of every request: it authenticates the
// agent (agent token) or the user (API token, basic auth or session).
func Contexter(s *Services) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ec *echo.Context) error {
			req := ec.Request()
			c := &Context{
				Context:  ec,
				Services: s,
				Link:     req.URL.Path,
			}
			if s.Sessions != nil {
				c.Session = s.Sessions.Load(ec.Response(), req)
			}

			authz := req.Header.Get("Authorization")
			if _, ok := agentCredentials(authz); ok {
				// Agents authenticate only with an agent token of an
				// organization.
				c.Agent = SignedInAgent(authz, req.Header.Get(nodes.NodeIDHeader), c.DB().Driver)
			} else {
				uid := ""
				if c.Session != nil {
					uid = c.Session.GetString("uid")
				}
				// CSRF: the session doesn't authenticate the requests
				// that change the state from other origins.
				if uid != "" && !sessionOriginAllowed(req, s.Config.GetWeb()) {
					uid = ""
				}
				c.User, c.Token, c.IsBasicAuth = auth.SignedInUserToken(req, uid)
			}
			c.IsLogged = c.User != nil
			c.InvalidToken = c.Agent == nil && c.User == nil && auth.HasToken(req)
			logging.SetIdentity(ec, c.identityFields(authz))

			ec.Set(contextKey, c)

			// A read-only token can't change the state.
			if c.Token != nil && c.Token.IsReadOnly() {
				switch req.Method {
				case http.MethodGet, http.MethodHead, http.MethodOptions:
				default:
					return echo.NewHTTPError(http.StatusForbidden, "read-only API token")
				}
			}
			return next(ec)
		}
	}
}

// identityFields returns the fields of the caller logged with the
// request: the user (name, id and authentication method) or the agent
// (node, token and organization).
func (c *Context) identityFields(authz string) logrus.Fields {
	switch {
	case c.Agent != nil:
		f := logrus.Fields{"auth": "agent", "agent_node": c.Agent.NodeID}
		if c.Agent.Token != nil {
			f["agent_token"] = c.Agent.Token.ID
			f["agent_org"] = c.Agent.Token.OrgID
		}
		if c.Agent.Node != nil {
			f["agent_node_id"] = c.Agent.Node.ID
			if c.Agent.Node.Hostname != "" {
				f["agent_host"] = c.Agent.Node.Hostname
			}
		}
		return f
	case c.User != nil:
		method := "session"
		if c.IsBasicAuth {
			method = "basic"
		} else if auth.HasToken(c.Request()) {
			method = "token"
		}
		return logrus.Fields{"auth": method, "user": c.User.Name, "user_id": c.User.ID}
	case c.InvalidToken:
		return logrus.Fields{"auth": "token-invalid"}
	case agentScheme(authz):
		// Invalid, expired or revoked agent token.
		return logrus.Fields{"auth": "agent-invalid",
			"agent_node": c.Request().Header.Get(nodes.NodeIDHeader)}
	}
	return logrus.Fields{"auth": "anonymous"}
}

// ErrorHandler writes the errors returned by the handlers as JSON API
// responses.
func ErrorHandler(s *Services) echo.HTTPErrorHandler {
	return func(ec *echo.Context, err error) {
		c := FromEcho(ec)
		if c.Services == nil {
			c.Services = s
		}
		if c.Written() {
			return
		}
		code := echo.StatusCode(err)
		if quota.IsExceeded(err) {
			code = http.StatusInsufficientStorage
		}
		switch {
		case code == 0 || code >= 500:
			if code == 0 {
				code = http.StatusInternalServerError
			}
			c.Log().WithFields(logrus.Fields{
				"component": "web",
				"method":    ec.Request().Method,
				"uri":       ec.Request().RequestURI,
				"error":     err.Error(),
			}).Error("Request failed")
			c.errorResponse(code, err.Error())
		case code == http.StatusNotFound:
			c.errorResponse(code, "Page not found")
		default:
			msg := http.StatusText(code)
			var he *echo.HTTPError
			if errors.As(err, &he) && he.Message != "" {
				msg = he.Message
			}
			if strings.TrimSpace(msg) == "" {
				msg = err.Error()
			}
			c.errorResponse(code, msg)
		}
	}
}
