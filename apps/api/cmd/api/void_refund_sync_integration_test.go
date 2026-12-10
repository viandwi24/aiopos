//go:build integration

package main

// Void (order.void, CORE-23) and refund (refund.create, CORE-24) pushed by a device, through
// core/sync and the sales handlers main.go registers, over real Postgres as pos_app.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

// openBill writes an open order of the device the way the open-bill flow stores one: 2 x coffee
// (Rp15.000) and 1 x tea (Rp20.000), takeaway, tax 11% on top: 50.000 + 5.500 = 55.500.
func (c *cashWorld) openBill(t *testing.T, shift uuid.UUID) (order, coffee, tea uuid.UUID) {
	t.Helper()
	order, coffee, tea = uuid.New(), uuid.New(), uuid.New()
	c.exec(t, c.a.biz, `insert into orders (id, business_id, outlet_id, device_id, shift_id, number, channel, order_type, status, tax_rate_bp,
		tax_inclusive, tax_includes_service, service_charge_bp, rounding_mode, rounding_unit, subtotal, tax_total, total, created_by, created_at)
		values ($1, $2, $3, $4, $5, $6, 'pos', 'takeaway', 'open', 1100, false, false, 500, 'none', 100, 50000, 5500, 55500, $7, now() - interval '5 minutes')`,
		order, c.a.biz, c.a.outlet, c.a.device, shift, "KMG-K1-OPEN-"+order.String()[:8], c.cashier)
	c.exec(t, c.a.biz, `insert into order_lines (id, business_id, order_id, variant_id, product_name, qty, unit_price, gross, net, created_by, created_at)
		values ($1, $3, $4, $5, 'Kopi', 2, 15000, 30000, 30000, $7, now() - interval '5 minutes'),
		       ($2, $3, $4, $6, 'Teh', 1, 20000, 20000, 20000, $7, now() - interval '4 minutes')`,
		coffee, tea, c.a.biz, order, c.a.coffee, c.a.tea, c.cashier)
	return order, coffee, tea
}

