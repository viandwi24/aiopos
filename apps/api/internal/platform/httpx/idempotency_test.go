package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	keyA = "0197b3a0-0000-7000-8000-000000000001"
	keyB = "0197b3a0-0000-7000-8000-000000000002"
)

func post(h http.Handler, key, body string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/v1/products", strings.NewReader(body))
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func counting(status int) (http.Handler, *atomic.Int32) {
	var n atomic.Int32
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := n.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", "/v1/products/1")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"call":` + string(rune('0'+c)) + `}`))
	}), &n
}

func TestReplaySameKeySameBody(t *testing.T) {
	next, calls := counting(201)
	h := Idempotency(IdempotencyOptions{Store: &MemoryIdempotencyStore{}})(next)

	first := post(h, keyA, `{"a":1}`)
	second := post(h, keyA, `{"a":1}`)

	if calls.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", calls.Load())
	}
	if second.Code != 201 || second.Body.String() != first.Body.String() || second.Header().Get("Location") != "/v1/products/1" {
		t.Fatalf("replay differs: %d %q", second.Code, second.Body.String())
	}
	if second.Header().Get("Idempotent-Replayed") != "true" || first.Header().Get("Idempotent-Replayed") != "" {
		t.Fatal("only the replay is marked")
	}
}

func TestSameKeyDifferentBodyIs422(t *testing.T) {
	next, calls := counting(201)
	h := Idempotency(IdempotencyOptions{Store: &MemoryIdempotencyStore{}})(next)
	post(h, keyA, `{"a":1}`)
	rec := post(h, keyA, `{"a":2}`)
	if rec.Code != 422 || decodeProblem(t, rec).Code != "idempotency_key_reused" || calls.Load() != 1 {
		t.Fatalf("got %d %s calls=%d", rec.Code, rec.Body.String(), calls.Load())
	}
}

func TestDifferentCallersDoNotShareKeys(t *testing.T) {
	next, calls := counting(201)
	h := Idempotency(IdempotencyOptions{Store: &MemoryIdempotencyStore{}})(next)
	post(h, keyA, `{}`, "Authorization", "Bearer one")
	rec := post(h, keyA, `{}`, "Authorization", "Bearer two")
	if calls.Load() != 2 || rec.Header().Get("Idempotent-Replayed") != "" {
		t.Fatal("a second caller must run its own request, never read the first caller's result")
	}
}

func TestServerErrorsAreNotStored(t *testing.T) {
	next, calls := counting(500)
	h := Idempotency(IdempotencyOptions{Store: &MemoryIdempotencyStore{}})(next)
	post(h, keyA, `{}`)
	post(h, keyA, `{}`)
	if calls.Load() != 2 {
		t.Fatalf("a failed request must be retryable with the same key; ran %d", calls.Load())
	}
}

func TestPanicReleasesKey(t *testing.T) {
	var n int
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			panic("boom")
		}
		w.WriteHeader(201)
	})
	h := Idempotency(IdempotencyOptions{Store: &MemoryIdempotencyStore{}})(next)
	func() {
		defer func() { _ = recover() }()
		post(h, keyA, `{}`)
	}()
	if rec := post(h, keyA, `{}`); rec.Code != 201 {
		t.Fatalf("retry after panic got %d", rec.Code)
	}
}

func TestInProgressIs409(t *testing.T) {
	store := &MemoryIdempotencyStore{}
	started, release := make(chan struct{}), make(chan struct{})
	h := Idempotency(IdempotencyOptions{Store: store})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(201)
	}))
	done := make(chan struct{})
	go func() { post(h, keyA, `{}`); close(done) }()
	<-started
	rec := post(h, keyA, `{}`)
	close(release)
	<-done
	if rec.Code != 409 || decodeProblem(t, rec).Code != "idempotency_in_progress" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestStaleLockCanBeTakenOver(t *testing.T) {
	now := time.Now()
	store := &MemoryIdempotencyStore{Now: func() time.Time { return now }}
	if o, _, _ := store.Begin(t.Context(), "s", keyA, []byte("f")); o != OutcomeNew {
		t.Fatal("first begin")
	}
	if o, _, _ := store.Begin(t.Context(), "s", keyA, []byte("f")); o != OutcomeInProgress {
		t.Fatal("second begin while running")
	}
	now = now.Add(IdempotencyStaleAfter + time.Second)
	if o, _, _ := store.Begin(t.Context(), "s", keyA, []byte("f")); o != OutcomeNew {
		t.Fatal("stale lock must be taken over")
	}
}

func TestKeysExpireAfter24h(t *testing.T) {
	now := time.Now()
	store := &MemoryIdempotencyStore{Now: func() time.Time { return now }}
	store.Begin(t.Context(), "s", keyA, []byte("f"))
	_ = store.Complete(t.Context(), "s", keyA, StoredResponse{Status: 201})
	if o, _, _ := store.Begin(t.Context(), "s", keyA, []byte("f")); o != OutcomeReplay {
		t.Fatal("within 24h: replay")
	}
	now = now.Add(IdempotencyTTL + time.Minute)
	if o, _, _ := store.Begin(t.Context(), "s", keyA, []byte("other")); o != OutcomeNew {
		t.Fatal("after 24h the key is free again")
	}
}

func TestInvalidAndMissingKey(t *testing.T) {
	next, calls := counting(201)
	h := Idempotency(IdempotencyOptions{Store: &MemoryIdempotencyStore{}})(next)
	if rec := post(h, "not-a-uuid", `{}`); rec.Code != 400 {
		t.Fatalf("invalid key: %d", rec.Code)
	}
	post(h, "", `{}`)
	post(h, "", `{}`)
	if calls.Load() != 2 {
		t.Fatal("without a key the request passes through every time")
	}
	// GET is never touched.
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Idempotency-Key", keyB)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if calls.Load() != 3 {
		t.Fatal("GET passes through")
	}
}

func TestFingerprintIsKeyedWhenKeyIsSet(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/reset?x=1", nil)
	body := []byte(`{"new_password":"hunter2hunter2"}`)

	plain := fingerprint(nil, req, body)
	a := fingerprint([]byte("key-a"), req, body)
	b := fingerprint([]byte("key-b"), req, body)

	if string(a) == string(plain) || string(a) == string(b) {
		t.Fatal("a keyed fingerprint must differ from the plain hash and from other keys")
	}
	if string(a) != string(fingerprint([]byte("key-a"), req, body)) {
		t.Fatal("the same key and request must give the same fingerprint")
	}
	if string(a) == string(fingerprint([]byte("key-a"), req, []byte(`{"new_password":"other"}`))) {
		t.Fatal("a different body must change the fingerprint")
	}
}
