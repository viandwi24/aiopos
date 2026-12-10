//go:build integration

package main

// CORE-12 (discounts and their limits), CORE-18 (manual methods) and CORE-19 (mixed payments) in a
// pushed sale: real Postgres, core/sync and the sales handler as main.go registers them.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	syncapi "pos/api/internal/core/sync/api"
)

// supervisor adds a supervisor with the default 20% discount limit to the shop.
func (w *salesWorld) supervisor(t *testing.T, sh tenantShop) uuid.UUID {
	t.Helper()
	id := uuid.New()
	w.exec(t, sh.biz, `insert into memberships (id, business_id, display_name, role, all_outlets, status, discount_limit_bp)
		values ($1, $2, 'Rina', 'supervisor', true, 'active', 2000)`, id, sh.biz)
	return id
}

func (w *salesWorld) pushWith(t *testing.T, sh tenantShop, actor uuid.UUID, s *sale, approvals ...syncapi.Approval) syncapi.Result {
	t.Helper()
	w.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: w.seq, Type: "order.complete", CreatedAt: time.Now().Add(-time.Minute),
		ActorID: actor, Approvals: approvals, Payload: s.raw()}
	res, _, err := w.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push: %v %v", res, err)
	}
	return res[0]
}

// orderDiscount10 turns the standard sale (2 x 15.000 + 20.000, takeaway, tax 11% on top) into one
// with a 10% order discount: 5.000 split 3.000 / 2.000, total 45.000 + 4.950 = 49.950.
func orderDiscount10(s *sale, by uuid.UUID, reason any) uuid.UUID {
	id := uuid.New()
	s.discounts = []map[string]any{{"id": id, "order_line_id": nil, "kind": "percent", "value": 1000, "amount": 5000,
		"reason": reason, "created_by": by, "created_at": s.order["created_at"]}}
	s.lines[0]["order_discount_alloc"], s.lines[0]["net"] = 3000, 27000
	s.lines[1]["order_discount_alloc"], s.lines[1]["net"] = 2000, 18000
	s.order["discount_total"], s.order["tax_total"], s.order["total"] = 5000, 4950, 49950
	s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 49950, 50000, 50
	return id
}

