/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai_test

import (
	"testing"

	helpers "github.com/MottainaiCI/mottainai-server/tests/helpers"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestMottainai(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Mottainai Suite")
}

// The test databases are removed at the end of the suite.
var _ = AfterSuite(func() {
	Expect(helpers.CleanDB()).To(Succeed())
})
