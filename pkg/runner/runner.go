/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package runner replaces the old github.com/mudler/anagent based loop.
//
// Instead of a reflection based dependency injector with timers attached,
// a Runner just owns a set of named periodic jobs. Every job runs in its
// own goroutine, receives a context that is cancelled on Stop() and can
// reschedule itself (e.g. the agent keepalive that adapts its interval to
// the cluster size).
package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// JobFunc is the function executed on every tick of a job.
type JobFunc func(ctx context.Context, job *Job)

type Job struct {
	Name      string
	Interval  time.Duration
	StartAt   time.Time
	Recurring bool

	fn    JobFunc
	mutex sync.Mutex
	next  time.Duration
}

// After overrides the delay used for the next execution of the job.
// It's valid only for the current tick.
func (j *Job) After(d time.Duration) {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	j.next = d
}

func (j *Job) popNext() time.Duration {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	ans := j.Interval
	if j.next > 0 {
		ans = j.next
		j.next = 0
	}
	return ans
}

type Runner struct {
	Name string

	mutex   sync.Mutex
	jobs    map[string]*Job
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started bool
}

func NewRunner(name string) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{
		Name:   name,
		jobs:   make(map[string]*Job),
		ctx:    ctx,
		cancel: cancel,
	}
}

func (r *Runner) Context() context.Context { return r.ctx }

// AddJob registers a new job. If the runner is already started the
// job is started immediately.
func (r *Runner) AddJob(name string, startAt time.Time, interval time.Duration,
	recurring bool, fn JobFunc) (*Job, error) {

	if fn == nil {
		return nil, errors.New("invalid job function")
	}
	if recurring && interval <= 0 {
		return nil, fmt.Errorf("invalid interval %s for recurring job %s",
			interval, name)
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	if _, ok := r.jobs[name]; ok {
		return nil, fmt.Errorf("job %s already registered", name)
	}

	job := &Job{
		Name:      name,
		Interval:  interval,
		StartAt:   startAt,
		Recurring: recurring,
		fn:        fn,
	}
	r.jobs[name] = job

	if r.started {
		r.spawn(job)
	}

	return job, nil
}

// Every is a shortcut for a recurring job that starts immediately.
func (r *Runner) Every(name string, interval time.Duration, fn JobFunc) (*Job, error) {
	return r.AddJob(name, time.Now(), interval, true, fn)
}

func (r *Runner) GetJob(name string) *Job {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	return r.jobs[name]
}

func (r *Runner) spawn(job *Job) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()

		wait := time.Until(job.StartAt)
		if wait < 0 {
			wait = 0
		}

		timer := time.NewTimer(wait)
		defer timer.Stop()

		for {
			select {
			case <-r.ctx.Done():
				return
			case <-timer.C:
			}

			job.fn(r.ctx, job)

			if !job.Recurring {
				return
			}
			timer.Reset(job.popNext())
		}
	}()
}

// Start launches all registered jobs and returns immediately.
func (r *Runner) Start() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.started {
		return
	}
	r.started = true
	for _, j := range r.jobs {
		r.spawn(j)
	}
}

// Run starts all jobs and blocks until Stop() is called or the process
// receives SIGINT/SIGTERM.
func (r *Runner) Run() error {
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)

	r.Start()

	select {
	case sig := <-sigs:
		fmt.Printf("[%s] Received %s. Shutdown.\n", r.Name, sig)
		r.Stop()
	case <-r.ctx.Done():
	}

	r.wg.Wait()
	return nil
}

// Stop cancels the context of all jobs. It's safe to call it multiple
// times.
func (r *Runner) Stop() {
	r.cancel()
}

// Wait blocks until all jobs are terminated.
func (r *Runner) Wait() {
	r.wg.Wait()
}
