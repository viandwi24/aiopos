package http_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	receipts "pos/api/internal/core/receipts/api"
	apihttp "pos/api/internal/http"
)

const goodToken = "AAAAAAAAAAAAAAAAAAAAAA"

type fakeReceipts struct {
	receipts.Service // the admin review methods are covered by the integration tests
}

// SubmitReview accepts the good token and refuses it a second time, like the real one.
func (fakeReceipts) SubmitReview(_ context.Context, token string, in receipts.ReviewInput) error {
	if token != goodToken {
		return receipts.ErrNotFound
	}
	if in.Rating < 1 || in.Rating > 5 {
		return receipts.ErrReviewInvalid
	}
	return nil
}

func (fakeReceipts) Public(_ context.Context, token string) (receipts.Receipt, error) {
	switch token {
	case goodToken:
		addr := "Jl. Melati 1"
		return receipts.Receipt{BusinessName: "Kopi", OutletName: "Utama", OutletAddress: &addr, Number: "KMG-K1-1",
			Status: "paid", ClosedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), TimeZone: "Asia/Jakarta",
			Lines: []receipts.Line{{Name: "Kopi", Qty: "2", UnitPrice: 15000, Amount: 30000, Modifiers: []string{}}},
			Total: 30000, Payments: []receipts.Payment{{Method: "Tunai", Amount: 30000}}}, nil
	case "BBBBBBBBBBBBBBBBBBBBBB":
		return receipts.Receipt{}, receipts.ErrExpired
	}
	return receipts.Receipt{}, receipts.ErrNotFound
}

func TestPublicReceipt(t *testing.T) {
	s := newServer(t, apihttp.Deps{Receipts: fakeReceipts{}})
	resp, body := do(t, "GET", s.URL+"/v1/public/receipts/"+goodToken, "")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Robots-Tag") == "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers %v", resp.Header)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got["business_name"] != "Kopi" || got["cashier_name"] != nil || got["total"] != float64(30000) {
		t.Fatalf("body %s", body)
	}
	if strings.Contains(string(body), "customer") || strings.Contains(string(body), "phone") {
		t.Fatalf("customer data in a public receipt: %s", body)
	}

	for token, code := range map[string]string{"BBBBBBBBBBBBBBBBBBBBBB": "receipt_expired", "CCCCCCCCCCCCCCCCCCCCCC": "receipt_not_found"} {
		resp, body := do(t, "GET", s.URL+"/v1/public/receipts/"+token, "")
		if resp.StatusCode != 404 || problem(t, resp, body).Code != code {
			t.Errorf("%s: %d %s", token, resp.StatusCode, body)
		}
	}
}

func TestPublicReceiptRateLimit(t *testing.T) {
	s := newServer(t, apihttp.Deps{Receipts: fakeReceipts{}})
	for i := 0; i < apihttp.PublicReceiptLimit; i++ {
		if resp, body := do(t, "GET", s.URL+"/v1/public/receipts/CCCCCCCCCCCCCCCCCCCCCC", ""); resp.StatusCode != 404 {
			t.Fatalf("request %d: %d %s", i+1, resp.StatusCode, body)
		}
	}
	resp, body := do(t, "GET", s.URL+"/v1/public/receipts/"+goodToken, "")
	if resp.StatusCode != nethttp.StatusTooManyRequests || problem(t, resp, body).Code != "rate_limited" || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("request over the limit: %d %v %s", resp.StatusCode, resp.Header, body)
	}
}

// The receipt page renders in the shopper's browser (docs/specs/receipts.md), so the API answers a
// plain GET from the web origin without any cookie, and the page can read Retry-After on a 429.
func TestPublicReceiptFromTheWebOrigin(t *testing.T) {
	const web = "https://web.test"
	h := apihttp.New(apihttp.Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Receipts: fakeReceipts{}, CORSAllowedOrigins: []string{web}})
	get := func(origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(nethttp.MethodGet, "/v1/public/receipts/"+goodToken, nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := get(web)
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != web ||
		!strings.Contains(rec.Header().Get("Access-Control-Expose-Headers"), "Retry-After") {
		t.Fatalf("web origin: %d %v", rec.Code, rec.Header())
	}
	if rec := get("https://evil.example.com"); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("unknown origin allowed: %v", rec.Header())
	}
}

func TestPublicReviewRateLimitPerHour(t *testing.T) {
	s := newServer(t, apihttp.Deps{Receipts: fakeReceipts{}})
	url := s.URL + "/v1/public/receipts/" + goodToken + "/review"
	for i := 0; i < apihttp.PublicReviewLimit; i++ {
		resp, body := do(t, "POST", url, `{"rating":5,"comment":"mantap"}`)
		if resp.StatusCode != nethttp.StatusCreated || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("review %d: %d %s", i+1, resp.StatusCode, body)
		}
	}
	resp, body := do(t, "POST", url, `{"rating":5}`)
	if resp.StatusCode != nethttp.StatusTooManyRequests || problem(t, resp, body).Code != "rate_limited" || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("review over the limit: %d %v %s", resp.StatusCode, resp.Header, body)
	}
}

func TestPublicReviewBadInput(t *testing.T) {
	s := newServer(t, apihttp.Deps{Receipts: fakeReceipts{}})
	if resp, body := do(t, "POST", s.URL+"/v1/public/receipts/"+goodToken+"/review", `{"rating":9}`); resp.StatusCode != 400 && resp.StatusCode != 422 {
		t.Errorf("rating 9: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, "POST", s.URL+"/v1/public/receipts/CCCCCCCCCCCCCCCCCCCCCC/review", `{"rating":4}`); resp.StatusCode != 404 {
		t.Errorf("unknown token: %d %s", resp.StatusCode, body)
	}
}
