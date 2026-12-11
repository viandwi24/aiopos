package provider_test

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"pos/api/internal/core/payments/provider"
)

func signedHeader(p *provider.Piti, body string, at time.Time) http.Header {
	h := http.Header{}
	h.Set(provider.PitiSignatureHeader, p.SignWebhook([]byte(body), at))
	return h
}

func TestPitiWebhookSignatureAndEvents(t *testing.T) {
	now := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	p := provider.NewPiti(provider.PitiConfig{Code: provider.PitiCode, APIKey: testKey, WebhookSecret: testSecret, Now: func() time.Time { return now }})
	paid := `{"id":"evt_1","object":"event","type":"payment.paid","mode":"test","created_at":"2026-12-11T02:59:00Z","data":{"id":"pay_9","business_id":"mch_a","reference":"r","status":"paid","amount":25000,"fee":175,"paid_at":"2026-12-11T02:58:30Z","paid_late":false}}`

	ev, err := p.ParseWebhook(signedHeader(p, paid, now), []byte(paid))
	if err != nil {
		t.Fatal(err)
	}
	if ev.EventID != "evt_1" || ev.ProviderRef != "pay_9" || ev.Status != provider.StatusPaid || ev.Amount != 25_000 || ev.MerchantID != "mch_a" ||
		!ev.OccurredAt.Equal(time.Date(2026, 12, 11, 2, 58, 30, 0, time.UTC)) {
		t.Fatalf("event = %+v", ev)
	}

	// tampered body, wrong secret, stale and future timestamps, missing and malformed headers
	if _, err := p.ParseWebhook(signedHeader(p, paid, now), []byte(strings.Replace(paid, "25000", "99000", 1))); !errors.Is(err, provider.ErrSignature) {
		t.Fatalf("tampered: %v", err)
	}
	other := provider.NewPiti(provider.PitiConfig{Code: provider.PitiCode, APIKey: testKey, WebhookSecret: "whsec_another-secret-0123456789", Now: func() time.Time { return now }})
	if _, err := p.ParseWebhook(signedHeader(other, paid, now), []byte(paid)); !errors.Is(err, provider.ErrSignature) {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, err := p.ParseWebhook(signedHeader(p, paid, now.Add(-6*time.Minute)), []byte(paid)); !errors.Is(err, provider.ErrSignature) {
		t.Fatalf("stale: %v", err)
	}
	if _, err := p.ParseWebhook(signedHeader(p, paid, now.Add(6*time.Minute)), []byte(paid)); !errors.Is(err, provider.ErrSignature) {
		t.Fatalf("future: %v", err)
	}
	if _, err := p.ParseWebhook(signedHeader(p, paid, now.Add(-4*time.Minute)), []byte(paid)); err != nil {
		t.Fatalf("inside tolerance: %v", err)
	}
	for _, h := range []string{"", "t=abc,v1=00", "t=" + strconv.FormatInt(now.Unix(), 10), "v1=00"} {
		hh := http.Header{}
		hh.Set(provider.PitiSignatureHeader, h)
		if _, err := p.ParseWebhook(hh, []byte(paid)); !errors.Is(err, provider.ErrSignature) {
			t.Fatalf("header %q: %v", h, err)
		}
	}
	// A rotated secret may sign twice: any matching v1 is enough.
	good := signedHeader(p, paid, now).Get(provider.PitiSignatureHeader)
	multi := http.Header{}
	multi.Set(provider.PitiSignatureHeader, strings.Replace(good, "v1=", "v1=deadbeef,v1=", 1))
	if _, err := p.ParseWebhook(multi, []byte(paid)); err != nil {
		t.Fatalf("multiple v1: %v", err)
	}
	// A template without a secret refuses all.
	bare := provider.NewPiti(provider.PitiConfig{Code: provider.PitiOwnCode})
	if _, err := bare.ParseWebhook(signedHeader(p, paid, now), []byte(paid)); !errors.Is(err, provider.ErrSignature) {
		t.Fatalf("no secret: %v", err)
	}

	expired := `{"id":"evt_2","object":"event","type":"payment.expired","created_at":"2026-12-11T03:00:00Z","data":{"id":"pay_9","business_id":"mch_a","status":"expired","amount":25000}}`
	if ev, err := p.ParseWebhook(signedHeader(p, expired, now), []byte(expired)); err != nil || ev.Status != provider.StatusExpired || ev.Ignored {
		t.Fatalf("expired = %+v %v", ev, err)
	}
	for _, typ := range []string{"refund.succeeded", "merchant.live", "webhook.test", "something.new"} {
		body := `{"id":"evt_3","object":"event","type":"` + typ + `","created_at":"2026-12-11T03:00:00Z","data":{}}`
		ev, err := p.ParseWebhook(signedHeader(p, body, now), []byte(body))
		if err != nil || !ev.Ignored || ev.EventID != "evt_3" || ev.Status != "" {
			t.Fatalf("%s = %+v %v", typ, ev, err)
		}
	}
	notJSON := "not json"
	if _, err := p.ParseWebhook(signedHeader(p, notJSON, now), []byte(notJSON)); !errors.Is(err, provider.ErrMalformed) {
		t.Fatalf("not json: %v", err)
	}
	noAmount := `{"id":"evt_4","object":"event","type":"payment.paid","created_at":"2026-12-11T03:00:00Z","data":{"id":"pay_9","status":"paid"}}`
	if _, err := p.ParseWebhook(signedHeader(p, noAmount, now), []byte(noAmount)); !errors.Is(err, provider.ErrMalformed) {
		t.Fatalf("paid without amount: %v", err)
	}
}

func TestPitiSimulatedNotificationParses(t *testing.T) {
	now := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	base := provider.NewPiti(provider.PitiConfig{Code: provider.PitiCode, APIKey: testKey, WebhookSecret: testSecret, Now: func() time.Time { return now }})
	bp, _ := base.ForAccount(provider.Account{MerchantRef: "mch_a"})
	h, body, err := bp.(provider.Simulable).SimulateNotification(provider.SimulatedEvent{EventID: "evt_sim", ProviderRef: "pay_1", Status: provider.StatusPaid, Amount: 9000, OccurredAt: now})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := bp.ParseWebhook(h, body)
	if err != nil || ev.ProviderRef != "pay_1" || ev.Amount != 9000 || ev.MerchantID != "mch_a" {
		t.Fatalf("simulated = %+v %v", ev, err)
	}
	if _, _, err := bp.(provider.Simulable).SimulateNotification(provider.SimulatedEvent{Status: provider.StatusFailed}); !errors.Is(err, provider.ErrUnsupported) {
		t.Fatalf("failed event: %v", err)
	}
}
