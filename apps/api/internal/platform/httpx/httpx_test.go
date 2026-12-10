package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pos/api/internal/platform/apperr"
)

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != ProblemContentType {
		t.Fatalf("content-type %q", ct)
	}
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWriteProblemTyped(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/x", nil)
	err := apperr.ErrValidation.WithDetail("Diskon 25%% melebihi batas").WithField("discount.value", "max", "Maksimal 1000").WithRetryAfter(7)
	WriteProblem(rec, req, err)

	if rec.Code != 422 || rec.Header().Get("Retry-After") != "7" {
		t.Fatalf("status %d retry-after %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	p := decodeProblem(t, rec)
	if p.Code != "validation_failed" || p.Status != 422 || p.Title == "" || len(p.Errors) != 1 || p.Errors[0].Field != "discount.value" {
		t.Fatalf("problem %+v", p)
	}
	if !strings.HasSuffix(p.Type, "/validation_failed") {
		t.Fatalf("type %q", p.Type)
	}
}

func TestUnknownErrorsDoNotLeak(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(WithLogger(req.Context(), log))
	rec := httptest.NewRecorder()
	WriteProblem(rec, req, errors.New("pq: password authentication failed for user pos"))

	p := decodeProblem(t, rec)
	if rec.Code != 500 || p.Code != "internal_error" || strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("leaked or wrong: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), "password authentication failed") {
		t.Fatal("the cause must be in the server log")
	}
}

func TestBodyTooLargeMaps413(t *testing.T) {
	h := BodyLimit(10)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			WriteProblem(w, r, err)
		}
	}))
	req := httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("a", 50)))
	req.ContentLength = -1 // chunked: only the reader can enforce the limit
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 413 || decodeProblem(t, rec).Code != "payload_too_large" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("a", 50))))
	if rec.Code != 413 {
		t.Fatalf("declared length: got %d", rec.Code)
	}
}

func TestRequestIDAndRecover(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		RequestID(log), AccessLog(), Recover())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x?token=secret-token", nil)
	req.Header.Set("X-Request-Id", "abc-123")
	h.ServeHTTP(rec, req)

	if rec.Code != 500 || rec.Header().Get("X-Request-Id") != "abc-123" || decodeProblem(t, rec).Code != "internal_error" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
	out := logs.String()
	if !strings.Contains(out, `"request_id":"abc-123"`) || !strings.Contains(out, "boom") {
		t.Fatalf("log missing fields: %s", out)
	}
	if strings.Contains(out, "secret-token") {
		t.Fatal("query string must never be logged")
	}
}

func TestRequestIDRejectsHostileInput(t *testing.T) {
	var got string
	h := RequestID(slog.Default())(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = RequestIDFrom(r.Context()) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-Id", "bad id\nwith newline")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got == "" || strings.ContainsAny(got, " \n") {
		t.Fatalf("id %q", got)
	}
}
