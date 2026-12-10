package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func signed(m *Mock, n MockNotification, at time.Time) (http.Header, []byte) {
	body, _ := json.Marshal(n)
	h := http.Header{}
	h.Set(MockSignatureHeader, m.Sign(body, at))
	return h, body
}

func TestMockSignatureAndReplayWindow(t *testing.T) {
	m := NewMock([]byte("secret-not-real-0123"))
	n := MockNotification{EventID: "e1", Type: EventOrderCreated, ShopRef: "s", OrderRef: "o", Lines: []Line{{ListingRef: "L", Name: "x", Qty: 2, UnitPrice: 100}}}
	h, body := signed(m, n, time.Now())
	in, err := m.ParseWebhook(h, body)
	if err != nil || in.EventID != "e1" || in.Lines[0].Qty != 2 {
		t.Fatalf("%+v %v", in, err)
	}
	h.Set(MockSignatureHeader, "t=1,v1=00")
	if _, err := m.ParseWebhook(h, body); !errors.Is(err, ErrSignature) {
		t.Fatalf("bad signature: %v", err)
	}
	h, body = signed(m, n, time.Now().Add(-MockTolerance-time.Minute))
	if _, err := m.ParseWebhook(h, body); !errors.Is(err, ErrSignature) {
		t.Fatalf("stale signature: %v", err)
	}
	h, body = signed(m, n, time.Now())
	if _, err := NewMock([]byte("another-secret-0123")).ParseWebhook(h, body); !errors.Is(err, ErrSignature) {
		t.Fatalf("other secret: %v", err)
	}
	bad := n
	bad.Lines = []Line{{ListingRef: "L", Name: "x", Qty: 0, UnitPrice: 1}}
	h, body = signed(m, bad, time.Now())
	if _, err := m.ParseWebhook(h, body); !errors.Is(err, ErrMalformed) {
		t.Fatalf("zero qty: %v", err)
	}
}

func TestMockPushIsIdempotentPerKey(t *testing.T) {
	m := NewMock([]byte("secret-not-real-0123"))
	ctx := context.Background()
	req := PushRequest{ShopRef: "s", ListingRef: "L", Qty: 5, IdempotencyKey: "k1"}
	for i := 0; i < 3; i++ {
		if err := m.PushStock(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	req.IdempotencyKey = "k2"
	if err := m.PushStock(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := m.Pushes(); len(got) != 2 {
		t.Fatalf("%d pushes recorded, want 2", len(got))
	}
	if a, d := m.Calls(); a != 4 || d != 2 {
		t.Fatalf("calls %d duplicates %d", a, d)
	}
	if err := m.PushStock(ctx, PushRequest{ListingRef: MockRejectPrefix + "1", IdempotencyKey: "k3"}); !errors.Is(err, ErrPermanent) {
		t.Fatalf("reject: %v", err)
	}
	if err := m.PushStock(ctx, PushRequest{ListingRef: MockFailPrefix + "1", IdempotencyKey: "k4"}); err == nil || errors.Is(err, ErrPermanent) {
		t.Fatalf("fail should be temporary: %v", err)
	}
}

func TestMockConnectCodeIsPerShop(t *testing.T) {
	m := NewMock([]byte("secret-not-real-0123"))
	a, b := uuid.New(), uuid.New()
	if m.ConnectCode(a, "x") == m.ConnectCode(b, "x") || m.ConnectCode(a, "x") == m.ConnectCode(a, "y") || len(m.ConnectCode(a, "x")) != 32 {
		t.Fatal("connect code must depend on shop and reference")
	}
}
