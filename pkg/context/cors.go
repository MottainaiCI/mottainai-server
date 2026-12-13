/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	echo "github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

// CORSOrigins returns the origins of web.access_control_allow_origin
// (separated by commas or spaces).
func CORSOrigins(web *setting.WebConfig) []string {
	ans := []string{}
	for _, o := range strings.FieldsFunc(web.AccessControlAllowOrigin, func(r rune) bool {
		return r == ',' || r == ' '
	}) {
		ans = append(ans, strings.TrimRight(o, "/"))
	}
	return ans
}

// CORS returns the CORS middleware for the origins of the dashboards
// (nil when no origin is configured). The credentials (session cookie)
// are permitted with an explicit list of origins, not with "*".
func CORS(web *setting.WebConfig) (echo.MiddlewareFunc, error) {
	origins := CORSOrigins(web)
	if len(origins) == 0 {
		return nil, nil
	}
	wildcard := false
	for _, o := range origins {
		if o == "*" {
			wildcard = true
		}
	}
	if wildcard && len(origins) > 1 {
		return nil, errors.New("web.access_control_allow_origin: * can't be used with other origins")
	}
	return middleware.CORSConfig{
		AllowOrigins:     origins,
		AllowCredentials: !wildcard,
		AllowMethods: []string{http.MethodGet, http.MethodHead, http.MethodPost,
			http.MethodPut, http.MethodPatch, http.MethodDelete},
		AllowHeaders: []string{echo.HeaderContentType, echo.HeaderAuthorization,
			"X-Requested-With", nodes.NodeIDHeader},
		ExposeHeaders: []string{echo.HeaderContentDisposition, echo.HeaderContentLength},
		MaxAge:        3600,
	}.ToMiddleware()
}

// unsafeMethod returns true for the methods that change the state.
func unsafeMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

func originOf(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Scheme == "" || p.Host == "" {
		return ""
	}
	return strings.ToLower(p.Scheme + "://" + p.Host)
}

// sessionOriginAllowed is the CSRF protection of the session cookie: a
// request that changes the state and is authenticated only by the session
// must come from the server itself, from web.application_url or from an
// origin of web.access_control_allow_origin. The browsers always send the
// header Origin with these requests (Referer is used when missing);
// requests without both aren't from a browser.
func sessionOriginAllowed(req *http.Request, web *setting.WebConfig) bool {
	if !unsafeMethod(req.Method) {
		return true
	}
	origin := req.Header.Get(echo.HeaderOrigin)
	if origin == "" {
		ref := req.Header.Get("Referer")
		if ref == "" {
			return true
		}
		origin = originOf(ref)
	}
	origin = strings.ToLower(strings.TrimRight(origin, "/"))
	if origin == "" || origin == "null" {
		return false
	}
	if p, err := url.Parse(origin); err == nil && strings.EqualFold(p.Host, req.Host) {
		return true
	}
	if app := originOf(web.AppURL); app != "" && origin == app {
		return true
	}
	for _, o := range CORSOrigins(web) {
		if o != "*" && strings.ToLower(o) == origin {
			return true
		}
	}
	return false
}
