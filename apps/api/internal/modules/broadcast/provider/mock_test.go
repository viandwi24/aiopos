package provider

import (
	"net/http"
	"testing"
	"time"
)

func TestMockWebhookSignature(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m := Mock{Secret: []byte("0123456789abcdef"), Now: func() time.Time { return now }}
	body := []byte(`{"event_id":"e1","type":"delivered","provider_ref":"mock-1"}`)
	hdr := func(v string) http.Header { return http.Header{MockSignatureHeader: {v}} }

	ev, err := m.ParseWebhook(hdr(m.Sign(body, now)), body)
	if err != nil || ev.Type != EventDelivered || ev.ProviderRef != "mock-1" {
		t.Fatalf("valid signature: %+v %v", ev, err)
	}
	for name, h := range map[string]http.Header{
		"missing":   {},
		"wrong":     hdr("t=1,v1=00"),
		"tampered":  hdr(m.Sign([]byte(`{"event_id":"e1","type":"read","provider_ref":"mock-1"}`), now)),
		"too old":   hdr(m.Sign(body, now.Add(-MockTolerance-time.Second))),
		"too early": hdr(m.Sign(body, now.Add(MockTolerance+time.Second))),
	} {
		if _, err := m.ParseWebhook(h, body); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := (Mock{Now: m.Now}).ParseWebhook(hdr(m.Sign(body, now)), body); err == nil {
		t.Error("no secret: accepted")
	}
	bad := []byte(`{"event_id":"e1","type":"nope","provider_ref":"x"}`)
	if _, err := m.ParseWebhook(hdr(m.Sign(bad, now)), bad); err == nil {
		t.Error("unknown type accepted")
	}
}
