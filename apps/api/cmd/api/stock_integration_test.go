//go:build integration

package main

// CORE-28 and CORE-29 (docs/specs/stock.md): stock moves with sales, voids and refunds through the
// outbox subscription main.go wires, exactly once per source line; adjustments and stock counts
// from the admin and the device; isolation between businesses. Real Postgres as pos_app.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

type stockWorld struct {
	*cashWorld
	found *foundation
	svc   *stock.Service
}

func newStockWorld(t *testing.T) *stockWorld {
	t.Helper()
	c := newCashWorld(t)
	found, err := newFoundation(tenant.New(c.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return &stockWorld{cashWorld: c, found: found, svc: stock.New(tenant.New(c.d.App))}
}

func (w *stockWorld) settle(t *testing.T) {
	t.Helper()
	settle(t, w.found, w.d.Owner, w.a.biz, w.b.biz)
}

// onHand is the balance of a variant in the device's outlet, "" when there is none.
func (w *stockWorld) onHand(t *testing.T, variant uuid.UUID) string {
	t.Helper()
	lv, _, err := w.svc.Levels(context.Background(), w.a.biz, stockapi.LevelQuery{Outlets: []uuid.UUID{w.a.outlet}, VariantID: &variant})
	if err != nil || len(lv) != 1 {
		t.Fatalf("level of %s: %v %v", variant, lv, err)
	}
	return lv[0].OnHand
}

func (w *stockWorld) movements(t *testing.T, reason string) int {
	t.Helper()
	return w.count(t, w.a.biz, `select count(*) from stock_movements where business_id = $1 and reason = $2`, w.a.biz, reason)
}

func ownerActor(id uuid.UUID) stockapi.Actor {
	return stockapi.Actor{MembershipID: uuid.NullUUID{UUID: id, Valid: true}}
}

func TestStockFollowsSalesAndRefundsExactlyOnce(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	shift := w.open(t, w.cashier, 100000)
	s := w.mixedSale(t, shift, time.Now().Add(-time.Hour))
	coffeeLine, teaLine := s.lines[0]["id"].(uuid.UUID), s.lines[1]["id"].(uuid.UUID)
	w.settle(t)

	// Nothing was in stock: the sale is not blocked, the stock goes below zero and is flagged.
	if got := w.onHand(t, w.a.coffee); got != "-2" {
		t.Fatalf("coffee on hand %s, want -2", got)
	}
	if got := w.onHand(t, w.a.tea); got != "-1" {
		t.Fatalf("tea on hand %s, want -1", got)
	}
	if n := w.movements(t, "sale"); n != 2 {
		t.Fatalf("%d sale movements, want 2", n)
	}
	if n := w.events(t, "stock.low"); n != 2 {
		t.Fatalf("%d stock.low events, want 2 (each variant went negative once)", n)
	}
	alerts, _, err := w.svc.Levels(ctx, w.a.biz, stockapi.LevelQuery{AlertsOnly: true})
	if err != nil || len(alerts) != 2 || !alerts[0].Negative {
		t.Fatalf("alerts %v %v", alerts, err)
	}

	// The same order.paid delivered again (at-least-once) moves nothing.
	raw, _ := json.Marshal(map[string]any{"order_id": s.id()})
	again := events.Event{ID: uuid.New(), Type: "order.paid", BusinessID: w.a.biz, OccurredAt: time.Now(), Payload: raw}
	if err := tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return stock.Subscription().Handle(ctx, tx, again)
	}); err != nil {
		t.Fatal(err)
	}
	if got := w.onHand(t, w.a.coffee); got != "-2" || w.movements(t, "sale") != 2 {
		t.Fatalf("redelivery moved stock: coffee %s", got)
	}

	// History: who, why and which receipt.
	hist, _, err := w.svc.Movements(ctx, w.a.biz, stockapi.MovementQuery{VariantID: &w.a.coffee})
	if err != nil || len(hist) != 1 {
		t.Fatalf("history %v %v", hist, err)
	}
	if h := hist[0]; h.Reason != "sale" || h.QtyDelta != "-2" || h.ActorName != "Sari" || h.RefNumber != s.order["number"] || h.RefType != "order" ||
		h.RefLineID == nil || *h.RefLineID != coffeeLine || h.DeviceName != "Kasir" {
		t.Fatalf("history row %+v", h)
	}

	// One coffee comes back to the shelf (restock on by default); the tea is damaged (restock off).
	want(t, w.closeShift(t, w.owner, shift, 120000, ""), syncapi.Applied, "")
	today := w.open(t, w.cashier, 50000)
	want(t, w.send(t, "refund.create", w.cashier, w.supervisor, refundBody(s.id(), today, "returned", 16650,
		[]map[string]any{rline(coffeeLine, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	damaged := refundBody(s.id(), today, "returned", 22200, []map[string]any{rline(teaLine, "1")}, rpay("card", 22200))
	damaged["refund"].(map[string]any)["restock"] = false
	want(t, w.send(t, "refund.create", w.cashier, w.supervisor, damaged), syncapi.Applied, "")
	w.settle(t)
	if got := w.onHand(t, w.a.coffee); got != "-1" {
		t.Fatalf("coffee after refund %s, want -1", got)
	}
	if got := w.onHand(t, w.a.tea); got != "-1" {
		t.Fatalf("tea after a refund without restock %s, want -1", got)
	}
	if n := w.movements(t, "refund"); n != 1 {
		t.Fatalf("%d refund movements, want 1", n)
	}

	// The ledger cannot be rewritten (ADR-0008).
	if err := tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update stock_movements set qty_delta = 5 where business_id = $1`, w.a.biz)
		return err
	}); err == nil {
		t.Fatal("a stock movement was updated")
	}
}

func TestUntrackedProductsDoNotMove(t *testing.T) {
	w := newStockWorld(t)
	w.exec(t, w.a.biz, `update products set track_stock = false where business_id = $1`, w.a.biz)
	shift := w.open(t, w.cashier, 100000)
	w.mixedSale(t, shift, time.Now().Add(-time.Hour))
	w.settle(t)
	if n := w.count(t, w.a.biz, `select count(*) from stock_movements where business_id = $1`, w.a.biz); n != 0 {
		t.Fatalf("%d movements for untracked products", n)
	}
	_, err := w.svc.Adjust(context.Background(), w.a.biz, stockapi.Adjustment{ID: uuid.New(), OutletID: w.a.outlet, VariantID: w.a.coffee,
		QtyDelta: "1", Reason: stockapi.AdjustReceived}, ownerActor(w.owner))
	if err == nil || !strings.Contains(err.Error(), "variant_not_tracked") {
		t.Fatalf("adjusting an untracked product: %v", err)
	}
}

func TestAdjustmentAndOpname(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	by := ownerActor(w.owner)
	adj := stockapi.Adjustment{ID: uuid.New(), OutletID: w.a.outlet, VariantID: w.a.coffee, QtyDelta: "10", Reason: stockapi.AdjustReceived, Note: "Kiriman"}
	m, err := w.svc.Adjust(ctx, w.a.biz, adj, by)
	if err != nil || m.Reason != "adjustment_in" || m.AdjustReason != "received" || m.QtyDelta != "10" || m.ActorName != "Pemilik" {
		t.Fatalf("adjust %+v %v", m, err)
	}
	if _, err := w.svc.Adjust(ctx, w.a.biz, adj, by); err != nil { // the same request again
		t.Fatalf("resend: %v", err)
	}
	other := adj
	other.QtyDelta = "3"
	if _, err := w.svc.Adjust(ctx, w.a.biz, other, by); err == nil || !strings.Contains(err.Error(), "movement_id_taken") {
		t.Fatalf("same id, other content: %v", err)
	}
	bad := stockapi.Adjustment{ID: uuid.New(), OutletID: w.a.outlet, VariantID: w.a.coffee, QtyDelta: "2", Reason: stockapi.AdjustDamaged}
	if _, err := w.svc.Adjust(ctx, w.a.biz, bad, by); err == nil || !strings.Contains(err.Error(), "validation_failed") {
		t.Fatalf("damaged that adds: %v", err)
	}
	if got := w.onHand(t, w.a.coffee); got != "10" {
		t.Fatalf("after adjustment %s", got)
	}

	// Warning level (CORE-28 rule 4).
	five := "5"
	if v, err := w.svc.SetMinStock(ctx, w.a.biz, w.a.coffee, &five, by); err != nil || v == nil || *v != "5" {
		t.Fatalf("min stock %v %v", v, err)
	}

	// Opname: start, count 7, a sale of 2 after the start, finish. The difference is against the
	// stock at the start (10): one opname movement of -3, and the balance is 7 - 2 = 5.
	countID := uuid.New()
	c, err := w.svc.StartCount(ctx, w.a.biz, countID, w.a.outlet, "Akhir bulan", by)
	if err != nil || c.Status != "draft" {
		t.Fatalf("start %+v %v", c, err)
	}
	if _, err := w.svc.StartCount(ctx, w.a.biz, uuid.New(), w.a.outlet, "", by); err == nil || !strings.Contains(err.Error(), "count_in_progress") {
		t.Fatalf("second draft: %v", err)
	}
	seven := "7"
	c, err = w.svc.SetCountLines(ctx, w.a.biz, countID, []stockapi.CountLineInput{{VariantID: w.a.coffee, CountedQty: &seven}}, nil, by)
	if err != nil || len(c.Lines) != 1 || c.Lines[0].SystemQty != "10" || c.Lines[0].Difference != "-3" {
		t.Fatalf("lines %+v %v", c, err)
	}
	shift := w.open(t, w.cashier, 100000)
	time.Sleep(10 * time.Millisecond)
	s := w.a.sale()
	at := time.Now().UTC().Format(time.RFC3339Nano)
	s.order["shift_id"], s.order["created_at"], s.order["closed_at"] = shift, at, at
	s.payments[0]["shift_id"] = shift
	s.lines = s.lines[:1] // 2 x coffee
	s.order["subtotal"], s.order["tax_total"], s.order["total"], s.order["paid_total"] = 30000, 3300, 33300, 33300
	s.payments[0]["amount"], s.payments[0]["change_due"] = 33300, 26700
	want(t, w.push(t, w.a, w.cashier, s), syncapi.Applied, "")
	w.settle(t)
	if got := w.onHand(t, w.a.coffee); got != "8" {
		t.Fatalf("after the sale during the count %s", got)
	}
	c, err = w.svc.FinishCount(ctx, w.a.biz, countID, nil, by)
	if err != nil || c.Status != "completed" || c.Lines[0].Difference != "-3" || c.ClosedByName != "Pemilik" {
		t.Fatalf("finish %+v %v", c, err)
	}
	if _, err := w.svc.FinishCount(ctx, w.a.biz, countID, nil, by); err != nil {
		t.Fatalf("finish again: %v", err)
	}
	if got := w.onHand(t, w.a.coffee); got != "5" {
		t.Fatalf("after opname %s, want 5", got)
	}
	if n := w.movements(t, "opname"); n != 1 {
		t.Fatalf("%d opname movements, want 1", n)
	}
	if _, err := w.svc.SetCountLines(ctx, w.a.biz, countID, []stockapi.CountLineInput{{VariantID: w.a.coffee, CountedQty: &seven}}, nil, by); err == nil ||
		!strings.Contains(err.Error(), "count_closed") {
		t.Fatalf("changing a finished count: %v", err)
	}
	// 5 is at the warning level: listed as low.
	low, _, err := w.svc.Levels(ctx, w.a.biz, stockapi.LevelQuery{AlertsOnly: true, VariantID: &w.a.coffee, Outlets: []uuid.UUID{w.a.outlet}})
	if err != nil || len(low) != 1 || !low[0].Low {
		t.Fatalf("low %v %v", low, err)
	}

	// A count outside the caller's outlets is not found; another business sees nothing of this one.
	if _, err := w.svc.Count(ctx, w.a.biz, countID, []uuid.UUID{w.a.otherOutlet}); err == nil {
		t.Fatal("count read outside the scope")
	}
	if _, err := w.svc.Count(ctx, w.b.biz, countID, nil); err == nil {
		t.Fatal("count read by another business")
	}
	if hist, _, err := w.svc.Movements(ctx, w.b.biz, stockapi.MovementQuery{}); err != nil || len(hist) != 0 {
		t.Fatalf("another business sees %d movements (%v)", len(hist), err)
	}
	if _, err := w.svc.Adjust(ctx, w.b.biz, stockapi.Adjustment{ID: uuid.New(), OutletID: w.b.outlet, VariantID: w.a.coffee, QtyDelta: "1",
		Reason: stockapi.AdjustCorrection}, ownerActor(w.b.cashier)); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Fatalf("adjusting another business's variant: %v", err)
	}

	// A cancelled count moves nothing.
	c2 := uuid.New()
	if _, err := w.svc.StartCount(ctx, w.a.biz, c2, w.a.outlet, "", by); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SetCountLines(ctx, w.a.biz, c2, []stockapi.CountLineInput{{VariantID: w.a.coffee, CountedQty: &seven}}, nil, by); err != nil {
		t.Fatal(err)
	}
	if c, err := w.svc.CancelCount(ctx, w.a.biz, c2, nil, by); err != nil || c.Status != "cancelled" {
		t.Fatalf("cancel %+v %v", c, err)
	}
	if got := w.onHand(t, w.a.coffee); got != "5" {
		t.Fatalf("after a cancelled count %s", got)
	}
}

func TestStockAdjustFromTheDevice(t *testing.T) {
	w := newStockWorld(t)
	id := uuid.New()
	payload := map[string]any{"id": id, "variant_id": w.a.tea, "qty_delta": "-1.5", "reason": "lost", "note": "Hilang",
		"created_at": time.Now().Add(-time.Minute).UTC()}
	// A cashier has no stock.adjust: refused without a supervisor's approval.
	want(t, w.send(t, stockapi.MutationStockAdjust, w.cashier, uuid.Nil, payload), syncapi.Rejected, "approval_required")
	res, m := w.sendAs(t, uuid.New(), stockapi.MutationStockAdjust, w.cashier, w.supervisor, payload)
	want(t, res, syncapi.Applied, "")
	// The same mutation again is a duplicate; the same movement in a new mutation writes nothing.
	res, _ = w.sendAs(t, m.ID, stockapi.MutationStockAdjust, w.cashier, w.supervisor, payload)
	want(t, res, syncapi.Duplicate, "")
	want(t, w.send(t, stockapi.MutationStockAdjust, w.supervisor, uuid.Nil, payload), syncapi.Applied, "")
	if got := w.onHand(t, w.a.tea); got != "-1.5" {
		t.Fatalf("tea %s, want -1.5", got)
	}
	payload["id"], payload["reason"] = uuid.New(), "received"
	want(t, w.send(t, stockapi.MutationStockAdjust, w.supervisor, uuid.Nil, payload), syncapi.Rejected, "invalid_payload")
	payload["variant_id"], payload["qty_delta"] = uuid.New(), "1"
	want(t, w.send(t, stockapi.MutationStockAdjust, w.supervisor, uuid.Nil, payload), syncapi.Rejected, "unknown_variant")
	hist, _, err := w.svc.Movements(context.Background(), w.a.biz, stockapi.MovementQuery{VariantID: &w.a.tea})
	if err != nil || len(hist) != 1 || hist[0].Reason != "adjustment_out" || hist[0].AdjustReason != "lost" || hist[0].DeviceName != "Kasir" {
		t.Fatalf("history %+v %v", hist, err)
	}
}

// A sale made offline before a count started but synced after the count was finished: the shelf
// the count saw already lacked the goods, so the opname movement took the sale into account. The
// late sale movement is kept (append-only) and cancelled by one opname_late_sync movement, so the
// balance is the physical count, not the sale subtracted twice (docs/specs/stock.md).
func TestLateSaleAfterFinishedCountIsNotCountedTwice(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	by := ownerActor(w.owner)
	if _, err := w.svc.Adjust(ctx, w.a.biz, stockapi.Adjustment{ID: uuid.New(), OutletID: w.a.outlet, VariantID: w.a.coffee,
		QtyDelta: "10", Reason: stockapi.AdjustReceived}, by); err != nil {
		t.Fatal(err)
	}
	shift := w.open(t, w.cashier, 100000)
	time.Sleep(10 * time.Millisecond)
	soldAt := time.Now().UTC() // the tablet sells 2 coffee offline
	time.Sleep(10 * time.Millisecond)

	// The count starts and finishes before the tablet syncs: 8 on the shelf, the ledger says 10.
	countID := uuid.New()
	if _, err := w.svc.StartCount(ctx, w.a.biz, countID, w.a.outlet, "", by); err != nil {
		t.Fatal(err)
	}
	eight := "8"
	if _, err := w.svc.SetCountLines(ctx, w.a.biz, countID, []stockapi.CountLineInput{{VariantID: w.a.coffee, CountedQty: &eight}}, nil, by); err != nil {
		t.Fatal(err)
	}
	if c, err := w.svc.FinishCount(ctx, w.a.biz, countID, nil, by); err != nil || c.Lines[0].Difference != "-2" {
		t.Fatalf("finish %+v %v", c, err)
	}
	if got := w.onHand(t, w.a.coffee); got != "8" {
		t.Fatalf("after the count %s, want 8", got)
	}

	// Now the sale arrives, dated before the count started.
	s := w.a.sale()
	at := soldAt.Format(time.RFC3339Nano)
	s.order["shift_id"], s.order["created_at"], s.order["closed_at"] = shift, at, at
	s.payments[0]["shift_id"] = shift
	s.lines = s.lines[:1] // 2 x coffee
	s.order["subtotal"], s.order["tax_total"], s.order["total"], s.order["paid_total"] = 30000, 3300, 33300, 33300
	s.payments[0]["amount"], s.payments[0]["change_due"] = 33300, 26700
	if r := w.push(t, w.a, w.cashier, s); r.Outcome == syncapi.Rejected {
		t.Fatalf("sale rejected: %s", r.Code)
	}
	w.settle(t)
	if got := w.onHand(t, w.a.coffee); got != "8" {
		t.Fatalf("after the late sale %s, want 8 (the count already saw it)", got)
	}
	if n := w.movements(t, "sale"); n != 1 {
		t.Fatalf("%d sale movements, want 1 (kept in the ledger)", n)
	}
	if n := w.movements(t, stockapi.ReasonOpnameLateSync); n != 1 {
		t.Fatalf("%d opname_late_sync movements, want 1", n)
	}

	// Redelivered: nothing more.
	raw, _ := json.Marshal(map[string]any{"order_id": s.id()})
	again := events.Event{ID: uuid.New(), Type: "order.paid", BusinessID: w.a.biz, OccurredAt: soldAt, Payload: raw}
	if err := tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return stock.Subscription().Handle(ctx, tx, again)
	}); err != nil {
		t.Fatal(err)
	}
	if got := w.onHand(t, w.a.coffee); got != "8" || w.movements(t, stockapi.ReasonOpnameLateSync) != 1 {
		t.Fatalf("redelivery: coffee %s", got)
	}

	// History shows both: the sale and its cancellation, pointing at the count and the sale movement.
	hist, _, err := w.svc.Movements(ctx, w.a.biz, stockapi.MovementQuery{VariantID: &w.a.coffee, Reason: stockapi.ReasonOpnameLateSync})
	if err != nil || len(hist) != 1 {
		t.Fatalf("history %v %v", hist, err)
	}
	sales, _, err := w.svc.Movements(ctx, w.a.biz, stockapi.MovementQuery{VariantID: &w.a.coffee, Reason: stockapi.ReasonSale})
	if err != nil || len(sales) != 1 {
		t.Fatalf("sale history %v %v", sales, err)
	}
	if h := hist[0]; h.QtyDelta != "2" || h.RefType != "stock_count" || h.RefID == nil || *h.RefID != countID ||
		h.RefLineID == nil || *h.RefLineID != sales[0].ID || h.Note == "" {
		t.Fatalf("late sync row %+v", h)
	}

	// A sale made after the count started is not cancelled: it happened after the shelf was counted.
	s2 := w.a.sale()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	s2.order["shift_id"], s2.order["created_at"], s2.order["closed_at"] = shift, now, now
	s2.payments[0]["shift_id"] = shift
	s2.lines = s2.lines[:1]
	s2.order["subtotal"], s2.order["tax_total"], s2.order["total"], s2.order["paid_total"] = 30000, 3300, 33300, 33300
	s2.payments[0]["amount"], s2.payments[0]["change_due"] = 33300, 26700
	want(t, w.push(t, w.a, w.cashier, s2), syncapi.Applied, "")
	w.settle(t)
	if got := w.onHand(t, w.a.coffee); got != "6" || w.movements(t, stockapi.ReasonOpnameLateSync) != 1 {
		t.Fatalf("after a sale during/after the count %s", got)
	}
}
