//go:build integration

package main

// Open bills (CORE-14), split bill (CORE-15), partial payments, holds and the live stream (US-144),
// through core/sync and the handlers main.go registers, over real Postgres as pos_app.

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sales"
	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/money"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

// k2 is a second tablet in the outlet of sh, with its own drawer and open shift.
type k2 struct {
	id, shift uuid.UUID
}

func (w *salesWorld) secondTablet(t *testing.T, sh tenantShop) k2 {
	t.Helper()
	k := k2{id: uuid.New(), shift: uuid.New()}
	drawer := uuid.New()
	w.exec(t, sh.biz, `insert into devices (id, business_id, outlet_id, code, name, platform, token_hash, paired_by)
		values ($1, $2, $3, 'K2', 'Kasir 2', 'web', $4, $5)`, k.id, sh.biz, sh.outlet, uuid.NewString(), sh.cashier)
	w.exec(t, sh.biz, `insert into cash_drawers (id, business_id, outlet_id, name, device_id) values ($1, $2, $3, 'Laci 2', $4)`, drawer, sh.biz, sh.outlet, k.id)
	w.exec(t, sh.biz, `insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, opened_by, opened_at, opening_cash)
		values ($1, $2, $3, $4, $5, $6, now(), 0)`, k.shift, sh.biz, sh.outlet, drawer, k.id, sh.cashier)
	return k
}

func devOf(sh tenantShop, device uuid.UUID) syncapi.Device {
	return syncapi.Device{BusinessID: sh.biz, OutletID: sh.outlet, ID: device, Role: syncapi.RoleCashier}
}

// mut pushes one mutation of any type from a device; at is the mutation's created_at.
func (w *salesWorld) mut(t *testing.T, d syncapi.Device, typ string, payload any, at time.Time) syncapi.Result {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	w.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: w.seq, Type: typ, CreatedAt: at, ActorID: w.a.cashier, Payload: raw}
	res, _, err := w.svc.Push(context.Background(), d, []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push %s: %v %v", typ, res, err)
	}
	return res[0]
}

func line(variant uuid.UUID, name string, qty string, price int64, at time.Time) map[string]any {
	return map[string]any{"id": uuid.New(), "variant_id": variant, "product_name": name, "qty": json.Number(qty), "unit_price": price, "created_at": at}
}

// openBill is order.save_open for "Meja 7": 2 coffee (Rp15.000) and 1 tea (Rp20.000), takeaway,
// tax 11% on top: Rp55.500.
func openBill(sh tenantShop, orderType string, at time.Time) (uuid.UUID, map[string]any) {
	id := uuid.New()
	return id, map[string]any{
		"order": map[string]any{
			"id": id, "number": fmt.Sprintf("KMG-K1-261209-%04d", id.ID()%9000+1), "label": "Meja 7", "order_type": orderType,
			"tax_rate_bp": 1100, "tax_inclusive": false, "tax_includes_service": false, "service_charge_bp": 500,
			"service_order_types": []string{"dine_in"}, "rounding_mode": "none", "rounding_unit": 0,
			"created_by": sh.cashier, "created_at": at,
		},
		"lines": []map[string]any{line(sh.coffee, "Kopi", "2", 15000, at), line(sh.tea, "Teh", "1", 20000, at)},
	}
}

type openOrderData struct {
	ID             uuid.UUID `json:"id"`
	Number         string    `json:"number"`
	Label          string    `json:"label"`
	Total          int64     `json:"total"`
	PaidTotal      int64     `json:"paid_total"`
	RoundingAdjust int64     `json:"rounding_adjust"`
	CarriedFrom    *uuid.UUID
	Claim          *struct {
		DeviceCode string `json:"device_code"`
	} `json:"claim"`
	Lines []struct {
		ID        uuid.UUID       `json:"id"`
		VariantID uuid.UUID       `json:"variant_id"`
		Qty       json.RawMessage `json:"qty"`
		UnitPrice int64           `json:"unit_price"`
		Net       int64           `json:"net"`
	} `json:"lines"`
}