func TestVoidLinesThenTheWholeOpenOrder(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	order, coffee, tea := c.openBill(t, shift)
	void := func(actor, approver uuid.UUID, body map[string]any) syncapi.Result {
		return c.send(t, "order.void", actor, approver, body)
	}

	// Payload and reasons are checked before anything else.
	want(t, void(c.cashier, c.supervisor, map[string]any{"order_id": order, "line_ids": []uuid.UUID{tea}, "reason_code": "other"}), syncapi.Rejected, "invalid_payload")
	want(t, void(c.cashier, c.supervisor, map[string]any{"order_id": order, "reason_code": "bosan"}), syncapi.Rejected, "invalid_payload")
	want(t, void(c.cashier, c.supervisor, map[string]any{"order_id": order, "line_ids": []uuid.UUID{}, "reason_code": "wrong_input"}), syncapi.Rejected, "invalid_payload")
	want(t, void(c.cashier, c.supervisor, map[string]any{"order_id": uuid.New(), "reason_code": "wrong_input"}), syncapi.Rejected, "unknown_order")
	want(t, void(c.cashier, c.supervisor, map[string]any{"order_id": order, "line_ids": []uuid.UUID{uuid.New()}, "reason_code": "wrong_input"}), syncapi.Rejected, "unknown_line")

	// A cashier lacks order.line.void: a supervisor approves (CORE-23 rule 2), or nothing happens.
	want(t, void(c.cashier, uuid.Nil, map[string]any{"order_id": order, "line_ids": []uuid.UUID{tea}, "reason_code": "wrong_input"}), syncapi.Rejected, "approval_required")
	want(t, void(c.cashier, c.cashier, map[string]any{"order_id": order, "line_ids": []uuid.UUID{tea}, "reason_code": "wrong_input"}), syncapi.Rejected, "approver_invalid")
	if n := c.count(t, c.a.biz, `select count(*) from order_lines where order_id = $1 and status = 'voided'`, order); n != 0 {
		t.Fatalf("a refused void voided %d lines", n)
	}

	res, m := c.sendAs(t, uuid.New(), "order.void", c.cashier, c.supervisor,
		map[string]any{"order_id": order, "line_ids": []uuid.UUID{tea}, "reason_code": "other", "reason_note": "tumpah"})
	want(t, res, syncapi.Applied, "")
	var status, reason, note string
	var by, approver uuid.UUID
	if err := c.d.Owner.QueryRow(context.Background(), `select status, void_reason, void_reason_note, voided_by, void_approved_by
		from order_lines where id = $1 and voided_at is not null`, tea).Scan(&status, &reason, &note, &by, &approver); err != nil {
		t.Fatal(err)
	}
	if status != "voided" || reason != "other" || note != "tumpah" || by != c.cashier || approver != c.supervisor {
		t.Fatalf("voided line: %s %s %s %s %s", status, reason, note, by, approver)
	}
	// The open bill is computed again without the tea: 30.000 + 11% = 33.300.
	if n := c.count(t, c.a.biz, `select count(*) from orders where id = $1 and status = 'open' and subtotal = 30000 and tax_total = 3300 and total = 33300`, order); n != 1 {
		t.Fatal("open bill totals were not recomputed after the line void")
	}
	// Resent: duplicate. The same void in a new mutation changes nothing and announces nothing again.
	if res, _, _ := c.svc.Push(context.Background(), c.a.dev(), []syncapi.Mutation{m}); res[0].Outcome != syncapi.Duplicate {
		t.Fatalf("resend: %+v", res[0])
	}
	want(t, void(c.cashier, c.supervisor, map[string]any{"order_id": order, "line_ids": []uuid.UUID{tea}, "reason_code": "wrong_input"}), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from outbox_events where type = 'order.line_voided'`); n != 1 {
		t.Fatalf("%d order.line_voided events", n)
	}

	// The whole order: order.void. The supervisor holds it and needs no approval.
	want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": order, "reason_code": "customer_cancelled"}), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from orders where id = $1 and status = 'voided' and void_reason = 'customer_cancelled'
		and voided_by = $2 and void_approved_by is null`, order, c.supervisor); n != 1 {
		t.Fatal("order not voided as asked")
	}
	if n := c.count(t, c.a.biz, `select count(*) from order_lines where order_id = $1 and status = 'voided'`, order); n != 2 {
		t.Fatalf("%d of 2 lines voided with the order", n)
	}
	if n := c.count(t, c.a.biz, `select count(*) from order_lines where id = $1 and void_reason = 'other'`, coffee); n != 0 {
		t.Fatal("the earlier line void was overwritten")
	}
	want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": order, "reason_code": "customer_cancelled"}), syncapi.Applied, "")
	want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": order, "line_ids": []uuid.UUID{coffee}, "reason_code": "wrong_input"}), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from outbox_events where type = 'order.voided'`); n != 1 {
		t.Fatalf("%d order.voided events", n)
	}
	if n := c.count(t, c.a.biz, `select count(*) from audit_log where action in ('order.voided', 'order.line_voided') and target_id = $1`, order); n != 2 {
		t.Fatalf("%d audit rows", n)
	}

	t.Run("an open order that took money is not voided", func(t *testing.T) {
		o2, _, _ := c.openBill(t, shift)
		c.exec(t, c.a.biz, `update orders set paid_total = 10000 where id = $1`, o2)
		want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": o2, "reason_code": "wrong_input"}), syncapi.Rejected, "order_has_payments")
	})

	t.Run("an order that is not open is not voided whole", func(t *testing.T) {
		o3, _, _ := c.openBill(t, shift)
		c.exec(t, c.a.biz, `update orders set status = 'split' where id = $1`, o3)
		want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": o3, "reason_code": "wrong_input"}), syncapi.Rejected, "order_not_open")
		if n := c.count(t, c.a.biz, `select count(*) from order_lines where order_id = $1 and status = 'voided'`, o3); n != 0 {
			t.Fatalf("%d lines of a split order voided", n)
		}
	})

	t.Run("a paid order is refunded, never voided", func(t *testing.T) {
		s := c.a.sale()
		want(t, c.push(t, c.a, c.cashier, s), syncapi.Applied, "")
		want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": s.id(), "reason_code": "wrong_input"}), syncapi.Rejected, "order_paid")
		want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": s.id(), "line_ids": []uuid.UUID{s.lines[0]["id"].(uuid.UUID)}, "reason_code": "wrong_input"}), syncapi.Rejected, "order_paid")
	})

	t.Run("another business's order does not exist here", func(t *testing.T) {
		other := c.b.sale()
		want(t, c.push(t, c.b, c.b.cashier, other), syncapi.Applied, "")
		want(t, void(c.supervisor, uuid.Nil, map[string]any{"order_id": other.id(), "reason_code": "wrong_input"}), syncapi.Rejected, "unknown_order")
	})
}

