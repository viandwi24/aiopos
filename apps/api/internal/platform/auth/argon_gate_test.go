package auth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Never more than the configured number of hashes at once, however many callers arrive.
func TestArgonGateCapsConcurrency(t *testing.T) {
	const slots, callers = 3, 60
	g := newArgonGate(slots, 5*time.Second)
	var running, peak atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := g.do(context.Background(), func() {
				n := running.Add(1)
				for {
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				time.Sleep(5 * time.Millisecond)
				running.Add(-1)
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if peak.Load() > slots || peak.Load() == 0 {
		t.Fatalf("peak concurrency %d, limit %d", peak.Load(), slots)
	}
}

func TestArgonGateSaysBusyInsteadOfQueueingForever(t *testing.T) {
	g := newArgonGate(1, 20*time.Millisecond)
	hold, release := make(chan struct{}), make(chan struct{})
	go g.do(context.Background(), func() { close(hold); <-release })
	<-hold
	defer close(release)

	start := time.Now()
	err := g.do(context.Background(), func() { t.Error("ran without a slot") })
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("waited far longer than the configured wait")
	}
	if ErrBusy.Status() != 503 || ErrBusy.RetryAfter() == 0 {
		t.Fatalf("busy must be 503 with Retry-After, got %d / %d", ErrBusy.Status(), ErrBusy.RetryAfter())
	}
}

func TestArgonGateStopsWaitingWhenTheClientGoesAway(t *testing.T) {
	g := newArgonGate(1, time.Minute)
	hold, release := make(chan struct{}), make(chan struct{})
	go g.do(context.Background(), func() { close(hold); <-release })
	<-hold
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := g.do(ctx, func() { t.Error("ran without a slot") }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestCodeShape(t *testing.T) {
	for code, want := range map[string]bool{"123456": true, "000000": true, "12345": false, "1234567": false, "12a456": false, "": false, "١٢٣٤٥٦": false} {
		if validCodeShape(code) != want {
			t.Errorf("%q: want %v", code, want)
		}
	}
}
