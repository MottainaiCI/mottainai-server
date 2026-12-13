/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodesapi

import (
	"testing"
	"time"

	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func TestNodePosition(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-time.Minute).Format(setting.Timeformat)
	old := now.Add(-time.Hour).Format(setting.Timeformat)

	list := []nodes.Node{
		{ID: "c", LastReport: recent},
		{ID: "a", LastReport: recent},
		{ID: "b", LastReport: old},
		{ID: "d", LastReport: ""},
		{ID: "e", LastReport: "garbage"},
	}

	if num, pos := NodePosition(list, "c", now); num != 2 || pos != 1 {
		t.Fatalf("unexpected num %d pos %d", num, pos)
	}
	// The node itself is always active.
	if num, pos := NodePosition(list, "b", now); num != 3 || pos != 1 {
		t.Fatalf("unexpected num %d pos %d", num, pos)
	}
	// The node not yet in the list (first registration).
	if num, pos := NodePosition(list, "z", now); num != 3 || pos != 2 {
		t.Fatalf("unexpected num %d pos %d", num, pos)
	}
	if num, pos := NodePosition(nil, "x", now); num != 1 || pos != 0 {
		t.Fatalf("unexpected num %d pos %d", num, pos)
	}
}
