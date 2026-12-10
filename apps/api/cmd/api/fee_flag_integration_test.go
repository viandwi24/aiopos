//go:build integration

package main

// Fees that apply only to flagged products (PAR-16 applies_to product_flag) over real Postgres as pos_app: the server
// prices a sale with the flag of each line, stores it, and a refund gives the fee back only in proportion to the
// flagged lines.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	syncapi "pos/api/internal/core/sync/api"
)

// flagSale is the tenantShop sale (2 coffee 30.000 + 1 tea 20.000, tax 11% = 5.500) with a 5% packaging fee that only
// applies to flagged products; the coffee carries the flag. Fee 1.500, total 57.000.
func flagSale(sh tenantShop, closed time.Time, flagCoffee bool) *sale {
	s := sh.sale().closedAt(closed)
	s.lines[0]["fee_flag"] = flagCoffee
	s.order["fees"] = []map[string]any{{"name": "Kemasan", "kind": "percent", "value": 500, "applies_to": "product_flag"}}
	fee := int64(0)
	if flagCoffee {
		fee = 1500
	}
	total := 55500 + fee
	s.order["tax_total"], s.order["fee_total"], s.order["total"], s.order["paid_total"] = 5500, fee, total, total
	s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = total, 60000, 60000-total
	return s
}

// setCatalogFlag sets the fee flag of the product of the sale's first line, as the catalog has it.
func (c *cashWorld) setCatalogFlag(t *testing.T, s *sale, on bool) {
	t.Helper()
	// The fixture puts both variants under one product; the tea gets its own, unflagged, so the flags can differ per line.
	if _, err := c.d.Owner.Exec(context.Background(), `with p as (insert into products (id, business_id, name) select gen_random_uuid(), business_id, 'Teh' from product_variants where id = $1 and product_id = (select product_id from product_variants where id = $2) returning id, business_id)
		update product_variants v set product_id = p.id from p where v.id = $1 and v.business_id = p.business_id`, c.a.tea, c.a.coffee); err != nil {
		t.Fatal(err)
	}
	if _, err := c.d.Owner.Exec(context.Background(),
		`update products set fee_flag = $2 where id = (select product_id from product_variants where id = $1)`, s.lines[0]["variant_id"], on); err != nil {
		t.Fatal(err)
	}
}

// Review finding 5: the server does not trust the till's fee_flag. The money follows what the cashier charged (the
// till may have been offline when the flag changed), but a flag that differs from the catalog sends the sale to
// review, so a modified client cannot drop the fee silently.
func TestFeeFlagFromTheTillIsCheckedAgainstTheProduct(t *testing.T) {
	c := newCashWorld(t)
	day := time.Now().Add(-2 * time.Hour)
	reviewOf := func(s *sale) string {
		var raw []byte
		if err := c.d.Owner.QueryRow(context.Background(), `select coalesce(ext->'review', '[]'::jsonb)::text from orders where id = $1`, s.id()).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// The catalog says flagged, the tablet sent the line unflagged and charged no fee (a stripped flag).
	stripped := flagSale(c.a, day, false)
	c.setCatalogFlag(t, stripped, true)
	want(t, c.push(t, c.a, c.cashier, stripped), syncapi.NeedsReview, "fee_flag_mismatch")
	if r := reviewOf(stripped); !strings.Contains(r, "fee_flag_mismatch") {
		t.Fatalf("review %s lacks fee_flag_mismatch", r)
	}
	// The sale is kept as the cashier charged it (fee 0), not silently recomputed.
	var fee int64
	if err := c.d.Owner.QueryRow(context.Background(), `select fee_total from orders where id = $1`, stripped.id()).Scan(&fee); err != nil || fee != 0 {
		t.Fatalf("fee %d (%v), want 0", fee, err)
	}
	// Agreeing flags are clean.
	ok := flagSale(c.a, day, true)
	want(t, c.push(t, c.a, c.cashier, ok), syncapi.Applied, "")
}

func TestFeeForFlaggedProductsOnlyFromSaleToRefund(t *testing.T) {
	c := newCashWorld(t)
	ctx := context.Background()
	day := time.Now().Add(-2 * time.Hour)

	s := flagSale(c.a, day, true)
	c.setCatalogFlag(t, s, true)
	want(t, c.push(t, c.a, c.cashier, s), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from orders where id = $1 and total_mismatch`, s.id()); n != 0 {
		t.Fatalf("the server priced the order differently from the tablet")
	}
	var fee, total int64
	var raw []byte
	if err := c.d.Owner.QueryRow(ctx, `select fee_total, total, charges from orders where id = $1`, s.id()).Scan(&fee, &total, &raw); err != nil {
		t.Fatal(err)
	}
	var det struct {
		Fees []struct {
			Name      string `json:"name"`
			AppliesTo string `json:"applies_to"`
			Amount    int64  `json:"amount"`
		} `json:"fees"`
	}
	if err := json.Unmarshal(raw, &det); err != nil || fee != 1500 || total != 57000 || len(det.Fees) != 1 ||
		det.Fees[0].Amount != 1500 || det.Fees[0].AppliesTo != "product_flag" {
		t.Fatalf("stored fee %d total %d charges %s (%v)", fee, total, raw, err)
	}
	if n := c.count(t, c.a.biz, `select count(*) from order_lines where order_id = $1 and fee_flag`, s.id()); n != 1 {
		t.Fatalf("%d lines kept the fee flag, want the coffee only", n)
	}

	// Refund: one coffee of two gives back half of the fee (750); the tea (unflagged) gives back none; the last coffee
	// takes what is left, so the three refunds add up to exactly what was paid.
	coffee, tea := s.lines[0]["id"].(uuid.UUID), s.lines[1]["id"].(uuid.UUID)
	shift := c.open(t, c.cashier, 50000)
	step := func(line uuid.UUID, total, wantFee int64) {
		t.Helper()
		body := refundBody(s.id(), shift, "returned", total, []map[string]any{rline(line, 1)}, rpay("cash", total))
		want(t, c.send(t, "refund.create", c.cashier, c.supervisor, body), syncapi.Applied, "")
		var got int64
		if err := c.d.Owner.QueryRow(ctx, `select fee_total from refunds where id = $1`, body["refund"].(map[string]any)["id"]).Scan(&got); err != nil || got != wantFee {
			t.Fatalf("refund of %s gave back fee %d (%v), want %d", line, got, err, wantFee)
		}
	}
	step(coffee, 17400, 750)
	step(tea, 22200, 0)
	step(coffee, 17400, 750)

	// No flagged line: the fee is 0 and a tablet that charges it is flagged.
	plain := flagSale(c.a, day, false)
	c.setCatalogFlag(t, plain, false)
	want(t, c.push(t, c.a, c.cashier, plain), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from orders where id = $1 and total_mismatch`, plain.id()); n != 0 {
		t.Fatalf("an order without flagged lines was priced with a fee")
	}
	wrong := flagSale(c.a, day, false)
	wrong.order["fee_total"], wrong.order["total"], wrong.order["paid_total"] = 1500, 57000, 57000
	wrong.payments[0]["amount"], wrong.payments[0]["tendered"], wrong.payments[0]["change_due"] = 57000, 60000, 3000
	if res := c.push(t, c.a, c.cashier, wrong); res.Outcome == syncapi.Applied && c.count(t, c.a.biz, `select count(*) from orders where id = $1 and total_mismatch`, wrong.id()) != 1 {
		t.Fatalf("a fee on an unflagged order was accepted clean: %+v", res)
	}
}
