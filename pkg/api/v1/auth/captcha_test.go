/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MottainaiCI/mottainai-server/pkg/context"

	echo "github.com/labstack/echo/v5"
)

func TestCaptcha(t *testing.T) {
	e := echo.New()
	e.GET("/new", context.V(CaptchaNew))
	e.GET("/image/:id", context.H(CaptchaImage))

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/new", nil))
	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp["code"] == "" {
		t.Fatalf("unexpected captcha_new response %q: %v", rec.Body.String(), err)
	}

	for _, p := range []string{"/image/" + resp["code"], "/image/" + resp["code"] + ".png"} {
		rec = httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" ||
			len(rec.Body.Bytes()) < 8 || string(rec.Body.Bytes()[1:4]) != "PNG" {
			t.Fatalf("%s: unexpected image response %d %s", p, rec.Code, rec.Header().Get("Content-Type"))
		}
	}

	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/image/unknown.png", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for an unknown captcha, got %d", rec.Code)
	}
}
