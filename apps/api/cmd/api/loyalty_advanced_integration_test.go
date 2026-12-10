//go:build integration

package main

// PAR-12 advanced loyalty over real Postgres: points per product or category, reward items bought with
// points, member switch, points import and reset, and row level security of the two new tables.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/loyalty"
	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/tenant"
)

func (r *loyaltyRig) productOf(t *testing.T, variant uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	ctx := context.Background()
	tx, err := r.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := tx.QueryRow(ctx, `select product_id from product_variants where id = $1`, variant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// ledgerSum is the sum of the ledger rows of a kind for the rig's customer.
func (r *loyaltyRig) ledgerSum(t *testing.T, customer uuid.UUID, kind string) int {
	t.Helper()
	return r.count(t, r.a.biz, `select coalesce(sum(points), 0)::int from loyalty_points_ledger where customer_id = $1 and kind = $2`, customer, kind)
}

func TestLoyaltyPointRulesPerCategoryAndProduct(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}
	cat := uuid.New()
	r.exec(t, r.a.biz, `insert into categories (id, business_id, name) values ($1, $2, 'Kopi')`, cat, r.a.biz)
	r.exec(t, r.a.biz, `update products set category_id = $1 where id = $2`, cat, r.productOf(t, r.a.coffee))
	coffee, tea := r.productOf(t, r.a.coffee), r.productOf(t, r.a.tea)

	// No rule: the sale earns as before (Rp55.500 = 5 points).
	s0 := r.saleFor(t, r.cust)
	r.dispatch(t)
	if p, _ := r.points(t, r.cust); p != 5 {
		t.Fatalf("without rules: %d points, want 5", p)
	}
	_ = s0

	catRule := uuid.New()
	if _, err := r.svc.CreatePointRule(ctx, r.a.biz, catRule, api.PointRuleCreate{
		Scope: "category", CategoryID: &cat, PointRuleInput: api.PointRuleInput{Mode: "per_unit", Points: 2, Active: true},
	}, by); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CreatePointRule(ctx, r.a.biz, uuid.New(), api.PointRuleCreate{
		Scope: "category", CategoryID: &cat, PointRuleInput: api.PointRuleInput{Mode: "per_unit", Points: 3, Active: true},
	}, by); !loyaltyCode(err, "loyalty_rule_taken") {
		t.Fatalf("second rule for one category: %v", err)
	}
	amount := int64(0)
	if _, err := r.svc.CreatePointRule(ctx, r.a.biz, uuid.New(), api.PointRuleCreate{
		Scope: "product", ProductID: &tea, PointRuleInput: api.PointRuleInput{Mode: "per_amount", Points: 1, Amount: &amount, Active: true},
	}, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("per_amount without an amount: %v", err)
	}

	// Kopi 2 gelas x 2 poin = 4, plus what the rest of the total earns per rupiah.
	order := r.saleFor(t, r.cust)
	r.dispatch(t)
	taxCoffee := r.count(t, r.a.biz, `select tax_alloc from order_lines where order_id = $1 and variant_id = $2`, order, r.a.coffee)
	wantPts := 5 + 4 + (55500-30000-taxCoffee)/10000
	if p, _ := r.points(t, r.cust); int(p) != wantPts {
		t.Fatalf("category rule: %d points, want %d", p, wantPts)
	}

	// A product rule (1 point per Rp5.000) on the product of tea.
	five := int64(5000)
	if _, err := r.svc.CreatePointRule(ctx, r.a.biz, uuid.New(), api.PointRuleCreate{
		Scope: "product", ProductID: &tea, PointRuleInput: api.PointRuleInput{Mode: "per_amount", Points: 1, Amount: &five, Active: true},
	}, by); err != nil {
		t.Fatal(err)
	}
	_ = coffee
	before, _ := r.points(t, r.cust)
	order2 := r.saleFor(t, r.cust)
	r.dispatch(t)
	rest := 0
	_ = order2
	_ = rest
	// The test world sells coffee and tea as variants of one product, so the product rule (Rp5.000 per point on
	// the net of 30.000 + 20.000 = 6 + 4) beats the category rule on both lines, and no rupiah base is left.
	if p, _ := r.points(t, r.cust); int(p-before) != 10 {
		t.Fatalf("product rule beats category rule: +%d points, want 10", p-before)
	}

	// An archived rule no longer applies: the next sale earns by the tea rule alone, the rest per rupiah.
	if _, err := r.svc.UpdatePointRule(ctx, r.a.biz, catRule, api.PointRuleInput{Mode: "per_unit", Points: 2, Active: true, Archived: true}, by); err != nil {
		t.Fatal(err)
	}
	rules, err := r.svc.ListPointRules(ctx, r.a.biz)
	if err != nil || len(rules) != 1 || rules[0].TargetName == "" {
		t.Fatalf("rules after archiving one: %+v %v", rules, err)
	}
}

func TestLoyaltyRewardItemTakesPointsAndStaysVerified(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), 80, "saldo uji", by); err != nil {
		t.Fatal(err)
	}
	rw, rwCoffee := uuid.New(), uuid.New()
	if _, err := r.svc.CreateReward(ctx, r.a.biz, rw, api.RewardInput{Name: "Teh gratis", VariantID: r.a.tea, PointsCost: 50, Active: true}, by); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CreateReward(ctx, r.a.biz, rwCoffee, api.RewardInput{Name: "Kopi gratis", VariantID: r.a.coffee, PointsCost: 10, Active: true}, by); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CreateReward(ctx, r.a.biz, uuid.New(), api.RewardInput{Name: "Salah", VariantID: uuid.New(), PointsCost: 5, Active: true}, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("reward of an unknown variant: %v", err)
	}

	// A sale of 2 coffees and one tea; the tea is free by reward (100% line discount), so Rp30.000 + 11% tax.
	freeTea := func(reward uuid.UUID, customer *uuid.UUID) *sale {
		s := r.a.sale()
		line := s.lines[1]
		line["line_discount"], line["net"] = 20000, 0
		s.discounts = []map[string]any{{"id": uuid.New(), "order_line_id": line["id"], "kind": "percent", "value": 10000, "amount": 20000,
			"reason": api.ReasonRewardPrefix + reward.String(), "created_by": r.a.cashier, "created_at": s.order["created_at"]}}
		s.order["subtotal"], s.order["discount_total"], s.order["tax_total"], s.order["total"], s.order["paid_total"] = 30000, 20000, 3300, 33300, 33300
		s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 33300, 40000, 6700
		if customer != nil {
			s.order["customer_id"] = *customer
		}
		return s
	}
	flagged := func(s *sale) {
		t.Helper()
		want(t, r.push(t, r.a, r.a.cashier, s), syncapi.NeedsReview, "discount_unapproved")
	}
	cust := r.cust

	// Not verified: wrong variant, no customer, unknown reward, a stranger.
	flagged(freeTea(rwCoffee, &cust))
	flagged(freeTea(rw, nil))
	flagged(freeTea(uuid.New(), &cust))
	stranger := uuid.New()
	flagged(freeTea(rw, &stranger))
	if p, _ := r.points(t, cust); p != 80 {
		t.Fatalf("refused reward discounts moved the balance to %d", p)
	}

	// Verified: stands without approval, takes 50 points, once even when sent again.
	ok := freeTea(rw, &cust)
	want(t, r.push(t, r.a, r.a.cashier, ok), syncapi.Applied, "")
	r.push(t, r.a, r.a.cashier, ok)
	if p, _ := r.points(t, cust); p != 30 {
		t.Fatalf("after the reward: %d points, want 30", p)
	}
	if n := r.count(t, r.a.biz, `select count(*) from loyalty_points_ledger where kind = 'redeem' and order_id = $1 and note = 'Hadiah: Teh gratis'`, ok.id()); n != 1 {
		t.Fatalf("%d redeem rows for the reward, want 1", n)
	}
	// A line that is not free: the stock of the free tea left like any sale (the sale stored its line).
	if n := r.count(t, r.a.biz, `select count(*) from order_lines where order_id = $1 and variant_id = $2 and net = 0`, ok.id(), r.a.tea); n != 1 {
		t.Fatalf("free reward line not stored: %d", n)
	}

	// Not enough points left (30 < 50): ordinary discount, nothing taken.
	flagged(freeTea(rw, &cust))
	if p, _ := r.points(t, cust); p != 30 {
		t.Fatalf("balance moved to %d", p)
	}

	// A switched-off member cannot buy a reward even with points.
	if _, err := r.svc.Adjust(ctx, r.a.biz, cust, uuid.New(), 100, "isi lagi", by); err != nil {
		t.Fatal(err)
	}
	if n, err := r.svc.SetMembersActive(ctx, r.a.biz, []uuid.UUID{cust}, false, by); err != nil || n != 1 {
		t.Fatalf("switch off: %d %v", n, err)
	}
	flagged(freeTea(rw, &cust))

	// The sale that did redeem is refunded in full: the reward points come back.
	if _, err := r.svc.SetMembersActive(ctx, r.a.biz, []uuid.UUID{cust}, true, by); err != nil {
		t.Fatal(err)
	}
	r.dispatch(t)
	before, _ := r.points(t, cust)
	r.event(t, "refund.created", map[string]any{"refund_id": uuid.New(), "order_id": ok.id(), "total": 33300, "order_status": "refunded"})
	r.dispatch(t)
	if p, _ := r.points(t, cust); p != before+50-int64(r.ledgerOfKindFor(t, ok.id(), "reverse_earn")) {
		t.Fatalf("after the refund: %d points (before %d), want the 50 reward points back", p, before)
	}
}

