package jobs_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"pos/api/internal/platform/jobs"
)

func TestRunsRepeatedlyAndStopsWithContext(t *testing.T) {
	r := jobs.New(nil)
	var n atomic.Int32
	if err := r.Add(jobs.Job{Name: "tick", Every: 5 * time.Millisecond, Run: func(context.Context) error { n.Add(1); return nil }}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.Start(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for n.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	cancel()
	r.Wait() // must return: the goroutine stops with the context
	if n.Load() < 3 {
		t.Fatalf("the job ran %d times", n.Load())
	}
	after := n.Load()
	time.Sleep(20 * time.Millisecond)
	if n.Load() != after {
		t.Fatal("the job kept running after Wait")
	}
}

func TestPanicAndErrorDoNotStopTheLoop(t *testing.T) {
	r := jobs.New(nil)
	var n atomic.Int32
	r.Add(jobs.Job{Name: "bad", Every: 5 * time.Millisecond, Run: func(context.Context) error {
		if n.Add(1)%2 == 0 {
			return errors.New("boom")
		}
		panic("nil pointer")
	}})
	ctx, cancel := context.WithCancel(context.Background())
	r.Start(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for n.Load() < 4 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	cancel()
	r.Wait()
	if n.Load() < 4 {
		t.Fatalf("the loop stopped after a failure: %d runs", n.Load())
	}
}

func TestRunsDoNotOverlapAndTimeout(t *testing.T) {
	r := jobs.New(nil)
	var running, overlap atomic.Int32
	r.Add(jobs.Job{Name: "slow", Every: time.Millisecond, Timeout: 20 * time.Millisecond, Run: func(ctx context.Context) error {
		if running.Add(1) > 1 {
			overlap.Add(1)
		}
		defer running.Add(-1)
		<-ctx.Done() // only the timeout ends it
		return ctx.Err()
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	r.Start(ctx)
	r.Wait()
	if overlap.Load() != 0 {
		t.Fatal("a slow run overlapped the next one")
	}
}

func TestAddRules(t *testing.T) {
	r := jobs.New(nil)
	ok := jobs.Job{Name: "a", Every: time.Second, Run: func(context.Context) error { return nil }}
	if err := r.Add(ok); err != nil {
		t.Fatal(err)
	}
	if r.Add(ok) == nil {
		t.Error("duplicate name")
	}
	if r.Add(jobs.Job{Name: "b", Run: ok.Run}) == nil {
		t.Error("no interval")
	}
	if r.Add(jobs.Job{Name: "c", Every: time.Second}) == nil {
		t.Error("no function")
	}
	if err := r.RunOnce(context.Background(), "nope"); err == nil {
		t.Error("unknown job")
	}
	if err := r.RunOnce(context.Background(), "a"); err != nil {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.Start(ctx)
	defer func() { cancel(); r.Wait() }()
	if r.Add(jobs.Job{Name: "late", Every: time.Second, Run: ok.Run}) == nil {
		t.Error("add after Start")
	}
}
