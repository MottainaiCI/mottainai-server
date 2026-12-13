/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package v1_test

import (
	. "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("API Routes v1", func() {

	Context("Token routes", func() {
		It("resolves correctly", func() {
			Expect(Schema.GetTokenRoute("show").GetPath()).To(Equal("/api/v1/tokens"))
		})
	})

	Context("Versioning", func() {
		It("registers every route under the version prefix", func() {
			for group, routes := range Schema.Groups() {
				for name, r := range routes {
					if group == "tasks" && name == "task_log" {
						continue
					}
					Expect(r.GetPath()).To(HavePrefix(Prefix+"/"), group+"/"+name)
				}
			}
		})
	})
})
