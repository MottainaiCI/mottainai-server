/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package binding

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	echo "github.com/labstack/echo/v5"
)

type userForm struct {
	Email    string `binding:"Required;Email;MaxSize(254)" form:"email"`
	Name     string `binding:"Required;AlphaDashDot;MaxSize(35)" form:"name"`
	Password string `binding:"Required;MinSize(4)" form:"password"`
	Admin    bool   `form:"is_admin"`
}

type filterForm struct {
	Queues   []string `json:"queues,omitempty"`
	UserID   string
	PageSize int    `form:"page_size"`
	Skip     string `form:"-"`
}

type uploadForm struct {
	Name string                `form:"name" binding:"Required"`
	File *multipart.FileHeader `form:"file"`
}

func run(t *testing.T, req *http.Request, target interface{}) error {
	t.Helper()
	e := echo.New()
	c := e.NewContext(req, httptest.NewRecorder())
	return Bind(c, target)
}

func TestBindForm(t *testing.T) {
	body := url.Values{"email": {"a@example.org"}, "name": {"a.b-c"}, "password": {"pass"}, "is_admin": {"true"}}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var f userForm
	if err := run(t, req, &f); err != nil {
		t.Fatal(err)
	}
	if f.Email != "a@example.org" || f.Name != "a.b-c" || !f.Admin {
		t.Fatalf("unexpected %+v", f)
	}
}

func TestBindJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/",
		strings.NewReader(`{"queues":["a","b"],"UserID":"u1"}`))
	req.Header.Set("Content-Type", "application/json")
	var f filterForm
	if err := run(t, req, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Queues) != 2 || f.UserID != "u1" {
		t.Fatalf("unexpected %+v", f)
	}
}

func TestBindQuery(t *testing.T) {
	// GET: the query is bound with the form names (tag form, tag json or
	// snake case of the field name).
	req := httptest.NewRequest(http.MethodGet, "/?queues=a&queues=b&user_id=u1&page_size=5&skip=x", nil)
	var f filterForm
	if err := run(t, req, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Queues) != 2 || f.UserID != "u1" || f.PageSize != 5 || f.Skip != "" {
		t.Fatalf("unexpected %+v", f)
	}

	req = httptest.NewRequest(http.MethodGet, "/?page_size=x", nil)
	if err := run(t, req, &f); echo.StatusCode(err) != http.StatusBadRequest {
		t.Fatalf("expected 400, got %v", err)
	}
}

func TestBindMultipart(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("name", "artefact")
	fw, _ := w.CreateFormFile("file", "data.txt")
	io.WriteString(fw, "content")
	w.Close()
	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	var f uploadForm
	if err := run(t, req, &f); err != nil {
		t.Fatal(err)
	}
	if f.Name != "artefact" || f.File == nil || f.File.Filename != "data.txt" {
		t.Fatalf("unexpected %+v", f)
	}
}

func TestValidation(t *testing.T) {
	cases := map[string]url.Values{
		"missing":   {"name": {"a"}, "password": {"pass"}},
		"email":     {"email": {"no"}, "name": {"a"}, "password": {"pass"}},
		"name":      {"email": {"a@example.org"}, "name": {"a/b"}, "password": {"pass"}},
		"too long":  {"email": {"a@example.org"}, "name": {strings.Repeat("a", 36)}, "password": {"pass"}},
		"too short": {"email": {"a@example.org"}, "name": {"a"}, "password": {"p"}},
	}
	for name, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		var f userForm
		if err := run(t, req, &f); echo.StatusCode(err) != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 422, got %v", name, err)
		}
	}
	// Empty body: Required fields fail.
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	var f uploadForm
	if err := run(t, req, &f); echo.StatusCode(err) != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %v", err)
	}
}

func TestSnakeCase(t *testing.T) {
	for in, exp := range map[string]string{"UserID": "user_id", "Queues": "queues",
		"PageSize": "page_size", "ID": "id", "HTTPPort": "http_port"} {
		if got := snakeCase(in); got != exp {
			t.Errorf("%s: got %s expected %s", in, got, exp)
		}
	}
}

type InnerForm struct {
	ProjectID string `form:"project_id"`
	Image     string `form:"image"`
}

type embeddedForm struct {
	*InnerForm
	Planned string `form:"planned"`
}

func TestBindEmbeddedPointer(t *testing.T) {
	body := url.Values{"project_id": {"acme/ci"}, "image": {"alpine"}, "planned": {"@daily"}}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var f embeddedForm
	if err := run(t, req, &f); err != nil {
		t.Fatal(err)
	}
	if f.InnerForm == nil || f.ProjectID != "acme/ci" || f.Image != "alpine" || f.Planned != "@daily" {
		t.Fatalf("unexpected %+v", f)
	}
}
