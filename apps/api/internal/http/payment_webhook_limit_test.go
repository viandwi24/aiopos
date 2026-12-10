package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The webhook route has no session, so one address is limited per minute.
func TestPaymentWebhookIsRateLimitedPerAddress(t *testing.T) {
	a := apiWithPaymentIntents{paymentIntentsHandlers: &paymentIntentsHandlers{webhookLimit: newWindowLimiter(1, time.Minute, nil)}}
	do := func(addr string) int {
		// Over the size cap, so the handler answers before it reaches the service.
		r := httptest.NewRequest(http.MethodPost, "/v1/webhooks/payments/mock", bytes.NewReader(make([]byte, maxWebhookBytes+10)))
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		a.PostWebhooksPaymentsProvider(w, r, "mock")
		return w.Code
	}
	if c := do("203.0.113.5:1000"); c != http.StatusRequestEntityTooLarge {
		t.Fatalf("first: %d", c)
	}
	if c := do("203.0.113.5:1001"); c != http.StatusTooManyRequests {
		t.Fatalf("second from the same address: %d", c)
	}
	if c := do("203.0.113.6:1000"); c != http.StatusRequestEntityTooLarge {
		t.Fatalf("another address: %d", c)
	}
}
