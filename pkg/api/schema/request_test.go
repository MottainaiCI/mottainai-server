/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package schema_test

import (
	. "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Request", func() {

	Context("Task routes", func() {
		var Schema RouteGenerator = &APIRouteGenerator{
			Task: map[string]Route{

				"test": &APIRoute{Path: "/foo/bar2/:baz", Type: "post", ContentType: ContentTypeFormUrlEncoded},
			},
		}

		It("successfully generates interpolated http requests", func() {
			r := &Request{Route: Schema.GetTaskRoute("test"), Options: map[string]interface{}{"baz": "test", "barbarbar": "ok"}}
			req, err := r.NewAPIHTTPRequest("http://example.com")
			Expect(err).ToNot(HaveOccurred())
			Expect(req.Method).To(Equal("POST"))
			Expect(req.URL.Path).To(Equal("/foo/bar2/test"))
			Expect(req.Host).To(Equal("example.com"))
			Expect(r.Options).To(Equal(map[string]interface{}{"barbarbar": "ok"}))
			Expect(req.PostFormValue("barbarbar")).To(Equal("ok"))
		})
	})

})
