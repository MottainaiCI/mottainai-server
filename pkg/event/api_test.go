/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package event_test

import (
	. "github.com/MottainaiCI/mottainai-server/pkg/event"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("APIResponse event", func() {

	Describe("Decoder", func() {
		Context("API Response byte payload", func() {
			It("Decodes it successfully", func() {

				resp, err := DecodeAPIResponse([]byte(`{ "type": "test", "event": "foo", "status": "nope" }`))
				Expect(err).ToNot(HaveOccurred())
				Expect(resp.ObjType).To(Equal("test"))
			})
		})

		Context("Invaled API Response byte payload", func() {
			It("Fails", func() {

				_, err := DecodeAPIResponse([]byte(`:(`))
				Expect(err).To(HaveOccurred())
			})
		})
	})

})
