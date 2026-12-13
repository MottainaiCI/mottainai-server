/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	echo "github.com/labstack/echo/v5"
)

func testServices(t *testing.T) *Services {
	t.Helper()
	cfg := setting.NewConfig(nil)
	cfg.GetWeb().SessionKey = strings.Repeat("k", 32)
	store, err := NewSessionStore(cfg.GetWeb())
	if err != nil {
		t.Fatal(err)
	}
	return &Services{Config: cfg, Sessions: store}
}

// withUser is a middleware that creates the Context without the
// database (the Contexter authenticates with the database).
func withUser(s *Services, u *user.User) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ec *echo.Context) error {
			c := &Context{Context: ec, Services: s, User: u, IsLogged: u != nil}
			c.Session = s.Sessions.Load(ec.Response(), ec.Request())
			ec.Set(contextKey, c)
			return next(ec)
		}
	}
}

func TestSessionStore(t *testing.T) {
	s := testServices(t)
	e := echo.New()
	e.Use(withUser(s, nil))
	e.GET("/set", H(func(c *Context) error {
		if err := c.Session.Set("uid", "u1"); err != nil {
			return err
		}
		return c.NoContent(http.StatusOK)
	}))
	e.GET("/get", H(func(c *Context) error {
		return c.String(http.StatusOK, c.Session.GetString("uid"))
	}))

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/set", nil))
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != SessionCookieName || !cookies[0].HttpOnly ||
		cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookies %+v", cookies)
	}
	if strings.Contains(cookies[0].Value, "u1") {
		t.Fatal("the session must be encrypted")
	}

	req := httptest.NewRequest(http.MethodGet, "/get", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Body.String() != "u1" {
		t.Fatalf("session not restored: %q", rec.Body.String())
	}

	// A cookie of another key isn't accepted.
	other := testServices(t)
	other.Config.GetWeb().SessionKey = strings.Repeat("x", 32)
	other.Sessions, _ = NewSessionStore(other.Config.GetWeb())
	e2 := echo.New()
	e2.Use(withUser(other, nil))
	e2.GET("/get", H(func(c *Context) error {
		return c.String(http.StatusOK, c.Session.GetString("uid"))
	}))
	req = httptest.NewRequest(http.MethodGet, "/get", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	e2.ServeHTTP(rec, req)
	if rec.Body.String() != "" {
		t.Fatal("a session signed with another key must be ignored")
	}

	cfg := setting.NewConfig(nil)
	cfg.GetWeb().SessionKey = "short"
	if _, err := NewSessionStore(cfg.GetWeb()); err == nil {
		t.Fatal("expected error with a short key")
	}
	cfg.GetWeb().SessionKey = ""
	if st, err := NewSessionStore(cfg.GetWeb()); err != nil || !st.Generated {
		t.Fatal("expected a generated key")
	}
}

func TestToggle(t *testing.T) {
	s := testServices(t)
	cases := []struct {
		user *user.User
		opts *ToggleOptions
		code int
	}{
		{nil, &ToggleOptions{SignInRequired: true}, http.StatusForbidden},
		{&user.User{ID: "u"}, &ToggleOptions{SignInRequired: true}, http.StatusOK},
		{&user.User{ID: "u"}, &ToggleOptions{SignInRequired: true, AdminRequired: true}, http.StatusForbidden},
		{&user.User{ID: "u", Admin: "yes"}, &ToggleOptions{SignInRequired: true, AdminRequired: true}, http.StatusOK},
		{&user.User{ID: "u"}, &ToggleOptions{SignInRequired: true, ManagerRequired: true}, http.StatusForbidden},
		{&user.User{ID: "u", Manager: "yes"}, &ToggleOptions{SignInRequired: true, ManagerRequired: true}, http.StatusOK},
		{&user.User{ID: "u"}, &ToggleOptions{SignOutRequired: true}, http.StatusBadRequest},
		{nil, &ToggleOptions{SignOutRequired: true}, http.StatusOK},
	}
	for i, tc := range cases {
		e := echo.New()
		e.Use(withUser(s, tc.user))
		e.GET("/api/x", func(c *echo.Context) error { return c.NoContent(http.StatusOK) }, Toggle(tc.opts))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/x", nil))
		if rec.Code != tc.code {
			t.Errorf("case %d: expected %d got %d", i, tc.code, rec.Code)
		}
	}

	// An invalid agent token is refused.
	e := echo.New()
	e.Use(withUser(s, nil))
	e.GET("/api/x", func(c *echo.Context) error { return c.NoContent(http.StatusOK) },
		Toggle(&ToggleOptions{AgentAllowed: true}))
	req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
	req.Header.Set("Authorization", "Agent mta_x_y")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestErrorHandler(t *testing.T) {
	s := testServices(t)
	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler(s)
	e.Use(withUser(s, nil))
	e.GET("/api/fail", H(func(c *Context) error { return errors.New("boom") }))
	e.GET("/api/bad", H(func(c *Context) error {
		return echo.NewHTTPError(http.StatusUnprocessableEntity, "invalid field name")
	}))
	e.GET("/api/written", H(func(c *Context) error {
		c.APIActionFailed("", "", "ko", "", 409)
		return errors.New("ignored")
	}))

	for path, exp := range map[string]struct {
		code int
		msg  string
	}{
		"/api/fail":    {500, "boom"},
		"/api/bad":     {422, "invalid field name"},
		"/api/missing": {404, "Page not found"},
		"/api/written": {409, "ko"},
	} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]interface{}
		json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != exp.code || body["error"] != exp.msg {
			t.Errorf("%s: got %d %v", path, rec.Code, body)
		}
	}
}