// pullOpen pulls everything from cursor 0 for a device and returns the latest state of each
// open_order (nil for an archived one).
func (w *salesWorld) pullOpen(t *testing.T, d syncapi.Device) map[uuid.UUID]*openOrderData {
	t.Helper()
	out := map[uuid.UUID]*openOrderData{}
	cursor := int64(0)
	for {
		page, err := w.svc.Pull(context.Background(), d, cursor, 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Changes {
			if c.Entity != "open_order" {
				continue
			}
			if c.Op == "archive" {
				out[c.EntityID] = nil
				continue
			}
			var o openOrderData
			if err := json.Unmarshal(c.Data, &o); err != nil {
				t.Fatal(err)
			}
			out[c.EntityID] = &o
		}
		cursor = page.Cursor
		if !page.HasMore {
			return out
		}
	}
}

func newOpenBillWorld(t *testing.T) (*salesWorld, k2) {
	w := newSalesWorld(t)
	registerSyncEntities(w.svc)
	return w, w.secondTablet(t, w.a)
}

func TestOpenBillIsSharedWithTheOutlet(t *testing.T) {
	w, k := newOpenBillWorld(t)
	at := time.Now().UTC().Add(-time.Minute)
	id, p := openBill(w.a, "takeaway", at)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, at), syncapi.Applied, "")

	got := w.pullOpen(t, devOf(w.a, k.id))[id]
	if got == nil || got.Label != "Meja 7" || got.Total != 55500 || len(got.Lines) != 2 {
		t.Fatalf("K2 sees %+v", got)
	}
	// Saved again in another mutation: nothing doubles.
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, at), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from order_lines where order_id = $1`, id); n != 2 {
		t.Fatalf("%d lines after a resend", n)
	}
	// The other business sees nothing of it (RLS), even with the id.
	if got := w.pullOpen(t, w.b.dev())[id]; got != nil {
		t.Fatal("another business pulled the bill")
	}
	if err := tenant.New(w.d.App).Tx(context.Background(), w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select (select count(*) from orders where id = $1) + (select count(*) from order_line_changes where order_id = $1)`, id).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Error("another business reads the bill as pos_app")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A save without label is refused.
	_, bad := openBill(w.a, "takeaway", at)
	bad["order"].(map[string]any)["label"] = " "
	want(t, w.mut(t, w.a.dev(), "order.save_open", bad, at), syncapi.Rejected, "invalid_payload")
}

func TestOfflineChangesOfTwoTabletsMerge(t *testing.T) {
	w, k := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	coffee := p["lines"].([]map[string]any)[0]["id"].(uuid.UUID)

	// Both add a line offline: both lines end up in the bill.
	a := line(w.a.tea, "Teh", "1", 20000, t0.Add(time.Minute))
	b := line(w.a.coffee, "Kopi", "1", 15000, t0.Add(time.Minute))
	want(t, w.mut(t, w.a.dev(), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{map[string]any{"op": "add", "line": a}}}, t0.Add(time.Minute)), syncapi.Applied, "")
	want(t, w.mut(t, devOf(w.a, k.id), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{map[string]any{"op": "add", "line": b}}}, t0.Add(time.Minute)), syncapi.Applied, "")

	// Both change the coffee's quantity: K2's later change arrives first; K1's older one is stale.
	r := w.mut(t, devOf(w.a, k.id), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{
		map[string]any{"op": "qty", "line_id": coffee, "qty": "3", "at": t0.Add(3 * time.Minute)}}}, t0.Add(3*time.Minute))
	want(t, r, syncapi.Applied, "")
	r = w.mut(t, w.a.dev(), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{
		map[string]any{"op": "qty", "line_id": coffee, "qty": "5", "at": t0.Add(2 * time.Minute)}}}, t0.Add(2*time.Minute))
	want(t, r, syncapi.Applied, "")
	if ids, _ := r.Answer["stale_line_ids"].([]uuid.UUID); len(ids) != 1 || ids[0] != coffee {
		t.Fatalf("K1 not told it lost: %v", r.Answer)
	}
	got := w.pullOpen(t, w.a.dev())[id]
	if got == nil || len(got.Lines) != 4 {
		t.Fatalf("bill %+v", got)
	}
	// 3 coffee + tea + tea + coffee = 45.000 + 40.000 + 15.000 = 100.000, +11% = 111.000
	if got.Total != 111000 {
		t.Fatalf("total %d", got.Total)
	}
	// Fewer of a saved item is a partial void: a reason, then the right order.line.void.
	want(t, w.mut(t, w.a.dev(), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{
		map[string]any{"op": "qty", "line_id": coffee, "qty": "1"}}}, time.Now().UTC()), syncapi.Rejected, "reason_required")
	want(t, w.mut(t, w.a.dev(), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{
		map[string]any{"op": "qty", "line_id": coffee, "qty": "1", "reason": "salah input"}}}, time.Now().UTC()), syncapi.Rejected, "approval_required")
	if n := w.count(t, w.a.biz, `select count(*) from order_line_changes where order_id = $1`, id); n < 4 {
		t.Fatalf("%d line changes recorded", n)
	}
}

