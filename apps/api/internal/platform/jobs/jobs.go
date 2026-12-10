// Package jobs is the in-process job runner of the MVP: named jobs on a fixed interval, started
// with the API and stopped with it (docs/architecture/events.md section 2). It is not a queue.
// Durable work (events) lives in the database and is picked up by a job such as the outbox
// dispatcher, so a restart loses nothing but time.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// DefaultTimeout bounds one run of a job that sets none.
const DefaultTimeout = time.Minute

// Job is a function run every Every, one run at a time (a slow run delays the next, it never overlaps).
type Job struct {
	Name    string
	Every   time.Duration
	Timeout time.Duration // per run; DefaultTimeout when zero
	Run     func(ctx context.Context) error
}

// Runner owns the jobs and their goroutines.
type Runner struct {
	log  *slog.Logger
	mu   sync.Mutex
	jobs []Job
	run  bool
	wg   sync.WaitGroup
}

// New returns a runner that logs to log (slog.Default when nil).
func New(log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{log: log}
}

// Add registers a job. It must happen before Start.
func (r *Runner) Add(j Job) error {
	if j.Name == "" || j.Run == nil || j.Every <= 0 {
		return errors.New("jobs: a job needs a name, a function and a positive interval")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.run {
		return fmt.Errorf("jobs: %s added after Start", j.Name)
	}
	for _, o := range r.jobs {
		if o.Name == j.Name {
			return fmt.Errorf("jobs: %s is already registered", j.Name)
		}
	}
	r.jobs = append(r.jobs, j)
	return nil
}

// Start launches every job and returns at once. Jobs stop when ctx ends; Wait blocks until they have.
func (r *Runner) Start(ctx context.Context) {
	r.mu.Lock()
	r.run = true
	jobs := append([]Job(nil), r.jobs...)
	r.mu.Unlock()
	for _, j := range jobs {
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			r.loop(ctx, j)
		}()
	}
}

// Wait blocks until every job goroutine has returned (after the ctx given to Start ended).
func (r *Runner) Wait() { r.wg.Wait() }

func (r *Runner) loop(ctx context.Context, j Job) {
	t := time.NewTicker(j.Every)
	defer t.Stop()
	for {
		r.once(ctx, j)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce runs a registered job now, once, with the same panic and timeout handling. For tests and tools.
func (r *Runner) RunOnce(ctx context.Context, name string) error {
	r.mu.Lock()
	var found *Job
	for i := range r.jobs {
		if r.jobs[i].Name == name {
			found = &r.jobs[i]
		}
	}
	r.mu.Unlock()
	if found == nil {
		return fmt.Errorf("jobs: unknown job %q", name)
	}
	return r.once(ctx, *found)
}

func (r *Runner) once(ctx context.Context, j Job) (err error) {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	timeout := j.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("job panicked: %v", p)
		}
		if err != nil && ctx.Err() == nil {
			r.log.Error("job failed", "job", j.Name, "err", err)
		}
	}()
	return j.Run(rctx)
}
