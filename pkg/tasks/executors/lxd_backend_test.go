/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"testing"

	lxd_compose_specs "github.com/MottainaiCI/lxd-compose/pkg/specs"
)

func TestLxdBackends(t *testing.T) {
	if connectionType(TaskTypeIncus) != lxd_compose_specs.ConnectionIncus ||
		connectionType(TaskTypeLxd) != lxd_compose_specs.ConnectionLxd6 || connectionType("") != lxd_compose_specs.ConnectionLxd6 {
		t.Fatal("unexpected connection types")
	}
	l := NewLxdExecutor(nil)
	b := newLxdBackend(TaskTypeIncus, "", t.TempDir(), true, l)
	if _, ok := b.(*incusBackend); !ok || b.GetType() != lxd_compose_specs.ConnectionIncus {
		t.Fatalf("incus backend: %T", b)
	}
	b = newLxdBackend(TaskTypeLxd, "", t.TempDir(), true, l)
	if _, ok := b.(*lxdBackendImpl); !ok || b.GetType() != lxd_compose_specs.ConnectionLxd6 {
		t.Fatalf("lxd backend: %T", b)
	}
	b.SetWaitSleep(3)
	if b.(*lxdBackendImpl).WaitSleep != 3 {
		t.Fatal("wait sleep")
	}
}