// completeOf is the order.complete of an open bill as the paying tablet sees it, with the totals
// computed like the app does (tax 11% on top, service 5% for dine_in only), paid in cash exactly.
func completeOf(sh tenantShop, id uuid.UUID, number, orderType string, adjust int64, lines []map[string]any, shift uuid.UUID, at time.Time) map[string]any {
	in := money.OrderInput{TaxRateBP: 1100, ServiceChargeBP: 500, ServiceApplies: orderType == "dine_in", RoundingAdjust: adjust}
	for _, l := range lines {
		q, _ := l["qty"].(json.Number).Float64()
		in.Lines = append(in.Lines, money.LineInput{UnitPrice: l["unit_price"].(int64), QtyMilli: int64(q*1000 + 0.5)})
	}
	res := money.Compute(in)
	ls := make([]map[string]any, len(lines))
	for i, l := range lines {
		c := map[string]any{}
		for k, v := range l {
			c[k] = v
		}
		c["gross"], c["net"] = res.Lines[i].Gross, res.Lines[i].Net
		ls[i] = c
	}
	return map[string]any{
		"order": map[string]any{
			"id": id, "number": number, "order_type": orderType, "shift_id": shift, "tax_rate_bp": 1100, "tax_inclusive": false,
			"tax_includes_service": false, "service_charge_bp": 500, "service_order_types": []string{"dine_in"}, "rounding_mode": "none",
			"rounding_unit": 0, "subtotal": res.Subtotal, "service_charge_total": res.ServiceChargeTotal, "tax_total": res.TaxTotal,
			"rounding": res.Rounding, "total": res.Total, "created_by": sh.cashier, "created_at": at, "closed_at": at,
		},
		"lines":     ls,
		"discounts": []any{},
		"payments":  []any{map[string]any{"id": uuid.New(), "method_code": "cash", "amount": res.Total, "tendered": res.Total, "change_due": 0, "created_at": at}},
	}
}

