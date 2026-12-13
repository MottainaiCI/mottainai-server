/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package runner

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestRecurringJob(t *testing.T) {
	r := NewRunner("test")
	var n int32
	_, err := r.Every("tick", 10*time.Millisecond, func(ctx context.Context, j *Job) {
		if atomic.AddInt32(&n, 1) == 3 {
			r.Stop()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	r.Start()
	r.Wait()
	if atomic.LoadInt32(&n) != 3 {
		t.Fatalf("expected 3 ticks, got %d", n)
	}
}

func TestOneShotAndAfter(t *testing.T) {
	r := NewRunner("test")
	done := make(chan struct{})
	_, err := r.AddJob("once", time.Now(), 0, false, func(ctx context.Context, j *Job) {
		close(done)
	})
	if err != nil {
		t.Fatal(err)
	}

	var n int32
	_, err = r.Every("resched", time.Hour, func(ctx context.Context, j *Job) {
		atomic.AddInt32(&n, 1)
		j.After(5 * time.Millisecond)
	})
	if err != nil {
		t.Fatal(err)
	}

	r.Start()
	<-done
	time.Sleep(50 * time.Millisecond)
	r.Stop()
	r.Wait()

	if atomic.LoadInt32(&n) < 2 {
		t.Fatalf("After() didn't reschedule the job: %d ticks", n)
	}

	if _, err := r.Every("resched", time.Second, func(context.Context, *Job) {}); err == nil {
		t.Fatal("expected duplicate job error")
	}
}
