/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	echo "github.com/labstack/echo/v5"
	logrus "github.com/sirupsen/logrus"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
)

// auditSkipped are the routes never recorded: the logins and the
// logouts would produce a huge flow of events.
var auditSkipped = []string{"/auth/login", "/auth/logout", "/auth/oauth/"}

// auditedRoute returns false for the routes never recorded.
func auditedRoute(route string) bool {
	for _, r := range auditSkipped {
		if strings.Contains(route, r) {
			return false
		}
	}
	return true
}

// maxAuditBody is the max size of the request and of the response read
// for the details of the events: bigger bodies (uploads) aren't read.
const maxAuditBody = 64 << 10

// auditRoutes maps "<METHOD> <route>" to the name of the route in the
// route table ("<group>.<name>", e.g. orgs.repository_create).
var auditRoutes = func() map[string]string {
	ans := map[string]string{}
	for group, routes := range v1.Schema.Groups() {
		for name, r := range routes {
			ans[strings.ToUpper(r.GetType())+" "+r.GetPath()] = group + "." + name
		}
	}
	return ans
}()

// auditCollections are the routes of the collections (e.g.
// /orgs/:org/projects/:project/repositories): the route table has their
// items ("<collection>/:param"). A request on a collection (creation)
// targets the object of the body, not the parent resource.
var auditCollections = func() map[string]bool {
	ans := map[string]bool{}
	for _, routes := range v1.Schema.Groups() {
		for _, r := range routes {
			segs := strings.Split(r.GetPath(), "/")
			for i := 1; i < len(segs); i++ {
				if strings.HasPrefix(segs[i], ":") && !strings.HasPrefix(segs[i-1], ":") {
					ans[strings.Join(segs[:i], "/")] = true
				}
			}
		}
	}
	return ans
}()

// auditAction returns the action of a request: the name of the route or
// "<METHOD> <route>".
func auditAction(method, route string) string {
	if a, ok := auditRoutes[method+" "+route]; ok {
		return a
	}
	return method + " " + route
}

// responseRecorder keeps the beginning of the response (JSON) to record
// the id of the objects created and the errors.
type responseRecorder struct {
	http.ResponseWriter
	buf bytes.Buffer
}

func (r *responseRecorder) Write(p []byte) (int, error) {
	if room := maxAuditBody - r.buf.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		r.buf.Write(p[:room])
	}
	return r.ResponseWriter.Write(p)
}

func (r *responseRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *responseRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// readAuditBody returns the data of a JSON or form request (nil for the
// other requests or when the body is too big). The body is restored for
// the handler.
func readAuditBody(req *http.Request) map[string]interface{} {
	if req.Body == nil || req.ContentLength > maxAuditBody {
		return nil
	}
	ct := strings.ToLower(req.Header.Get("Content-Type"))
	isForm := strings.HasPrefix(ct, "application/x-www-form-urlencoded")
	if !isForm && !strings.HasPrefix(ct, "application/json") && ct != "" {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(req.Body, maxAuditBody+1))
	req.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(data), req.Body), req.Body}
	if err != nil || len(data) == 0 || len(data) > maxAuditBody {
		return nil
	}
	if isForm {
		values, err := url.ParseQuery(string(data))
		if err != nil {
			return nil
		}
		ans := map[string]interface{}{}
		for k, v := range values {
			if len(v) == 1 {
				ans[k] = v[0]
			} else {
				l := make([]interface{}, len(v))
				for i := range v {
					l[i] = v[i]
				}
				ans[k] = l
			}
		}
		return ans
	}
	ans := map[string]interface{}{}
	if json.Unmarshal(data, &ans) != nil {
		return nil
	}
	return ans
}