func TestPayingAnOpenBillMovesLaterLines(t *testing.T) {
	w, k := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	number := p["order"].(map[string]any)["number"].(string)
	seen := p["lines"].([]map[string]any)

	// K2 adds a cake while K1 pays what it saw.
	cake := line(w.a.tea, "Kue", "1", 20000, t0.Add(time.Minute))
	want(t, w.mut(t, devOf(w.a, k.id), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{map[string]any{"op": "add", "line": cake}}}, t0.Add(time.Minute)), syncapi.Applied, "")
	pay := completeOf(w.a, id, number, "takeaway", 0, seen, w.a.shift, t0.Add(2*time.Minute))
	r := w.mut(t, w.a.dev(), "order.complete", pay, t0.Add(2*time.Minute))
	want(t, r, syncapi.NeedsReview, "added_after_paid")

	var status string
	var total, paid int64
	if err := w.d.Owner.QueryRow(context.Background(), `select status, total, paid_total from orders where id = $1`, id).Scan(&status, &total, &paid); err != nil {
		t.Fatal(err)
	}
	if status != "paid" || total != 55500 || paid != 55500 {
		t.Fatalf("paid bill %s %d %d", status, total, paid)
	}
	open := w.pullOpen(t, devOf(w.a, k.id))
	if open[id] != nil {
		t.Fatal("the paid bill is still open on K2")
	}
	var next *openOrderData
	for oid, o := range open {
		if o != nil && oid != id {
			next = o
		}
	}
	if next == nil || next.Label != "Meja 7" || len(next.Lines) != 1 || next.Lines[0].ID != cake["id"] || next.Total != 22200 {
		t.Fatalf("carried-over bill %+v", next)
	}
	// A line added even later (offline K2) lands in the same carried-over bill.
	late := line(w.a.coffee, "Kopi", "1", 15000, t0.Add(3*time.Minute))
	want(t, w.mut(t, devOf(w.a, k.id), "order.lines_changed", map[string]any{"order_id": id, "ops": []any{map[string]any{"op": "add", "line": late}}}, t0.Add(3*time.Minute)), syncapi.NeedsReview, "added_after_paid")
	if n := w.count(t, w.a.biz, `select count(*) from order_lines where order_id = $1`, next.ID); n != 2 {
		t.Fatalf("carried-over bill has %d lines", n)
	}
	// The same sale again: nothing more. A second payment from another tablet: kept and flagged.
	want(t, w.mut(t, w.a.dev(), "order.complete", pay, t0.Add(2*time.Minute)), syncapi.Applied, "")
	second := completeOf(w.a, id, number, "takeaway", 0, seen, k.shift, t0.Add(4*time.Minute))
	want(t, w.mut(t, devOf(w.a, k.id), "order.complete", second, t0.Add(4*time.Minute)), syncapi.NeedsReview, "double_payment")
	if err := w.d.Owner.QueryRow(context.Background(), `select paid_total from orders where id = $1`, id).Scan(&paid); err != nil || paid != 111000 {
		t.Fatalf("paid_total %d %v", paid, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from payments where order_id = $1 and shift_id = $2`, id, k.shift); n != 1 {
		t.Fatal("the second payment is not in K2's shift")
	}
}

func TestPartPaymentsAndSplit(t *testing.T) {
	w, k := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")

	// Bagi rata 3: the first person pays on K2; it goes into K2's shift.
	parts := money.SplitEqual(55500, 3)
	part := map[string]any{"id": uuid.New(), "method_code": "cash", "amount": parts[0], "tendered": 20000, "change_due": 20000 - parts[0]}
	want(t, w.mut(t, devOf(w.a, k.id), "order.add_payment", map[string]any{"order_id": id, "shift_id": k.shift, "payment": part}, t0.Add(time.Minute)), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from payments where order_id = $1 and shift_id = $2 and amount = $3`, id, k.shift, parts[0]); n != 1 {
		t.Fatal("part payment not in the shift of the paying tablet")
	}
	if got := w.pullOpen(t, w.a.dev())[id]; got == nil || got.PaidTotal != parts[0] {
		t.Fatalf("open bill after a part payment %+v", got)
	}
	// Paid in part: no split per item (CORE-15 rule 5).
	want(t, w.mut(t, w.a.dev(), "order.split", map[string]any{"order_id": id, "children": []any{}}, t0.Add(2*time.Minute)), syncapi.Rejected, "invalid_split")
	lines := p["lines"].([]map[string]any)
	split := map[string]any{"order_id": id, "children": []any{
		map[string]any{"id": uuid.New(), "number": "KMG-K1-261209-9001", "lines": []any{map[string]any{"id": uuid.New(), "source_line_id": lines[0]["id"], "qty": "2"}}},
		map[string]any{"id": uuid.New(), "number": "KMG-K1-261209-9002", "lines": []any{map[string]any{"id": uuid.New(), "source_line_id": lines[1]["id"], "qty": "1"}}},
	}}
	want(t, w.mut(t, w.a.dev(), "order.split", split, t0.Add(2*time.Minute)), syncapi.Rejected, "order_partially_paid")

	// The rest is paid with order.complete listing the earlier part again: taken once.
	pay := completeOf(w.a, id, p["order"].(map[string]any)["number"].(string), "takeaway", 0, lines, w.a.shift, t0.Add(3*time.Minute))
	pay["payments"] = []any{part, map[string]any{"id": uuid.New(), "method_code": "cash", "amount": parts[1] + parts[2], "tendered": parts[1] + parts[2], "change_due": 0}}
	want(t, w.mut(t, w.a.dev(), "order.complete", pay, t0.Add(3*time.Minute)), syncapi.Applied, "")
	var paid int64
	if err := w.d.Owner.QueryRow(context.Background(), `select paid_total from orders where id = $1 and status = 'paid'`, id).Scan(&paid); err != nil || paid != 55500 {
		t.Fatalf("paid %d %v", paid, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from payments where order_id = $1`, id); n != 2 {
		t.Fatalf("%d payments", n)
	}
}

func TestSplitPerItem(t *testing.T) {
	w, k := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	// Dine in: service 5% and tax 11% on the subtotal (not on service).
	id, p := openBill(w.a, "dine_in", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	lines := p["lines"].([]map[string]any)
	parentTotal := w.pullOpen(t, w.a.dev())[id].Total

	c1, c2 := uuid.New(), uuid.New()
	split := map[string]any{"order_id": id, "children": []any{
		map[string]any{"id": c1, "number": "KMG-K1-261209-9101", "lines": []any{
			map[string]any{"id": uuid.New(), "source_line_id": lines[0]["id"], "qty": "1"},
			map[string]any{"id": uuid.New(), "source_line_id": lines[1]["id"], "qty": "1"}}},
		map[string]any{"id": c2, "number": "KMG-K1-261209-9102", "lines": []any{
			map[string]any{"id": uuid.New(), "source_line_id": lines[0]["id"], "qty": "1"}}},
	}}
	// A view of the bill that misses a line is refused.
	bad := map[string]any{"order_id": id, "children": []any{
		map[string]any{"id": uuid.New(), "number": "X-1", "lines": []any{map[string]any{"id": uuid.New(), "source_line_id": lines[0]["id"], "qty": "2"}}},
		map[string]any{"id": uuid.New(), "number": "X-2", "lines": []any{map[string]any{"id": uuid.New(), "source_line_id": lines[0]["id"], "qty": "1"}}},
	}}
	want(t, w.mut(t, w.a.dev(), "order.split", bad, t0.Add(time.Minute)), syncapi.Rejected, "open_bill_changed")
	r := w.mut(t, w.a.dev(), "order.split", split, t0.Add(time.Minute))
	want(t, r, syncapi.Applied, "")
	want(t, w.mut(t, w.a.dev(), "order.split", split, t0.Add(time.Minute)), syncapi.Applied, "") // resend in another mutation

	open := w.pullOpen(t, devOf(w.a, k.id))
	if open[id] != nil || open[c1] == nil || open[c2] == nil {
		t.Fatalf("after split: parent %v, children %v %v", open[id], open[c1], open[c2])
	}
	if open[c1].Total+open[c2].Total != parentTotal {
		t.Fatalf("children %d + %d, parent %d", open[c1].Total, open[c2].Total, parentTotal)
	}
	// Each child is paid on its own, on any tablet, in that tablet's shift.
	for _, c := range []struct {
		id    uuid.UUID
		dev   syncapi.Device
		shift uuid.UUID
	}{{c1, w.a.dev(), w.a.shift}, {c2, devOf(w.a, k.id), k.shift}} {
		o := open[c.id]
		ls := make([]map[string]any, len(o.Lines))
		for i, l := range o.Lines {
			ls[i] = map[string]any{"id": l.ID, "variant_id": l.VariantID, "product_name": "x", "qty": json.Number(string(l.Qty)), "unit_price": l.UnitPrice}
		}
		pay := completeOf(w.a, c.id, o.Number, "dine_in", o.RoundingAdjust, ls, c.shift, t0.Add(2*time.Minute))
		want(t, w.mut(t, c.dev, "order.complete", pay, t0.Add(2*time.Minute)), syncapi.Applied, "")
		if n := w.count(t, w.a.biz, `select count(*) from payments where order_id = $1 and shift_id = $2`, c.id, c.shift); n != 1 {
			t.Fatalf("child %s not paid in its shift", c.id)
		}
	}
	// Reports count the children, never the parent.
	var sum int64
	if err := w.d.Owner.QueryRow(context.Background(), `select coalesce(sum(total), 0) from orders where business_id = $1 and status = 'paid'`, w.a.biz).Scan(&sum); err != nil || sum != parentTotal {
		t.Fatalf("paid sales %d, parent %d (%v)", sum, parentTotal, err)
	}
	var status string
	if err := w.d.Owner.QueryRow(context.Background(), `select status from orders where id = $1`, id).Scan(&status); err != nil || status != "split" {
		t.Fatalf("parent %s %v", status, err)
	}
}

func TestOpenBillHold(t *testing.T) {
	w, k := newOpenBillWorld(t)
	at := time.Now().UTC().Add(-time.Minute)
	id, p := openBill(w.a, "takeaway", at)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, at), syncapi.Applied, "")
	svc := sales.NewOpenOrders(tenant.New(w.d.App))
	ctx := context.Background()

	c, err := svc.Claim(ctx, w.a.dev(), id)
	if err != nil || !c.Granted || c.DeviceCode != "K1" {
		t.Fatalf("K1 claim %+v %v", c, err)
	}
	c, err = svc.Claim(ctx, devOf(w.a, k.id), id)
	if err != nil || c.Granted || c.DeviceCode != "K1" {
		t.Fatalf("K2 claim %+v %v", c, err)
	}
	if got := w.pullOpen(t, devOf(w.a, k.id))[id]; got == nil || got.Claim == nil || got.Claim.DeviceCode != "K1" {
		t.Fatalf("K2 does not see who holds it: %+v", got)
	}
	if err := svc.Release(ctx, w.a.dev(), id); err != nil {
		t.Fatal(err)
	}
	if c, err = svc.Claim(ctx, devOf(w.a, k.id), id); err != nil || !c.Granted {
		t.Fatalf("K2 after release %+v %v", c, err)
	}
	// An expired hold is free for another device.
	svc.SetClaimTTL(10 * time.Millisecond)
	if _, err := svc.Claim(ctx, devOf(w.a, k.id), id); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if c, err = svc.Claim(ctx, w.a.dev(), id); err != nil || !c.Granted {
		t.Fatalf("K1 after expiry %+v %v", c, err)
	}
	// Another business cannot hold it, nor read the hold (RLS as pos_app).
	if _, err := svc.Claim(ctx, w.b.dev(), id); err == nil {
		t.Fatal("another business claimed the bill")
	}
	if err := tenant.New(w.d.App).Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from open_order_claims where order_id = $1`, id).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Error("another business reads the hold as pos_app")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from open_order_claims where order_id = $1`, id); n != 1 {
		t.Fatalf("own business sees %d holds", n)
	}
}

// Two tablets take a free bill at the same moment: the one that loses must be told who won, not get
// an empty holder (it read "no hold" before the winner committed).
func TestOpenBillHoldRaceTellsTheLoserWhoWon(t *testing.T) {
	w, k := newOpenBillWorld(t)
	at := time.Now().UTC().Add(-time.Minute)
	id, p := openBill(w.a, "takeaway", at)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, at), syncapi.Applied, "")
	svc := sales.NewOpenOrders(tenant.New(w.d.App))
	ctx := context.Background()

	// K1 takes the hold in a transaction that has not committed yet.
	winner, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer winner.Rollback(ctx)
	if _, err := winner.Exec(ctx, `insert into open_order_claims (business_id, order_id, outlet_id, device_id, claimed_at, expires_at)
		values ($1, $2, $3, $4, now(), now() + interval '2 minutes')`, w.a.biz, id, w.a.outlet, w.a.device); err != nil {
		t.Fatal(err)
	}
	type result struct {
		c   salesapi.Claim
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := svc.Claim(ctx, devOf(w.a, k.id), id) // sees no hold, then waits on K1's insert
		done <- result{c, err}
	}()
	time.Sleep(300 * time.Millisecond) // let K2 read "no hold" and block on the insert
	if err := winner.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.err != nil || r.c.Granted || r.c.DeviceID != w.a.device || r.c.DeviceCode != "K1" {
			t.Fatalf("loser got %+v %v, want held by K1", r.c, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("claim did not return")
	}
}

func TestStreamSignalsTheOutlet(t *testing.T) {
	w, k := newOpenBillWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hub := stream.NewHub(nil)
	ready := make(chan struct{})
	go hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) { return pgx.Connect(ctx, w.d.URL) }, ready)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("listen did not start")
	}
	mine, _ := hub.Subscribe(w.a.biz, w.a.outlet, k.id)
	defer mine.Close()
	other, _ := hub.Subscribe(w.b.biz, w.b.outlet, w.b.device)
	defer other.Close()

	at := time.Now().UTC().Add(-time.Minute)
	_, p := openBill(w.a, "takeaway", at)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, at), syncapi.Applied, "")
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-mine.Events():
			var data struct {
				Entity string `json:"entity"`
			}
			_ = json.Unmarshal(ev.Data, &data)
			if ev.Type == stream.TypeChange && data.Entity == "open_order" {
				select {
				case ev := <-other.Events():
					t.Fatalf("another business got %+v", ev)
				case <-time.After(200 * time.Millisecond):
				}
				return
			}
		case <-deadline:
			t.Fatal("no open_order signal within 10s")
		}
	}
}

func TestLineVoidKeepsPartPaymentsCovered(t *testing.T) {
	w, _ := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	lines := p["lines"].([]map[string]any)
	// Rp40.000 of Rp55.500 paid; voiding the tea (Rp22.200 with tax) leaves Rp33.300.
	part := map[string]any{"id": uuid.New(), "method_code": "cash", "amount": 40000, "tendered": 40000, "change_due": 0}
	want(t, w.mut(t, w.a.dev(), "order.add_payment", map[string]any{"order_id": id, "shift_id": w.a.shift, "payment": part}, t0.Add(time.Minute)), syncapi.Applied, "")
	w.exec(t, w.a.biz, `update memberships set role = 'supervisor' where id = $1`, w.a.cashier)
	void := func(line uuid.UUID) syncapi.Result {
		return w.mut(t, w.a.dev(), "order.void", map[string]any{"order_id": id, "line_ids": []uuid.UUID{line}, "reason_code": "wrong_input"}, t0.Add(2*time.Minute))
	}
	want(t, void(lines[1]["id"].(uuid.UUID)), syncapi.Rejected, "void_below_paid")
	if n := w.count(t, w.a.biz, `select count(*) from order_lines where order_id = $1 and status = 'active'`, id); n != 2 {
		t.Fatal("the refused void left a line voided")
	}
	// Lowering a quantity is a partial void too: 2 coffees to 1 leaves Rp38.850, below Rp40.000.
	lower := map[string]any{"order_id": id, "ops": []any{map[string]any{
		"op": "qty", "line_id": lines[0]["id"], "qty": "1", "reason": "salah input", "at": t0.Add(2 * time.Minute)}}}
	want(t, w.mut(t, w.a.dev(), "order.lines_changed", lower, t0.Add(2*time.Minute)), syncapi.Rejected, "void_below_paid")
	if n := w.count(t, w.a.biz, `select count(*) from order_lines where order_id = $1 and qty = 2`, id); n != 1 {
		t.Fatal("the refused quantity change was stored")
	}
}

// A per-item split where rounding up per child would charge more than the bill (four Rp300 lines,
// rounding up to Rp1.000: parent Rp2.000, each child Rp1.000 alone): the difference is spread over
// the children (ADR 0022), so the split is accepted and the children add up to the parent exactly.
func TestSplitChildrenAlwaysMatchParent(t *testing.T) {
	w, _ := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	o := p["order"].(map[string]any)
	o["tax_rate_bp"], o["rounding_mode"], o["rounding_unit"] = 0, "up", 1000
	var lines []map[string]any
	var children []any
	for i := 0; i < 4; i++ {
		l := line(w.a.tea, "Kerupuk", "1", 300, t0)
		lines = append(lines, l)
		children = append(children, map[string]any{"id": uuid.New(), "number": fmt.Sprintf("KMG-K1-261209-93%02d", i),
			"lines": []any{map[string]any{"id": uuid.New(), "source_line_id": l["id"], "qty": "1"}}})
	}
	p["lines"] = lines
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	want(t, w.mut(t, w.a.dev(), "order.split", map[string]any{"order_id": id, "children": children}, t0.Add(time.Minute)), syncapi.Applied, "")
	var n, sum, minTotal, maxTotal int64
	if err := w.d.Owner.QueryRow(context.Background(), `select count(*), sum(total), min(total), max(total) from orders where parent_order_id = $1`, id).
		Scan(&n, &sum, &minTotal, &maxTotal); err != nil {
		t.Fatal(err)
	}
	if n != 4 || sum != 2000 || minTotal != 500 || maxTotal != 500 {
		t.Fatalf("children: %d, sum %d, totals %d..%d; want 4 of Rp500 = Rp2.000", n, sum, minTotal, maxTotal)
	}
}

// A share paid with order.add_payment that takes the bill above its total is kept (the money was
// taken) and flagged payment_over for the owner (open bills rule 6).
func TestPartPaymentOverTheBillIsFlagged(t *testing.T) {
	w, _ := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	part := func(amount int64) map[string]any {
		return map[string]any{"order_id": id, "shift_id": w.a.shift, "payment": map[string]any{
			"id": uuid.New(), "method_code": "cash", "amount": amount, "tendered": amount, "change_due": 0}}
	}
	want(t, w.mut(t, w.a.dev(), "order.add_payment", part(55500), t0.Add(time.Minute)), syncapi.Applied, "") // exactly the bill
	want(t, w.mut(t, w.a.dev(), "order.add_payment", part(18500), t0.Add(2*time.Minute)), syncapi.NeedsReview, "payment_over")
	var status string
	var paid int64
	var late []byte
	if err := w.d.Owner.QueryRow(context.Background(), `select status, paid_total, ext->'late_review' from orders where id = $1`, id).Scan(&status, &paid, &late); err != nil {
		t.Fatal(err)
	}
	if status != "open" || paid != 74000 || string(late) != `["payment_over"]` {
		t.Fatalf("bill %s paid %d late_review %s", status, paid, late)
	}
}

// A line voided on one tablet while another pays the bill with it: what was paid wins (open bills
// rule 5), so the line is active again, flagged open_bill_changed, and the void is kept in ext.
func TestPayingAVoidedLineMakesItActive(t *testing.T) {
	w, _ := newOpenBillWorld(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	lines := p["lines"].([]map[string]any)
	w.exec(t, w.a.biz, `update memberships set role = 'supervisor' where id = $1`, w.a.cashier)
	tea := lines[1]["id"].(uuid.UUID)
	want(t, w.mut(t, w.a.dev(), "order.void", map[string]any{"order_id": id, "line_ids": []uuid.UUID{tea}, "reason_code": "wrong_input"}, t0.Add(time.Minute)), syncapi.Applied, "")

	pay := completeOf(w.a, id, p["order"].(map[string]any)["number"].(string), "takeaway", 0, lines, w.a.shift, t0.Add(2*time.Minute))
	want(t, w.mut(t, w.a.dev(), "order.complete", pay, t0.Add(2*time.Minute)), syncapi.NeedsReview, "open_bill_changed")
	var status string
	var voidedBy *uuid.UUID
	var overruled []byte
	if err := w.d.Owner.QueryRow(context.Background(), `select status, voided_by, ext->'void_overruled'->'void_reason' from order_lines where id = $1`, tea).
		Scan(&status, &voidedBy, &overruled); err != nil {
		t.Fatal(err)
	}
	if status != "active" || voidedBy != nil || string(overruled) != `"wrong_input"` {
		t.Fatalf("paid line %s voided_by %v overruled %s", status, voidedBy, overruled)
	}
	var total int64
	if err := w.d.Owner.QueryRow(context.Background(), `select total from orders where id = $1 and status = 'paid'`, id).Scan(&total); err != nil || total != 55500 {
		t.Fatalf("paid bill total %d %v", total, err)
	}
}