func TestDiscountLimitsAndApproval(t *testing.T) {
	w := newSalesWorld(t)
	sup := w.supervisor(t, w.a)
	ctx := context.Background()
	stored := func(discount uuid.UUID) (amount int64, approvedBy *uuid.UUID, approval *uuid.UUID) {
		t.Helper()
		if err := w.d.Owner.QueryRow(ctx, `select amount, approved_by, approval_id from order_discounts where id = $1`, discount).
			Scan(&amount, &approvedBy, &approval); err != nil {
			t.Fatalf("discount %s: %v", discount, err)
		}
		return
	}

	t.Run("a cashier (limit 0%) without approval is flagged, and the discount is kept", func(t *testing.T) {
		s := w.a.sale()
		d := orderDiscount10(s, w.a.cashier, nil)
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.NeedsReview, "discount_unapproved")
		var review string
		if err := w.d.Owner.QueryRow(ctx, `select ext->>'review' from orders where id = $1`, s.id()).Scan(&review); err != nil {
			t.Fatal(err)
		}
		if review != `["discount_unapproved", "discount_no_reason"]` {
			t.Fatalf("review = %s", review)
		}
		if amount, by, _ := stored(d); amount != 5000 || by != nil {
			t.Fatalf("amount %d approved_by %v", amount, by)
		}
		var line1, line2 int64
		if err := w.d.Owner.QueryRow(ctx, `select (select order_discount_alloc from order_lines where id = $1), (select order_discount_alloc from order_lines where id = $2)`,
			s.lines[0]["id"], s.lines[1]["id"]).Scan(&line1, &line2); err != nil || line1 != 3000 || line2 != 2000 {
			t.Fatalf("allocation %d %d %v", line1, line2, err)
		}
	})

	t.Run("a supervisor's approval with a reason lets the cashier's 10% through", func(t *testing.T) {
		s := w.a.sale()
		d := orderDiscount10(s, w.a.cashier, "pelanggan tetap")
		appr := uuid.New()
		want(t, w.pushWith(t, w.a, w.a.cashier, s, syncapi.Approval{ID: appr, Permission: "order.discount", ApproverID: sup,
			ApprovedAt: time.Now().Add(-2 * time.Minute), TargetID: &d}), syncapi.Applied, "")
		amount, by, approval := stored(d)
		if amount != 5000 || by == nil || *by != sup || approval == nil || *approval != appr {
			t.Fatalf("amount %d approved_by %v approval %v", amount, by, approval)
		}
		if n := w.count(t, w.a.biz, `select count(*) from approvals where id = $1 and target_type = 'order_discount'`, appr); n != 1 {
			t.Fatalf("approvals %d", n)
		}
	})

	t.Run("the approver's own limit must cover the discount", func(t *testing.T) {
		s := w.a.sale()
		d := uuid.New()
		// 25% on the order: 12.500, split 7.500 / 5.000; 37.500 + 4.125 = 41.625.
		s.discounts = []map[string]any{{"id": d, "kind": "percent", "value": 2500, "amount": 12500, "reason": "promo", "created_by": w.a.cashier}}
		s.lines[0]["order_discount_alloc"], s.lines[0]["net"] = 7500, 22500
		s.lines[1]["order_discount_alloc"], s.lines[1]["net"] = 5000, 15000
		s.order["discount_total"], s.order["tax_total"], s.order["total"] = 12500, 4125, 41625
		s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 41625, 50000, 8375
		want(t, w.pushWith(t, w.a, w.a.cashier, s, syncapi.Approval{ID: uuid.New(), Permission: "order.discount", ApproverID: sup, TargetID: &d}),
			syncapi.NeedsReview, "discount_unapproved")
	})

	t.Run("a supervisor gives a line discount within their own 20%", func(t *testing.T) {
		s := w.a.sale()
		d := uuid.New()
		// Rp3.000 off the 30.000 coffee line is 10%: 47.000 + 5.170 = 52.170.
		s.discounts = []map[string]any{{"id": d, "order_line_id": s.lines[0]["id"], "kind": "amount", "value": 3000, "amount": 3000}}
		s.lines[0]["line_discount"], s.lines[0]["net"] = 3000, 27000
		s.order["created_by"] = sup
		s.order["subtotal"], s.order["discount_total"], s.order["tax_total"], s.order["total"] = 47000, 3000, 5170, 52170
		s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 52170, 60000, 7830
		want(t, w.push(t, w.a, sup, s), syncapi.Applied, "")
		var line uuid.UUID
		var createdBy uuid.UUID
		if err := w.d.Owner.QueryRow(ctx, `select order_line_id, created_by from order_discounts where id = $1`, d).Scan(&line, &createdBy); err != nil ||
			line != s.lines[0]["id"] || createdBy != sup {
			t.Fatalf("line %s created_by %s %v", line, createdBy, err)
		}
	})

	t.Run("the device's amounts are a claim; the discount rule is the truth", func(t *testing.T) {
		s := w.a.sale()
		orderDiscount10(s, sup, nil) // 10% by the supervisor: within the limit
		s.discounts[0]["amount"] = 9999
		s.lines[0]["order_discount_alloc"], s.lines[0]["net"] = 4000, 26000 // a device that split it wrongly
		want(t, w.push(t, w.a, sup, s), syncapi.NeedsReview, "total_mismatch")
		var alloc int64
		if err := w.d.Owner.QueryRow(ctx, `select order_discount_alloc from order_lines where id = $1`, s.lines[0]["id"]).Scan(&alloc); err != nil || alloc != 3000 {
			t.Fatalf("alloc %d %v", alloc, err)
		}
	})

	t.Run("malformed discounts are refused", func(t *testing.T) {
		for name, mutate := range map[string]func(s *sale){
			"unknown line": func(s *sale) { s.discounts[0]["order_line_id"] = uuid.New() },
			"two on an order": func(s *sale) {
				s.discounts = append(s.discounts, map[string]any{"id": uuid.New(), "kind": "amount", "value": 1})
			},
			"percent over": func(s *sale) { s.discounts[0]["value"] = 10001 },
			"no kind":      func(s *sale) { s.discounts[0]["kind"] = "free" },
		} {
			t.Run(name, func(t *testing.T) {
				s := w.a.sale()
				orderDiscount10(s, sup, nil)
				mutate(s)
				before, _, _, _, _ := w.rows(t, w.a)
				want(t, w.push(t, w.a, sup, s), syncapi.Rejected, "invalid_payload")
				if after, _, _, _, _ := w.rows(t, w.a); after != before {
					t.Fatal("a refused sale was stored")
				}
			})
		}
	})
}