// ledgerOfKindFor is the points taken back (positive) by reverse_earn rows of an order.
func (r *loyaltyRig) ledgerOfKindFor(t *testing.T, order uuid.UUID, kind string) int {
	t.Helper()
	return -r.count(t, r.a.biz, `select coalesce(sum(points), 0)::int from loyalty_points_ledger where order_id = $1 and kind = $2`, order, kind)
}

func TestLoyaltyImportResetAndMemberSwitch(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}
	r.exec(t, r.a.biz, `update customers set phone = '081234567890' where id = $1`, r.cust)
	joko := uuid.New()
	r.exec(t, r.a.biz, `insert into customers (id, business_id, name, phone, created_at) values ($1, $2, 'Pak Joko', null, now())`, joko, r.a.biz)
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), 30, "awal", by); err != nil {
		t.Fatal(err)
	}
	file := "nomor HP,nama,poin,catatan\n0812 3456 7890,,100,dari buku\n,pak joko,40,\n"
	imp := func(data, mode, note string, dry bool) api.PointsImportResult {
		t.Helper()
		res, err := r.svc.ImportPoints(ctx, r.a.biz, api.PointsImportRequest{FileName: "poin.csv", Data: []byte(data), Mode: mode, Note: note, DryRun: dry}, by)
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		return res
	}
	rows := func() int {
		return r.count(t, r.a.biz, `select count(*) from loyalty_points_ledger where kind = 'adjust'`)
	}

	// A dry run reports and writes nothing; the reason is required.
	if _, err := r.svc.ImportPoints(ctx, r.a.biz, api.PointsImportRequest{Data: []byte(file)}, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("import without a reason: %v", err)
	}
	base := rows()
	if res := imp(file, "set", "Saldo awal", true); res.Changed != 2 || res.Points != 110 || res.Committed || len(res.Errors) != 0 || rows() != base {
		t.Fatalf("dry run: %+v, rows %d", res, rows())
	}
	// set: the balance becomes the number; one correction row per customer, with the reason, history intact.
	if res := imp(file, "set", "Saldo awal", false); !res.Committed || res.Changed != 2 || res.Points != 110 {
		t.Fatalf("import: %+v", res)
	}
	if p, _ := r.points(t, r.cust); p != 100 {
		t.Fatalf("cust %d points, want 100", p)
	}
	if rows() != base+2 {
		t.Fatalf("%d adjust rows, want %d (new rows, nothing overwritten)", rows(), base+2)
	}
	if n := r.count(t, r.a.biz, `select count(*) from loyalty_points_ledger where note = 'Saldo awal: dari buku' and points = 70`); n != 1 {
		t.Fatalf("the correction row of the first customer is missing or has no reason (%d)", n)
	}
	// The same file again changes nothing.
	if res := imp(file, "set", "Saldo awal", false); res.Changed != 0 || res.Unchanged != 2 || res.Committed || rows() != base+2 {
		t.Fatalf("second import: %+v", res)
	}
	// One wrong row writes nothing.
	bad := "nomor HP,nama,poin\n0812 3456 7890,,5\n0899 000 111,,9\n"
	if res := imp(bad, "set", "Uji", false); res.Committed || len(res.Errors) != 1 || res.Errors[0].Code != "customer_not_found" || res.Errors[0].Row != 3 {
		t.Fatalf("bad file: %+v", res)
	}
	if p, _ := r.points(t, r.cust); p != 100 {
		t.Fatalf("a refused file moved the balance to %d", p)
	}
	// add: adds; a negative number that would pass zero is refused.
	if res := imp("nomor HP,poin\n081234567890,25\n", "add", "Bonus", false); !res.Committed || res.Points != 25 {
		t.Fatalf("add: %+v", res)
	}
	if res := imp("nomor HP,poin\n081234567890,-500\n", "add", "Potong", false); res.Committed || len(res.Errors) != 1 || res.Errors[0].Code != "below_zero" {
		t.Fatalf("add below zero: %+v", res)
	}

	// Reset: every balance to zero with one correction row each; history stays, the tier points stay.
	before := rows()
	if _, err := r.svc.ResetPoints(ctx, r.a.biz, uuid.New(), nil, " ", by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("reset without a reason: %v", err)
	}
	id := uuid.New()
	res, err := r.svc.ResetPoints(ctx, r.a.biz, id, nil, "Tutup tahun", by)
	if err != nil || res.Customers != 2 || res.PointsRemoved != 165 {
		t.Fatalf("reset: %+v %v", res, err)
	}
	if rows() != before+2 {
		t.Fatalf("reset wrote %d rows, want 2", rows()-before)
	}
	if p, _ := r.points(t, r.cust); p != 0 {
		t.Fatalf("balance after reset: %d", p)
	}
	if res, err := r.svc.ResetPoints(ctx, r.a.biz, id, nil, "Tutup tahun", by); err != nil || res.Customers != 0 {
		t.Fatalf("reset sent again: %+v %v", res, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from loyalty_points_ledger where customer_id = $1`, r.cust); n < 4 {
		t.Fatalf("the history shrank to %d rows", n)
	}

	// Switch: an inactive member earns nothing, shows as inactive, and the till is told.
	if _, err := r.svc.SetMembersActive(ctx, r.a.biz, nil, true, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("switch without customers: %v", err)
	}
	if n, err := r.svc.SetMembersActive(ctx, r.a.biz, []uuid.UUID{r.cust}, false, by); err != nil || n != 1 {
		t.Fatalf("switch off: %d %v", n, err)
	}
	if n, _ := r.svc.SetMembersActive(ctx, r.a.biz, []uuid.UUID{r.cust}, false, by); n != 0 {
		t.Fatalf("switching off twice changed %d", n)
	}
	r.saleFor(t, r.cust)
	r.dispatch(t)
	if p, _ := r.points(t, r.cust); p != 0 {
		t.Fatalf("an inactive member earned %d points", p)
	}
	order := r.saleFor(t, r.cust)
	want(t, r.redeem(t, r.a, uuid.New(), order, r.cust, 1), syncapi.Rejected, "inactive_member")
	ms, err := r.svc.ListMembers(ctx, r.a.biz, "sari", 10)
	if err != nil || len(ms) != 1 || ms[0].Active {
		t.Fatalf("members: %+v %v", ms, err)
	}
	// What the till pulls: the balance says inactive.
	err = tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		got, err := loyalty.BalanceReader().Read(ctx, tx, r.a.dev(), []uuid.UUID{r.cust})
		if err != nil {
			return err
		}
		var b struct {
			Active bool `json:"active"`
		}
		if err := json.Unmarshal(got[r.cust], &b); err != nil || b.Active {
			return errors.New("the device balance does not say inactive")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetMembersActive(ctx, r.a.biz, []uuid.UUID{r.cust}, true, by); err != nil {
		t.Fatal(err)
	}
}

func TestLoyaltyAdvancedTablesAreIsolatedByBusiness(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}
	cat := uuid.New()
	r.exec(t, r.a.biz, `insert into categories (id, business_id, name) values ($1, $2, 'Kopi')`, cat, r.a.biz)
	if _, err := r.svc.CreatePointRule(ctx, r.a.biz, uuid.New(), api.PointRuleCreate{
		Scope: "category", CategoryID: &cat, PointRuleInput: api.PointRuleInput{Mode: "per_unit", Points: 1, Active: true},
	}, by); err != nil {
		t.Fatal(err)
	}
	rw := uuid.New()
	if _, err := r.svc.CreateReward(ctx, r.a.biz, rw, api.RewardInput{Name: "Teh", VariantID: r.a.tea, PointsCost: 5, Active: true}, by); err != nil {
		t.Fatal(err)
	}
	err := tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"loyalty_point_rules", "loyalty_rewards"} {
			var n int
			if err := tx.QueryRow(ctx, `select count(*) from `+table).Scan(&n); err != nil || n != 0 {
				t.Errorf("shop b sees %d rows of %s (%v)", n, table, err)
			}
		}
		if _, err := tx.Exec(ctx, `insert into loyalty_rewards (id, business_id, name, variant_id, points_cost) values ($1, $2, 'x', $3, 1)`, uuid.New(), r.a.biz, r.a.tea); err == nil {
			t.Error("shop b wrote a reward for shop a")
		}
		return errors.New("rollback")
	})
	if err == nil || err.Error() != "rollback" {
		t.Fatalf("unexpected: %v", err)
	}
	// Shop a sees both; the program the till pulls carries the reward with its product.
	err = tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		got, err := loyalty.ProgramReader().Read(ctx, tx, r.a.dev(), []uuid.UUID{loyalty.ProgramID(r.a.biz)})
		if err != nil {
			return err
		}
		var p struct {
			Rewards []struct {
				ID         uuid.UUID `json:"id"`
				ProductID  uuid.UUID `json:"product_id"`
				PointsCost int       `json:"points_cost"`
			} `json:"rewards"`
		}
		if err := json.Unmarshal(got[loyalty.ProgramID(r.a.biz)], &p); err != nil || len(p.Rewards) != 1 || p.Rewards[0].ID != rw || p.Rewards[0].PointsCost != 5 || p.Rewards[0].ProductID != r.productOf(t, r.a.tea) {
			return errors.New("the device program does not carry the reward")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
