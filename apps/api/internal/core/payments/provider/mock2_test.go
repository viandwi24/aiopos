package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMock2VerifiesItsOwnSignatureScheme(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m2 := Mock2{Secret: []byte("mock2-secret-0123456789"), Now: func() time.Time { return now }}
	ev := SimulatedEvent{EventID: "e1", ProviderRef: "M2-abc", Status: StatusPaid, Amount: 10000, Fee: 700, OccurredAt: now, SignedAt: now}
	h, body, err := m2.SimulateNotification(ev)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m2.ParseWebhook(h, body)
	if err != nil || got.Status != StatusPaid || got.Amount != 10000 || got.ProviderRef != "M2-abc" || got.EventID != "e1" {
		t.Fatalf("parse: %+v %v", got, err)
	}
	// The mock scheme is not accepted, nor a body changed after signing, nor another secret.
	mk := Mock{Secret: []byte("mock2-secret-0123456789"), Now: func() time.Time { return now }}
	mh := http.Header{MockSignatureHeader: []string{mk.Sign(body, now)}}
	if _, err := m2.ParseWebhook(mh, body); !errors.Is(err, ErrSignature) {
		t.Fatalf("mock scheme: %v", err)
	}
	if _, err := m2.ParseWebhook(h, append(body[:len(body)-1:len(body)-1], ' ', '}')); !errors.Is(err, ErrSignature) {
		t.Fatalf("changed body: %v", err)
	}
	if _, err := (Mock2{Secret: []byte("another-secret-0123456789"), Now: m2.Now}).ParseWebhook(h, body); !errors.Is(err, ErrSignature) {
		t.Fatalf("other secret: %v", err)
	}
	// And Mock does not accept mock2's scheme.
	if _, err := mk.ParseWebhook(h, body); !errors.Is(err, ErrSignature) {
		t.Fatalf("mock with mock2 headers: %v", err)
	}
	// A fee above the amount is not a notification.
	ev.Fee = 20000
	bh, bb, _ := m2.SimulateNotification(ev)
	if _, err := m2.ParseWebhook(bh, bb); !errors.Is(err, ErrMalformed) {
		t.Fatalf("fee above amount: %v", err)
	}
}

func TestClassifyAndSettlementFromLedger(t *testing.T) {
	if Classify(fmt.Errorf("x: %w", ErrRejected)) != OutcomeFailed || Classify(ErrNotConfigured) != OutcomeFailed ||
		Classify(context.DeadlineExceeded) != OutcomeUnknown || Classify(errors.New("boom")) != OutcomeUnknown {
		t.Fatal("classification: only a refusal or a missing configuration is a sure failure")
	}
	at := time.Date(2026, 12, 9, 17, 30, 0, 0, time.UTC) // 00:30 on the 10th in Asia/Jakarta
	m := Mock{Secret: []byte("x"), Ledger: func(context.Context, uuid.UUID) ([][]byte, error) {
		paid, _ := Mock{Secret: []byte("x")}.mockBody(MockNotification{EventID: "a", ProviderRef: "R1", Status: StatusPaid, Amount: 1000, Fee: 70, OccurredAt: at})
		failed, _ := Mock{}.mockBody(MockNotification{EventID: "b", ProviderRef: "R2", Status: StatusFailed, OccurredAt: at})
		return [][]byte{paid, failed, []byte("not json")}, nil
	}}
	lines, err := m.FetchSettlement(context.Background(), SettlementRequest{From: at.Add(-time.Hour), To: at.Add(time.Hour)})
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines: %+v %v", lines, err)
	}
	l := lines[0]
	if l.Gross != 1000 || l.Fee != 70 || l.Net != 930 || l.SettlementDate.Format(time.DateOnly) != "2026-12-11" {
		t.Fatalf("line: %+v", l) // the payment is on the 10th in Jakarta, the mock pays out a day later
	}
	if out, _ := m.FetchSettlement(context.Background(), SettlementRequest{From: at.Add(time.Hour), To: at.Add(2 * time.Hour)}); len(out) != 0 {
		t.Fatal("a payment outside the window was listed")
	}
	if _, err := (Mock{}).FetchSettlement(context.Background(), SettlementRequest{}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("no ledger: %v", err)
	}
}

func (m Mock) mockBody(n MockNotification) ([]byte, error) {
	_, b, err := m.SimulateNotification(SimulatedEvent{EventID: n.EventID, ProviderRef: n.ProviderRef, Status: n.Status, Amount: n.Amount,
		Fee: n.Fee, OccurredAt: n.OccurredAt, SignedAt: n.OccurredAt})
	return b, err
}

func TestMocksCancelLeavesTombstoneAgainstLateCreate(t *testing.T) {
	id := uuid.New()
	req := ChargeRequest{IntentID: id, Amount: 1000, ExpiresAt: time.Now().Add(time.Minute)}
	for _, p := range []interface {
		Provider
		RefDeriver
	}{Mock{Secret: []byte("x"), Tombs: &Tombstones{}}, Mock2{Secret: []byte("x"), Tombs: &Tombstones{}}} {
		if !p.Capabilities().CancelTombstone {
			t.Fatalf("%s must promise the tombstone", p.Code())
		}
		// Cancel before the create ever arrived (the timed-out request is still in flight)...
		if err := p.CancelCharge(context.Background(), p.ChargeRef(id)); err != nil {
			t.Fatal(err)
		}
		// ...and the late create is refused, as a sure failure.
		if _, err := p.CreateCharge(context.Background(), req); !errors.Is(err, ErrRejected) {
			t.Fatalf("%s: late create after cancel: %v", p.Code(), err)
		}
		if _, err := p.CreateCharge(context.Background(), ChargeRequest{IntentID: uuid.New(), Amount: 1000}); err != nil {
			t.Fatalf("%s: another intent: %v", p.Code(), err)
		}
	}
	if (Mock{}).Capabilities().CancelTombstone || (Mock2{}).Capabilities().CancelTombstone {
		t.Fatal("without tombstone memory the capability must be off")
	}
}