func TestMixedAndManualPayments(t *testing.T) {
	w := newSalesWorld(t)
	ctx := context.Background()
	card := func(s *sale, amount int64, extra map[string]any) {
		p := map[string]any{"id": uuid.New(), "order_id": s.id(), "method_code": "card", "status": "captured", "amount": amount,
			"created_at": s.order["created_at"]}
		for k, v := range extra {
			p[k] = v
		}
		s.payments = append(s.payments, p)
	}

	t.Run("Rp20.000 cash plus the rest on card pays the order", func(t *testing.T) {
		s := w.a.sale()
		s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 20000, 20000, 0
		card(s, 35500, map[string]any{"reference": " 123456 "})
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
		var paid int64
		if err := w.d.Owner.QueryRow(ctx, `select paid_total from orders where id = $1`, s.id()).Scan(&paid); err != nil || paid != 55500 {
			t.Fatalf("paid %d %v", paid, err)
		}
		var ref *string
		var tendered, change *int64
		if err := w.d.Owner.QueryRow(ctx, `select reference, tendered, change_due from payments where id = $1`, s.payments[1]["id"]).Scan(&ref, &tendered, &change); err != nil ||
			ref == nil || *ref != "123456" || tendered != nil || change != nil {
			t.Fatalf("card payment ref %v tendered %v change %v %v", ref, tendered, change, err)
		}
		if n := w.count(t, w.a.biz, `select count(*) from outbox_events where type = 'payment.captured' and payload->>'order_id' = $1`, s.id().String()); n != 2 {
			t.Fatalf("payment.captured %d", n)
		}
	})

	t.Run("a card payment for the whole order", func(t *testing.T) {
		s := w.a.sale()
		s.payments = nil
		card(s, 55500, nil)
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	})

	t.Run("more than the total on card is over (change is for cash only)", func(t *testing.T) {
		s := w.a.sale()
		s.payments = nil
		card(s, 60000, nil)
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.NeedsReview, "payment_over")
	})

	t.Run("a card payment with change is refused", func(t *testing.T) {
		s := w.a.sale()
		s.payments = nil
		card(s, 55500, map[string]any{"tendered": 60000, "change_due": 4500})
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Rejected, "invalid_payload")
	})

	t.Run("a method the business does not have is refused", func(t *testing.T) {
		s := w.a.sale()
		s.payments[0]["method_code"] = "ovo"
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Rejected, "unsupported_payment")
	})

	t.Run("a method switched off after the last pull is kept and flagged", func(t *testing.T) {
		w.exec(t, w.a.biz, `update payment_methods set enabled = false where business_id = $1 and code = 'card'`, w.a.biz)
		s := w.a.sale()
		s.payments = nil
		card(s, 55500, nil)
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.NeedsReview, "method_disabled")
	})

	t.Run("an owner's own manual method", func(t *testing.T) {
		w.exec(t, w.a.biz, `insert into payment_methods (business_id, code, name, kind, sort) values ($1, 'ovo', 'OVO', 'manual', 9)`, w.a.biz)
		s := w.a.sale()
		s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 5500, 10000, 4500
		s.payments = append(s.payments, map[string]any{"id": uuid.New(), "method_code": "ovo", "amount": 50000})
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	})
}
