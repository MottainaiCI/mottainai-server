/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import "testing"

func TestParseQueuesSpec(t *testing.T) {
	spec, err := ParseQueuesSpec([]string{"docker_amd64=2", " lxd = 1"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Concurrency != 3 || spec.Queues["docker_amd64"] != 2 || spec.Queues["lxd"] != 1 {
		t.Fatalf("unexpected spec %+v", spec)
	}
	for _, q := range [][]string{nil, {"lxd"}, {"=1"}, {"lxd="}, {"lxd=x"}, {"lxd=-1"}} {
		if _, err := ParseQueuesSpec(q, 1); err == nil {
			t.Fatalf("%v: expected error", q)
		}
	}
	if _, err := ParseQueuesSpec([]string{"a=1"}, -1); err == nil {
		t.Fatal("expected error for negative concurrency")
	}
}
