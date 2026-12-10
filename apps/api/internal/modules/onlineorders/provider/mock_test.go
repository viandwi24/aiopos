package provider

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"
)

func body(t *testing.T, n MockNotification) []byte {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func good() MockNotification {
	return MockNotification{EventID: "e1", StoreRef: "toko", Lines: []Line{{Name: "Kopi", QtyMilli: 2000, UnitPrice: 15000}}}
}

func TestMockParseWebhook(t *testing.T) {
	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	m := Mock{Secret: []byte("s"), Now: func() time.Time { return now }}
	hdr := func(v string) http.Header { h := http.Header{}; h.Set(MockSignatureHeader, v); return h }

	b := body(t, good())
	in, err := m.ParseWebhook(hdr(m.Sign(b, now)), b)
	if err != nil || in.EventID != "e1" || in.StoreRef != "toko" || len(in.Lines) != 1 {
		t.Fatalf("valid: %+v %v", in, err)
	}
	// Within the tolerance both ways; outside it is a replay.
	for _, d := range []time.Duration{-4 * time.Minute, 4 * time.Minute} {
		if _, err := m.ParseWebhook(hdr(m.Sign(b, now.Add(d))), b); err != nil {
			t.Fatalf("offset %s: %v", d, err)
		}
	}
	for _, d := range []time.Duration{-6 * time.Minute, 6 * time.Minute} {
		if _, err := m.ParseWebhook(hdr(m.Sign(b, now.Add(d))), b); !errors.Is(err, ErrSignature) {
			t.Fatalf("offset %s: %v", d, err)
		}
	}
	// Wrong secret, no header, no secret configured, changed body.
	other := Mock{Secret: []byte("x"), Now: m.Now}
	if _, err := m.ParseWebhook(hdr(other.Sign(b, now)), b); !errors.Is(err, ErrSignature) {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, err := m.ParseWebhook(http.Header{}, b); !errors.Is(err, ErrSignature) {
		t.Fatalf("no header: %v", err)
	}
	if _, err := (Mock{Now: m.Now}).ParseWebhook(hdr(m.Sign(b, now)), b); !errors.Is(err, ErrSignature) {
		t.Fatalf("no secret: %v", err)
	}
	if _, err := m.ParseWebhook(hdr(m.Sign(b, now)), append(b[:len(b)-1:len(b)-1], ' ', '}')); !errors.Is(err, ErrSignature) {
		t.Fatalf("changed body: %v", err)
	}
}

func TestMockRefusesMalformedNotifications(t *testing.T) {
	now := time.Now()
	m := Mock{Secret: []byte("s"), Now: func() time.Time { return now }}
	cases := map[string]func(n *MockNotification){
		"no event":        func(n *MockNotification) { n.EventID = "" },
		"no store":        func(n *MockNotification) { n.StoreRef = "" },
		"no lines":        func(n *MockNotification) { n.Lines = nil },
		"fractional qty":  func(n *MockNotification) { n.Lines[0].QtyMilli = 1500 },
		"zero qty":        func(n *MockNotification) { n.Lines[0].QtyMilli = 0 },
		"negative price":  func(n *MockNotification) { n.Lines[0].UnitPrice = -1 },
		"huge price":      func(n *MockNotification) { n.Lines[0].UnitPrice = MaxUnitPrice + 1 },
		"nameless line":   func(n *MockNotification) { n.Lines[0].Name = " " },
		"too many lines":  func(n *MockNotification) { n.Lines = make([]Line, MaxLines+1) },
		"order too large": func(n *MockNotification) { n.Lines[0].UnitPrice = MaxUnitPrice; n.Lines[0].QtyMilli = MaxLineQty },
	}
	for name, edit := range cases {
		n := good()
		edit(&n)
		b := body(t, n)
		h := http.Header{}
		h.Set(MockSignatureHeader, m.Sign(b, now))
		if _, err := m.ParseWebhook(h, b); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
