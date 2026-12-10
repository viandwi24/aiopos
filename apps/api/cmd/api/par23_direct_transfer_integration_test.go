//go:build integration

package main

// PAR-23: a transfer between outlets of one business sent and received in one step.

import (
	"context"
	"testing"

	"github.com/google/uuid"

	stockapi "pos/api/internal/core/stock/api"
)

func TestDirectTransferSendsAndReceivesInOneStep(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	from, to := w.a.outlet, w.a.otherOutlet
	owner := ownerActor(w.owner)
	biz := w.a.biz
	if _, err := w.svc.Adjust(ctx, biz, stockapi.Adjustment{ID: uuid.New(), OutletID: from, VariantID: w.a.coffee, QtyDelta: "20", Reason: "received"}, owner); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if _, err := w.svc.CreateTransfer(ctx, biz, stockapi.TransferInput{ID: id, FromOutletID: from, ToOutletID: to, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "12.5")}}, nil, owner); err != nil {
		t.Fatal(err)
	}
	// Both ends must be in the caller's scope.
	if _, err := w.svc.SendReceiveTransfer(ctx, biz, id, []uuid.UUID{from}, owner); codeOf(err) != "outlet_out_of_scope" {
		t.Fatalf("one end only: %v", err)
	}
	if n := w.movements(t, "transfer_out"); n != 0 {
		t.Fatalf("refused call wrote %d movements", n)
	}
	got, err := w.svc.SendReceiveTransfer(ctx, biz, id, nil, owner)
	if err != nil || got.Status != "received" || got.Number != "TRF-00001" || len(got.Receipts) != 1 {
		t.Fatalf("direct: %+v %v", got, err)
	}
	if w.balance(t, from, w.a.coffee) != "7.5" || w.balance(t, to, w.a.coffee) != "12.5" {
		t.Fatalf("balances source %s destination %s", w.balance(t, from, w.a.coffee), w.balance(t, to, w.a.coffee))
	}
	// Resending writes nothing twice.
	if again, err := w.svc.SendReceiveTransfer(ctx, biz, id, nil, owner); err != nil || again.Status != "received" {
		t.Fatalf("resend: %+v %v", again, err)
	}
	if n := w.count(t, biz, `select count(*) from stock_movements where business_id = $1 and ref_type = 'transfer' and ref_id = $2`, biz, id); n != 2 {
		t.Fatalf("%d movements, want 2", n)
	}
	// The audit trail has the two usual entries and the direct marker.
	for action, want := range map[string]int{"stock.transfer_sent": 1, "stock.transfer_received": 1, "stock.transfer_direct": 1} {
		if n := w.count(t, biz, `select count(*) from audit_log where business_id = $1 and action = $2 and target_id = $3`, biz, action, id); n != want {
			t.Fatalf("%s: %d entries, want %d", action, n, want)
		}
	}
	// A cancelled draft cannot be sent this way; another business sees nothing.
	d := uuid.New()
	if _, err := w.svc.CreateTransfer(ctx, biz, stockapi.TransferInput{ID: d, FromOutletID: to, ToOutletID: from, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "1")}}, nil, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.CancelTransfer(ctx, biz, d, nil, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SendReceiveTransfer(ctx, biz, d, nil, owner); codeOf(err) != "transfer_not_draft" {
		t.Fatalf("cancelled: %v", err)
	}
	if _, err := w.svc.SendReceiveTransfer(ctx, w.b.biz, id, nil, stockapi.Actor{}); codeOf(err) != "not_found" {
		t.Fatalf("other business: %v", err)
	}
}