func TestCORS(t *testing.T) {
	cfg := setting.NewConfig(nil)
	cfg.GetWeb().AccessControlAllowOrigin = "https://dashboard.example.org, https://ci.other.net"
	mw, err := CORS(cfg.GetWeb())
	if err != nil || mw == nil {
		t.Fatalf("CORS not created: %v", err)
	}
	e := echo.New()
	e.Use(mw)
	e.DELETE("/api/x", func(c *echo.Context) error { return c.NoContent(http.StatusOK) })
	e.GET("/api/x", func(c *echo.Context) error { return c.NoContent(http.StatusOK) })

	preflight := func(origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodOptions, "/api/x", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "DELETE")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := preflight("https://ci.other.net")
	h := rec.Header()
	if rec.Code != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != "https://ci.other.net" ||
		h.Get("Access-Control-Allow-Credentials") != "true" ||
		!strings.Contains(h.Get("Access-Control-Allow-Methods"), "DELETE") ||
		!strings.Contains(strings.ToLower(h.Get("Access-Control-Allow-Headers")), "authorization") {
		t.Fatalf("unexpected preflight %d %v", rec.Code, h)
	}
	if rec := preflight("https://evil.example"); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("origin not configured accepted")
	}

	// * is permitted only without credentials and alone.
	cfg.GetWeb().AccessControlAllowOrigin = "*"
	if _, err := CORS(cfg.GetWeb()); err != nil {
		t.Fatal(err)
	}
	cfg.GetWeb().AccessControlAllowOrigin = "*, https://a.example"
	if _, err := CORS(cfg.GetWeb()); err == nil {
		t.Fatal("expected error with * and other origins")
	}
	cfg.GetWeb().AccessControlAllowOrigin = ""
	if mw, err := CORS(cfg.GetWeb()); mw != nil || err != nil {
		t.Fatal("no middleware expected without origins")
	}
}

func TestSessionSameSite(t *testing.T) {
	cfg := setting.NewConfig(nil)
	cfg.GetWeb().SessionKey = strings.Repeat("k", 32)
	cfg.GetWeb().SessionSameSite = "none"
	st, err := NewSessionStore(cfg.GetWeb())
	if err != nil {
		t.Fatal(err)
	}
	if st.store.Options.SameSite != http.SameSiteNoneMode || !st.store.Options.Secure {
		t.Fatal("SameSite=None requires Secure")
	}
	cfg.GetWeb().SessionSameSite = "other"
	if _, err := NewSessionStore(cfg.GetWeb()); err == nil {
		t.Fatal("expected error with an invalid SameSite")
	}
}

