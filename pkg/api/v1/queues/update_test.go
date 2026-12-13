/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"testing"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
)

func TestCanRunOnNode(t *testing.T) {
	n := &nodes.Node{OrgID: "acme"}
	if !canRunOnNode("acme", n) {
		t.Fatal("task of the same organization rejected")
	}
	if canRunOnNode("other", n) || canRunOnNode("", n) || canRunOnNode("acme", nil) {
		t.Fatal("task of another organization accepted")
	}
	if canRunOnNode("", &nodes.Node{}) {
		t.Fatal("task without organization accepted")
	}
}
