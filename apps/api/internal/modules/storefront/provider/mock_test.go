package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMockQuoteIsLabelledSample(t *testing.T) {
	m := NewMock([]byte("0123456789abcdef"))
	rates, err := m.Quote(context.Background(), QuoteRequest{OriginCity: "Bandung", DestCity: "Jakarta", WeightG: 2500})
	if err != nil || len(rates) != 2 {
		t.Fatalf("quote: %v %v", rates, err)
	}
	for _, r := range rates {
		if !r.Sample || !strings.Contains(r.Name, "contoh") || r.Fee <= 0 {
			t.Errorf("rate must be an example: %+v", r)
		}
	}
	if rates[0].Fee != 9000+3*2000 {
		t.Errorf("fee grows per started kg, got %d", rates[0].Fee)
	}
	if _, err := m.Quote(context.Background(), QuoteRequest{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("empty city: %v", err)
	}
}

func TestMockBookAndWebhook(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	m := &Mock{Secret: []byte("0123456789abcdef"), Now: func() time.Time { return now }}
	b, err := m.Book(context.Background(), BookRequest{Ref: "x", Service: MockServiceFast})
	if err != nil || !strings.HasPrefix(b.TrackingNo, "MOCK") || len(b.ProviderRef) < 10 {
		t.Fatalf("book: %+v %v", b, err)
	}
	if _, err := m.Book(context.Background(), BookRequest{Service: "jne-yes"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("a service the mock does not have: %v", err)
	}
	body := []byte(`{"event_id":"e1","provider_ref":"` + b.ProviderRef + `","status":"delivered","occurred_at":"2026-12-10T08:00:00Z"}`)
	h := http.Header{}
	h.Set(MockSignatureHeader, m.Sign(body, now))
	ev, err := m.ParseWebhook(h, body)
	if err != nil || ev.Status != StatusDelivered || ev.ProviderRef != b.ProviderRef {
		t.Fatalf("parse: %+v %v", ev, err)
	}
	// Tampered body, stale timestamp and a missing signature are all refused.
	if _, err := m.ParseWebhook(h, append(body, ' ')); !errors.Is(err, ErrSignature) {
		t.Errorf("tampered: %v", err)
	}
	h.Set(MockSignatureHeader, m.Sign(body, now.Add(-time.Hour)))
	if _, err := m.ParseWebhook(h, body); !errors.Is(err, ErrSignature) {
		t.Errorf("stale: %v", err)
	}
	if _, err := m.ParseWebhook(http.Header{}, body); !errors.Is(err, ErrSignature) {
		t.Errorf("unsigned: %v", err)
	}
	bad := []byte(`{"event_id":"e1","provider_ref":"` + b.ProviderRef + `","status":"teleported"}`)
	h.Set(MockSignatureHeader, m.Sign(bad, now))
	if _, err := m.ParseWebhook(h, bad); !errors.Is(err, ErrMalformed) {
		t.Errorf("unknown status: %v", err)
	}
}