// mixedSale is the tenantShop sale paid Rp20.000 cash and Rp35.500 by card, two days ago, in shift.
func (c *cashWorld) mixedSale(t *testing.T, shift uuid.UUID, closed time.Time) *sale {
	t.Helper()
	s := c.a.sale()
	at := closed.UTC().Format(time.RFC3339Nano)
	s.order["shift_id"], s.order["created_at"], s.order["closed_at"] = shift, at, at
	for _, l := range s.lines {
		l["created_at"] = at
	}
	id := s.id()
	s.payments = []map[string]any{
		{"id": uuid.New(), "order_id": id, "method_code": "cash", "amount": 20000, "tendered": 20000, "change_due": 0, "created_at": at},
		{"id": uuid.New(), "order_id": id, "method_code": "card", "amount": 35500, "reference": "EDC 1", "created_at": at},
	}
	want(t, c.push(t, c.a, c.cashier, s), syncapi.Applied, "")
	return s
}

func refundBody(order, shift uuid.UUID, reason string, total int64, lines []map[string]any, pays ...map[string]any) map[string]any {
	r := map[string]any{"id": uuid.New(), "order_id": order, "reason_code": reason, "total": total}
	if shift != uuid.Nil {
		r["shift_id"] = shift
	}
	return map[string]any{"refund": r, "lines": lines, "payments": pays}
}

func rline(line uuid.UUID, qty any) map[string]any {
	return map[string]any{"id": uuid.New(), "order_line_id": line, "qty": qty}
}

func rpay(method string, amount int64) map[string]any {
	return map[string]any{"id": uuid.New(), "method_code": method, "amount": amount}
}