func TestSessionOriginAllowed(t *testing.T) {
	web := setting.NewConfig(nil).GetWeb()
	web.AppURL = "https://ci.example.org/"
	web.AccessControlAllowOrigin = "https://dashboard.other.net"

	req := func(method, origin, referer string) *http.Request {
		r := httptest.NewRequest(method, "https://ci.example.org/api/x", nil)
		r.Host = "ci.example.org"
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if referer != "" {
			r.Header.Set("Referer", referer)
		}
		return r
	}
	cases := []struct {
		r   *http.Request
		exp bool
	}{
		{req(http.MethodGet, "https://evil.example", ""), true}, // safe method
		{req(http.MethodPost, "https://dashboard.other.net", ""), true},
		{req(http.MethodPost, "https://ci.example.org", ""), true},
		{req(http.MethodDelete, "https://evil.example", ""), false},
		{req(http.MethodPost, "null", ""), false},
		{req(http.MethodPost, "", "https://evil.example/page"), false},
		{req(http.MethodPost, "", "https://dashboard.other.net/x"), true},
		{req(http.MethodPost, "", ""), true}, // not a browser
	}
	for i, c := range cases {
		if got := sessionOriginAllowed(c.r, web); got != c.exp {
			t.Errorf("case %d: expected %v", i, c.exp)
		}
	}
}

func TestIdentityFields(t *testing.T) {
	s := testServices(t)
	newCtx := func(r *http.Request) *Context {
		e := echo.New()
		return &Context{Context: e.NewContext(r, httptest.NewRecorder()), Services: s}
	}

	// User with API token.
	r := httptest.NewRequest(http.MethodGet, "/api/x", nil)
	r.Header.Set("Authorization", "token abc")
	c := newCtx(r)
	c.User = &user.User{ID: "u1", Name: "alice"}
	f := c.identityFields(r.Header.Get("Authorization"))
	if f["auth"] != "token" || f["user"] != "alice" || f["user_id"] != "u1" {
		t.Errorf("unexpected token fields %v", f)
	}

	// Basic auth and session.
	c = newCtx(httptest.NewRequest(http.MethodGet, "/api/x", nil))
	c.User, c.IsBasicAuth = &user.User{ID: "u1", Name: "alice"}, true
	if f := c.identityFields(""); f["auth"] != "basic" {
		t.Errorf("unexpected basic fields %v", f)
	}
	c.IsBasicAuth = false
	if f := c.identityFields(""); f["auth"] != "session" {
		t.Errorf("unexpected session fields %v", f)
	}

	// Agent with a registered node.
	c = newCtx(httptest.NewRequest(http.MethodGet, "/api/x", nil))
	c.Agent = &AgentIdentity{
		NodeID: "node-1",
		Token:  &nodes.AgentToken{ID: "t1", OrgID: "o1"},
		Node:   &nodes.Node{ID: "n1", Hostname: "builder1"},
	}
	f = c.identityFields("")
	if f["auth"] != "agent" || f["agent_node"] != "node-1" || f["agent_token"] != "t1" ||
		f["agent_org"] != "o1" || f["agent_node_id"] != "n1" || f["agent_host"] != "builder1" {
		t.Errorf("unexpected agent fields %v", f)
	}

	// Invalid agent token and anonymous.
	r = httptest.NewRequest(http.MethodGet, "/api/x", nil)
	r.Header.Set(nodes.NodeIDHeader, "node-2")
	c = newCtx(r)
	if f := c.identityFields("Agent mta_x_y"); f["auth"] != "agent-invalid" || f["agent_node"] != "node-2" {
		t.Errorf("unexpected invalid agent fields %v", f)
	}
	if f := c.identityFields(""); f["auth"] != "anonymous" {
		t.Errorf("unexpected anonymous fields %v", f)
	}
}
