/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queues

import (
	"reflect"
	"testing"
)

func TestSyncNodeQueueKeys(t *testing.T) {
	cases := []struct {
		name      string
		current   map[string][]string
		effective map[string]int
		want      map[string][]string
		changed   bool
	}{
		{
			name:      "new node queue",
			current:   nil,
			effective: map[string]int{"docker": 1, "lxd": 2},
			want:      map[string][]string{"docker": {}, "lxd": {}},
			changed:   true,
		},
		{
			name:      "unchanged",
			current:   map[string][]string{"docker": {"t1"}},
			effective: map[string]int{"docker": 1},
			want:      map[string][]string{"docker": {"t1"}},
			changed:   false,
		},
		{
			name:      "removed empty queue and added a new one",
			current:   map[string][]string{"docker": {}, "old": {}},
			effective: map[string]int{"docker": 1, "lxd": 1},
			want:      map[string][]string{"docker": {}, "lxd": {}},
			changed:   true,
		},
		{
			name:      "removed queue with tasks is kept",
			current:   map[string][]string{"old": {"t1"}, "docker": nil},
			effective: map[string]int{"docker": 1},
			want:      map[string][]string{"old": {"t1"}, "docker": {}},
			changed:   false,
		},
		{
			name:      "no queues",
			current:   map[string][]string{"old": {}},
			effective: map[string]int{},
			want:      map[string][]string{},
			changed:   true,
		},
	}
	for _, c := range cases {
		got, changed := SyncNodeQueueKeys(c.current, c.effective)
		if changed != c.changed || !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s: got %v (%v), want %v (%v)", c.name, got, changed, c.want, c.changed)
		}
	}
}

func TestNodeQueuesHasTasks(t *testing.T) {
	nq := &NodeQueues{Queues: map[string][]string{"a": {}}}
	if nq.HasTasks() {
		t.Fatal("unexpected tasks")
	}
	nq.Queues["b"] = []string{"t1"}
	if !nq.HasTasks() {
		t.Fatal("expected tasks")
	}
}