func TestRefundPartThenAllOfAMixedPaymentOrder(t *testing.T) {
	c := newCashWorld(t)
	saleShift := c.open(t, c.cashier, 100000)
	s := c.mixedSale(t, saleShift, time.Now().Add(-49*time.Hour))
	coffee, tea := s.lines[0]["id"].(uuid.UUID), s.lines[1]["id"].(uuid.UUID)
	// The sale's shift closed; the refund happens in today's shift (CORE-24 rule 6).
	want(t, c.closeShift(t, c.owner, saleShift, 120000, ""), syncapi.Applied, "")
	shift := c.open(t, c.cashier, 50000)
	refund := func(actor, approver uuid.UUID, body map[string]any) syncapi.Result {
		return c.send(t, "refund.create", actor, approver, body)
	}

	// Refused before anything is written.
	want(t, refund(c.cashier, uuid.Nil, refundBody(s.id(), shift, "returned", 16650, []map[string]any{rline(coffee, 1)}, rpay("cash", 16650))), syncapi.Rejected, "approval_required")
	want(t, refund(c.cashier, c.supervisor, refundBody(s.id(), shift, "other", 16650, []map[string]any{rline(coffee, 1)}, rpay("cash", 16650))), syncapi.Rejected, "invalid_payload")
	want(t, refund(c.cashier, c.supervisor, refundBody(s.id(), shift, "returned", 0, []map[string]any{rline(coffee, 3)}, rpay("cash", 16650))), syncapi.Rejected, "refund_exceeds_qty")
	want(t, refund(c.cashier, c.supervisor, refundBody(s.id(), uuid.Nil, "returned", 16650, []map[string]any{rline(coffee, 1)}, rpay("cash", 16650))), syncapi.Rejected, "no_shift")
	want(t, refund(c.cashier, c.supervisor, refundBody(s.id(), saleShift, "returned", 16650, []map[string]any{rline(coffee, 1)}, rpay("cash", 16650))), syncapi.Rejected, "shift_closed")
	want(t, refund(c.cashier, c.supervisor, refundBody(s.id(), shift, "returned", 16650, []map[string]any{rline(coffee, 1)}, rpay("receivable", 16650))), syncapi.Rejected, "unsupported_payment")
	want(t, refund(c.cashier, c.supervisor, refundBody(s.id(), shift, "returned", 16650, []map[string]any{rline(coffee, 1)}, rpay("card", 60000))), syncapi.Rejected, "refund_exceeds_paid")
	if n := c.count(t, c.a.biz, `select count(*) from refunds`); n != 0 {
		t.Fatalf("refused refunds left %d rows", n)
	}

	// One coffee back: 15.000 + 1.650 tax = 16.650, all of it in cash from today's drawer.
	body := refundBody(s.id(), shift, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))
	res, m := c.sendAs(t, uuid.New(), "refund.create", c.cashier, c.supervisor, body)
	want(t, res, syncapi.Applied, "")
	if res.Answer["refund_total"] != int64(16650) || res.Answer["order_status"] != "partially_refunded" {
		t.Fatalf("answer %v", res.Answer)
	}
	if n := c.count(t, c.a.biz, `select count(*) from orders where id = $1 and status = 'partially_refunded' and refunded_total = 16650`, s.id()); n != 1 {
		t.Fatal("order not partially refunded")
	}
	if n := c.count(t, c.a.biz, `select count(*) from refunds where order_id = $1 and shift_id = $2 and total = 16650 and lines_amount = 15000
		and tax = 1650 and approved_by = $3 and created_by = $4 and restock`, s.id(), shift, c.supervisor, c.cashier); n != 1 {
		t.Fatal("refund row not as computed")
	}
	if n := c.count(t, c.a.biz, `select count(*) from refund_lines where order_line_id = $1 and qty = 1 and amount = 15000 and tax_amount = 1650`, coffee); n != 1 {
		t.Fatal("refund line not as computed")
	}
	// The cash left today's drawer, not the sale's.
	if n := c.count(t, c.a.biz, `select count(*) from refunds r join refund_payments p on p.refund_id = r.id
		where r.shift_id = $1 and p.method_code = 'cash' and p.amount = 16650 and p.manual`, shift); n != 1 {
		t.Fatal("cash refund not in the open shift")
	}

	// Exactly once: the same mutation, and the same refund in a new mutation.
	if r, _, _ := c.svc.Push(context.Background(), c.a.dev(), []syncapi.Mutation{m}); r[0].Outcome != syncapi.Duplicate {
		t.Fatalf("resend: %+v", r[0])
	}
	want(t, refund(c.cashier, c.supervisor, body), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from refunds`); n != 1 {
		t.Fatalf("%d refunds after resends", n)
	}
	if n := c.count(t, c.a.biz, `select count(*) from outbox_events where type = 'refund.created'`); n != 1 {
		t.Fatalf("%d refund.created events", n)
	}
	// Another refund naming the same refund id for another order is refused.
	other := c.mixedSale(t, shift, time.Now().Add(-time.Hour))
	clash := refundBody(other.id(), shift, "returned", 0, []map[string]any{rline(other.lines[0]["id"].(uuid.UUID), 1)}, rpay("card", 16650))
	clash["refund"].(map[string]any)["id"] = body["refund"].(map[string]any)["id"]
	want(t, refund(c.cashier, c.supervisor, clash), syncapi.Rejected, "refund_id_taken")

	// The second coffee is all that is left of it.
	want(t, refund(c.cashier, c.supervisor, refundBody(s.id(), shift, "returned", 0, []map[string]any{rline(coffee, 2)}, rpay("card", 1))), syncapi.Rejected, "refund_exceeds_qty")

	// The rest, back to the card, by the supervisor who holds order.refund: 55.500 - 16.650 = 38.850.
	// The device claims another total: stored as the server computed, flagged.
	want(t, refund(c.supervisor, uuid.Nil, refundBody(s.id(), uuid.Nil, "wrong_order", 38000,
		[]map[string]any{rline(coffee, 1), rline(tea, 1)}, rpay("card", 38850))), syncapi.NeedsReview, "total_mismatch")
	if n := c.count(t, c.a.biz, `select count(*) from orders where id = $1 and status = 'refunded' and refunded_total = 55500`, s.id()); n != 1 {
		t.Fatal("order not refunded in full")
	}
	if n := c.count(t, c.a.biz, `select count(*) from refunds where order_id = $1 and total = 38850 and approved_by = $2 and shift_id is null
		and ext->>'claimed_total' = '38000'`, s.id(), c.supervisor); n != 1 {
		t.Fatal("second refund not stored as computed")
	}
	want(t, refund(c.supervisor, uuid.Nil, refundBody(s.id(), shift, "returned", 0, []map[string]any{rline(tea, 1)}, rpay("cash", 1))), syncapi.Rejected, "order_refunded")

	// Money handed back that differs from the refund's value is stored and flagged.
	want(t, refund(c.supervisor, uuid.Nil, refundBody(other.id(), shift, "overpaid", 16650,
		[]map[string]any{rline(other.lines[0]["id"].(uuid.UUID), 1)}, rpay("cash", 16000))), syncapi.NeedsReview, "payment_mismatch")

	// Today's drawer: 50.000 - 16.650 - 16.000 in cash refunds.
	if res := c.closeShift(t, c.owner, shift, 17350+20000, ""); res.Outcome != syncapi.Applied || res.Answer["expected_cash"] != int64(50000-16650-16000+20000) {
		t.Fatalf("close: %+v", res)
	}

	t.Run("refund rows are append-only", func(t *testing.T) {
		ctx := context.Background()
		for _, q := range []string{`update refund_lines set amount = 1`, `delete from refund_payments`, `update refunds set total = 1`} {
			err := tenant.New(c.d.App).Tx(ctx, c.a.biz, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, q)
				return err
			})
			if err == nil || !strings.Contains(err.Error(), "tidak boleh diubah") {
				t.Fatalf("%s: %v", q, err)
			}
		}
	})

	t.Run("the order detail shows the refunds", func(t *testing.T) {
		d, err := reports.New(tenant.New(c.d.App), platform.Business{}).GetOrder(context.Background(), c.a.biz, s.id(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Status != "refunded" || d.RefundedTotal != 55500 || len(d.Refunds) != 2 {
			t.Fatalf("detail %s %d %d", d.Status, d.RefundedTotal, len(d.Refunds))
		}
		first := d.Refunds[0]
		var lines []map[string]any
		if err := json.Unmarshal(first.Lines, &lines); err != nil || len(lines) != 1 || lines[0]["qty"] != "1.000" || first.Tax != 1650 ||
			first.LinesAmount != 15000 || first.ApprovedBy.ID != c.supervisor || first.CreatedBy.ID != c.cashier {
			t.Fatalf("first refund %+v lines %v (%v)", first, lines, err)
		}
	})

	t.Run("another business cannot refund this order", func(t *testing.T) {
		raw, _ := json.Marshal(refundBody(other.id(), uuid.Nil, "returned", 0, []map[string]any{rline(other.lines[1]["id"].(uuid.UUID), 1)}, rpay("card", 22200)))
		c.seq++
		r, _, err := c.svc.Push(context.Background(), c.b.dev(), []syncapi.Mutation{{ID: uuid.New(), DeviceSeq: c.seq, Type: "refund.create",
			CreatedAt: time.Now().Add(-time.Minute), ActorID: c.b.cashier, Payload: raw}})
		if err != nil {
			t.Fatal(err)
		}
		want(t, r[0], syncapi.Rejected, "unknown_order")
	})
}

// A cash refund leaves the drawer of the shift it was made in: "kas seharusnya" is the opening cash
// plus cash sales minus cash refunds (cash/shift.go expected), and a card refund does not touch it.
func TestCashRefundLowersTheShiftsExpectedCash(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	s := c.mixedSale(t, shift, time.Now().Add(-10*time.Minute)) // Rp20.000 cash + Rp35.500 card
	coffee, tea := s.lines[0]["id"].(uuid.UUID), s.lines[1]["id"].(uuid.UUID)

	// One coffee back in cash (15.000 + 1.650 tax), the tea back to the card (20.000 + 2.200 tax).
	want(t, c.send(t, "refund.create", c.supervisor, uuid.Nil, refundBody(s.id(), shift, "returned", 16650,
		[]map[string]any{rline(coffee, 1)}, rpay("cash", 16650))), syncapi.Applied, "")
	want(t, c.send(t, "refund.create", c.supervisor, uuid.Nil, refundBody(s.id(), shift, "returned", 22200,
		[]map[string]any{rline(tea, 1)}, rpay("card", 22200))), syncapi.Applied, "")

	exp := int64(100000 + 20000 - 16650)
	res := c.closeShift(t, c.owner, shift, exp, "")
	want(t, res, syncapi.Applied, "")
	if res.Answer["expected_cash"] != exp || res.Answer["variance"] != int64(0) {
		t.Fatalf("close answer %+v", res.Answer)
	}
	b, ok := res.Answer["breakdown"].(map[string]int64)
	if !ok || b["cash_sales"] != 20000 || b["refunds_cash"] != 16650 || b["opening_cash"] != 100000 {
		t.Fatalf("breakdown %#v", res.Answer["breakdown"])
	}
	if status, expected, variance, _, _, _, _ := c.shiftRow(t, shift); status != "closed" || expected == nil || *expected != exp ||
		variance == nil || *variance != 0 {
		t.Fatalf("shift row %s %v %v", status, expected, variance)
	}
}

func TestRefundCountsOnTheDayOfTheRefund(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	saleAt := time.Now().Add(-72 * time.Hour)
	s := c.mixedSale(t, shift, saleAt)
	saleDay, today := saleAt.In(jakarta).Format("2006-01-02"), time.Now().In(jakarta).Format("2006-01-02")
	want(t, c.send(t, "refund.create", c.supervisor, uuid.Nil, refundBody(s.id(), shift, "returned", 16650,
		[]map[string]any{rline(s.lines[0]["id"].(uuid.UUID), 1)}, rpay("cash", 16650))), syncapi.Applied, "")

	// The sale stays on its day, whole; the refund (15.000 of goods, tax apart) lands today.
	sold := c.summary(t, c.a.biz, saleDay, saleDay, nil)
	if sold.OrderCount != 1 || sold.GrossSales != 50000 || sold.Refunds != 0 || sold.NetSales != 50000 {
		t.Fatalf("sale day %+v", sold)
	}
	back := c.summary(t, c.a.biz, today, today, nil)
	if back.OrderCount != 0 || back.Refunds != 15000 || back.NetSales != -15000 {
		t.Fatalf("refund day %+v", back)
	}
	if other := c.summary(t, c.a.biz, today, today, []uuid.UUID{c.a.otherOutlet}); other.Refunds != 0 {
		t.Fatalf("another outlet sees the refund: %+v", other)
	}
}
