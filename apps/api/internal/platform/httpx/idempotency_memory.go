package httpx

import (
	"bytes"
	"context"
	"sync"
	"time"
)

// MemoryIdempotencyStore keeps results in process memory. It is for tests and local runs; it is
// lost on restart and not shared between instances, so production uses db.IdempotencyStore.
type MemoryIdempotencyStore struct {
	// Now is replaceable in tests. Default: time.Now.
	Now func() time.Time

	mu      sync.Mutex
	entries map[string]*memEntry
}

type memEntry struct {
	fingerprint []byte
	locked      time.Time
	created     time.Time
	done        bool
	resp        StoredResponse
}

func (s *MemoryIdempotencyStore) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *MemoryIdempotencyStore) Begin(_ context.Context, scope, key string, fp []byte) (Outcome, *StoredResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = map[string]*memEntry{}
	}
	id, now := scope+"/"+key, s.now()
	e, ok := s.entries[id]
	if ok && now.Sub(e.created) > IdempotencyTTL {
		delete(s.entries, id)
		ok = false
	}
	if !ok {
		s.entries[id] = &memEntry{fingerprint: fp, locked: now, created: now}
		return OutcomeNew, nil, nil
	}
	if !bytes.Equal(e.fingerprint, fp) {
		return OutcomeMismatch, nil, nil
	}
	if e.done {
		resp := e.resp
		return OutcomeReplay, &resp, nil
	}
	if now.Sub(e.locked) > IdempotencyStaleAfter {
		e.locked = now
		return OutcomeNew, nil, nil
	}
	return OutcomeInProgress, nil, nil
}

func (s *MemoryIdempotencyStore) Complete(_ context.Context, scope, key string, resp StoredResponse) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[scope+"/"+key]; ok {
		e.done, e.resp = true, resp
	}
	return nil
}

func (s *MemoryIdempotencyStore) Release(_ context.Context, scope, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, scope+"/"+key)
	return nil
}
