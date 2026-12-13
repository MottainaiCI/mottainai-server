/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package schema_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"

	. "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	echo "github.com/labstack/echo/v5"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("RouteGenerator", func() {

	Context("Task routes", func() {
		var Schema RouteGenerator = &APIRouteGenerator{
			Task: map[string]Route{
				"test2": &APIRoute{Path: "/foo/bar/:baz", Type: "get"},
				"test4": &APIRoute{Path: "/foo/bar/:baz/:baz.log", Type: "get"},
				"test":  &APIRoute{Path: "/foo/bar/", Type: "get"},
				"test3": &APIRoute{Path: "/foo/bar2/", Type: "post"},
			},
		}
		m := echo.New()

		It("resolves correctly", func() {
			Expect(Schema.GetTaskRoute("test").GetPath()).To(Equal("/foo/bar/"))
			Expect(Schema.GetTaskRoute("test").GetType()).To(Equal("get"))
			Expect(func() { var _ string = Schema.GetTaskRoute("ff").GetPath() }).To(Panic())
		})
		It("successfully writes a GET route to echo", func() {
			result := ""
			result2 := ""
			mw := func(next echo.HandlerFunc) echo.HandlerFunc {
				return func(c *echo.Context) error {
					result = "bat"
					return next(c)
				}
			}
			Schema.GetTaskRoute("test").ToEcho(m, func(c *echo.Context) error {
				result2 = "baz"
				return c.NoContent(http.StatusOK)
			}, mw)
			resp := httptest.NewRecorder()
			req, err := http.NewRequest("GET", "/foo/bar/", nil)
			Expect(err).ToNot(HaveOccurred())
			m.ServeHTTP(resp, req)
			Expect(result).To(Equal("bat"))
			Expect(result2).To(Equal("baz"))
			Expect(resp.Code).To(Equal(http.StatusOK))
		})

		It("successfully interpolates parameters", func() {
			Expect(Schema.GetTaskRoute("test2").InterpolatePath(map[string]interface{}{":baz": "test"})).To(Equal("/foo/bar/test"))
			Expect(Schema.GetTaskRoute("test4").InterpolatePath(map[string]interface{}{":baz": "test"})).To(Equal("/foo/bar/test/test.log"))

		})
		It("successfully interpolates parameters", func() {
			Expect(Schema.GetTaskRoute("test2").InterpolatePath(map[string]interface{}{"baz": "test"})).To(Equal("/foo/bar/test"))
			Expect(Schema.GetTaskRoute("test4").InterpolatePath(map[string]interface{}{"baz": "test"})).To(Equal("/foo/bar/test/test.log"))

		})
		It("successfully removes interpolation", func() {
			Expect(Schema.GetTaskRoute("test2").RemoveInterpolations(map[string]interface{}{"baz": "test", "foo": "bar"})).To(Equal(map[string]interface{}{"foo": "bar"}))
			Expect(Schema.GetTaskRoute("test4").RemoveInterpolations(map[string]interface{}{"baz": "test", "foo": "bar"})).To(Equal(map[string]interface{}{"foo": "bar"}))
		})

		It("successfully generates interpolated http requests", func() {
			body := new(bytes.Buffer)
			var req *http.Request
			req, err := Schema.GetTaskRoute("test2").NewRequest("http://example.com", map[string]string{":baz": "test"}, "", body)
			Expect(err).ToNot(HaveOccurred())
			Expect(req.Method).To(Equal("GET"))
			Expect(req.URL.Path).To(Equal("/foo/bar/test"))
			Expect(req.Host).To(Equal("example.com"))
		})
	})

})