// firstString returns the first field of the data with a string value.
func firstString(data map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := data[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// auditTarget returns the id (or name) of the resource of the request:
// the parameter of the route after the kind of the resource (e.g. :name
// of /launchers/:name), otherwise the name of the object created (body
// or response). The parameters of the parent resources (e.g. :project of
// /projects/:project/repositories) aren't the target.
func auditTarget(ec *echo.Context, resource string, body, resp map[string]interface{}) string {
	segs := strings.Split(ec.Path(), "/")
	for i := 0; i+1 < len(segs); i++ {
		if segs[i] == resource && strings.HasPrefix(segs[i+1], ":") {
			if v := ec.Param(strings.TrimPrefix(segs[i+1], ":")); v != "" {
				if u, err := url.PathUnescape(v); err == nil {
					return u
				}
				return v
			}
		}
	}
	if v := firstString(body, "name", "user", "user_id", "id", "key"); v != "" {
		return v
	}
	return firstString(resp, "name", "id", "ID")
}

// Auditer returns the middleware that records in the audit trail the
// operations of the signed in users that change the state (all the
// methods but GET, HEAD and OPTIONS): who (user, token), the action
// (name of the route), the target (kind, id/name, organization and
// project), the result (status, error) and the data of the request
// without the credentials (fields "req.*"; the values of the secrets
// are never stored). Anonymous requests, logins and logouts aren't
// recorded. The requests of the agents are recorded by the specific
// events of the operations.
func Auditer(s *Services) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ec *echo.Context) error {
			req := ec.Request()
			switch req.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				return next(ec)
			}
			c := FromEcho(ec)
			if c == nil || c.Agent != nil || c.User == nil || ec.Path() == "" || !auditedRoute(ec.Path()) ||
				s == nil || s.DB == nil || s.DB.Driver == nil {
				return next(ec)
			}
			route := ec.Path()
			body := readAuditBody(req)
			rec := &responseRecorder{ResponseWriter: ec.Response()}
			ec.SetResponse(rec)
			err := next(ec)
			ec.SetResponse(rec.ResponseWriter)

			status := 0
			if r, uerr := echo.UnwrapResponse(rec.ResponseWriter); uerr == nil {
				status = r.Status
			}
			if err != nil {
				if code := echo.StatusCode(err); code != 0 {
					status = code
				} else {
					status = http.StatusInternalServerError
				}
			}
			var resp map[string]interface{}
			if rec.buf.Len() > 0 && rec.buf.Len() < maxAuditBody {
				_ = json.Unmarshal(rec.buf.Bytes(), &resp)
			}

			e := &audit.Event{
				Source:   audit.SourceAPI,
				Action:   auditAction(req.Method, route),
				Method:   req.Method,
				Path:     req.URL.Path,
				Route:    route,
				Status:   status,
				From:     ec.RealIP(),
				UserID:   c.User.ID,
				UserName: c.User.Name,
				Resource: auditResource(route),
			}
			if c.Token != nil {
				e.TokenID = c.Token.ID
			}
			e.ResourceID = auditTarget(ec, e.Resource, body, resp)
			// The values of the secrets are never stored.
			secrets := strings.Contains(route, "/secrets")
			e.Details = audit.Summary("req.", body, secrets, "name", "description", "visibility")
			for _, k := range []string{"id", "ID", "status", "error"} {
				if v, ok := resp[k].(string); ok && v != "" {
					e.Details["resp."+strings.ToLower(k)] = v
				}
			}
			if he, ok := err.(*echo.HTTPError); ok && he.Message != "" {
				e.Details["resp.error"] = he.Message
			}
			d := s.DB.Driver
			if org := ec.Param("org"); org != "" {
				e.Organization = org
				if o, oerr := d.GetOrganizationByName(org); oerr == nil && o.ID != "" {
					e.OrgID = o.ID
					if prj := ec.Param("project"); prj != "" {
						e.Details["project"] = prj
						if p, perr := d.GetProjectByName(o.ID, prj); perr == nil {
							e.ProjectID = p.ID
						}
					}
				}
			}
			if len(e.Details) == 0 {
				e.Details = nil
			}
			if rerr := audit.Record(d, e); rerr != nil && s.Logger != nil {
				s.Logger.WithFields(logrus.Fields{
					"component": "audit",
					"error":     rerr.Error(),
				}).Warn("Error on record the audit event")
			}
			return err
		}
	}
}

// auditResource returns the kind of the resource of a route: the last
// static segment followed by a parameter (e.g. /orgs/:org/launchers/:name
// is launchers) or the last static segment.
func auditResource(route string) string {
	segs := strings.Split(route, "/")
	if auditCollections[route] {
		return segs[len(segs)-1]
	}
	for i := len(segs) - 2; i >= 0; i-- {
		if strings.HasPrefix(segs[i+1], ":") && segs[i] != "" && !strings.HasPrefix(segs[i], ":") {
			return segs[i]
		}
	}
	for i := len(segs) - 1; i >= 0; i-- {
		if segs[i] != "" && !strings.HasPrefix(segs[i], ":") && segs[i] != "*" {
			return segs[i]
		}
	}
	return ""
}
