//go:build integration

package main

// PAR-09 advanced commission (staff per line, monthly tiers, payouts) and PAR-23 MDR over real Postgres.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/payments"
	paymentsapi "pos/api/internal/core/payments/api"
	platformcore "pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/commission/api"
	"pos/api/internal/platform/tenant"
)

func newCommissionAdvancedRig(t *testing.T) *commissionRig {
	t.Helper()
	r := newCommissionRig(t)
	registerCommissionSync(r.salesWorld.svc, r.found.Modules)
	return r
}

func (r *commissionRig) monthNow(t *testing.T) string {
	t.Helper()
	var tz string
	if err := tenant.New(r.d.App).ReadTx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select timezone from businesses where id = $1`, r.a.biz).Scan(&tz)
	}); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
	return time.Now().Add(-2 * time.Minute).In(loc).Format("2006-01")
}

func (r *commissionRig) assign(t *testing.T, s *sale, line int, staff uuid.UUID) syncapi.Result {
	t.Helper()
	return r.send(t, api.MutationLines, r.cashier, uuid.Nil, map[string]any{
		"order_id": s.id(), "lines": []map[string]any{{"line_id": s.lines[line]["id"], "staff_id": staff}},
	})
}

// visible counts rows as the application sees them (the pos_app role, so row level security applies).
func (r *commissionRig) visible(t *testing.T, biz uuid.UUID, q string) (n int) {
	t.Helper()
	if err := tenant.New(r.d.App).ReadTx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, q).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func commissionOf(rep api.Report, staff uuid.UUID) int64 {
	for _, row := range rep.Rows {
		if row.MembershipID == staff {
			return row.Commission
		}
	}
	return 0
}

func TestCommissionTiersBonusPayoutsAndCorrections(t *testing.T) {
	r := newCommissionAdvancedRig(t)
	ctx := context.Background()
	g := r.group(t, "Kasir", 200) // 2%
	r.join(t, g, r.cashier)
	// Targets of the month: from Rp40.000 net sales a 1% bonus on all of it, from Rp100.000 a 2% bonus.
	if _, err := r.svc.PutTiers(ctx, r.a.biz, api.Actor{}, g, []api.Tier{{MinBase: 100000, BonusRateBP: 200}, {MinBase: 40000, BonusRateBP: 100}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.PutTiers(ctx, r.a.biz, api.Actor{}, g, []api.Tier{{MinBase: 5, BonusRateBP: 0}}); err == nil {
		t.Fatal("a tier with a 0 bonus was accepted")
	}
	if _, err := r.svc.PutTiers(ctx, r.a.biz, api.Actor{}, g, []api.Tier{{MinBase: 5, BonusRateBP: 1}, {MinBase: 5, BonusRateBP: 2}}); err == nil {
		t.Fatal("two tiers with the same target were accepted")
	}
	// The failed calls above changed nothing: the two tiers are still there.
	d, err := r.svc.GetGroup(ctx, r.a.biz, g)
	if err != nil || len(d.Tiers) != 2 || d.Tiers[0].MinBase != 40000 {
		t.Fatalf("tiers %+v, err %v", d.Tiers, err)
	}

	r.sellAs(t, r.cashier) // net base Rp50.000
	r.dispatch(t)
	month := r.monthNow(t)
	rep, err := r.svc.Payable(ctx, r.a.biz, month)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 1 {
		t.Fatalf("rows %+v", rep.Rows)
	}
	row := rep.Rows[0]
	// 2% of 50.000 = 1.000 commission; the 40.000 target is reached: 1% of 50.000 = 500 bonus.
	if row.NetBase != 50000 || row.Commission != 1000 || row.Bonus != 500 || row.Due != 1500 || row.Status != api.PayUnpaid ||
		row.TierMinBase == nil || *row.TierMinBase != 40000 || row.NextTier == nil || row.NextTier.MinBase != 100000 {
		t.Fatalf("%+v", row)
	}

	pay := func(amount int64, reverses *uuid.UUID) (api.Payout, error) {
		return r.svc.RecordPayout(ctx, r.a.biz, api.Actor{}, api.PayoutInput{
			MembershipID: r.cashier, Month: month, Amount: amount, PaidOn: time.Now().UTC().Format("2006-01-02"), ReversesID: reverses,
		})
	}
	status := func() api.PayableRow {
		rep, err := r.svc.Payable(ctx, r.a.biz, month)
		if err != nil {
			t.Fatal(err)
		}
		return rep.Rows[0]
	}
	first, err := pay(1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := status(); s.Status != api.PayPartial || s.Paid != 1000 || s.Outstanding != 500 {
		t.Fatalf("after 1000: %+v", s)
	}
	// A resent id returns the payout already made and records nothing twice.
	again, err := r.svc.RecordPayout(ctx, r.a.biz, api.Actor{}, api.PayoutInput{ID: first.ID, MembershipID: r.cashier, Month: month, Amount: 1000, PaidOn: first.PaidOn})
	if err != nil || again.ID != first.ID {
		t.Fatalf("resend: %+v %v", again, err)
	}
	second, err := pay(500, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := status(); s.Status != api.PayPaid || s.Outstanding != 0 {
		t.Fatalf("after 1500: %+v", s)
	}
	// A correction is a new negative row pointing at the payout; it cannot exceed what is left of it.
	if _, err := pay(-600, &second.ID); err == nil {
		t.Fatal("a take-back above the payout was accepted")
	}
	if _, err := pay(-100, nil); err == nil {
		t.Fatal("a negative payout without reverses_id was accepted")
	}
	if _, err := pay(100, &second.ID); err == nil {
		t.Fatal("a positive payout with reverses_id was accepted")
	}
	if _, err := pay(0, nil); err == nil {
		t.Fatal("a zero payout was accepted")
	}
	if _, err := pay(-200, &second.ID); err != nil {
		t.Fatal(err)
	}
	if s := status(); s.Status != api.PayPartial || s.Paid != 1300 || s.Outstanding != 200 {
		t.Fatalf("after the correction: %+v", s)
	}
	if _, err := pay(-400, &second.ID); err == nil {
		t.Fatal("take-backs together above the payout were accepted")
	}
	list, err := r.svc.ListPayouts(ctx, r.a.biz, month, nil)
	if err != nil || len(list) != 3 {
		t.Fatalf("payouts %d, err %v", len(list), err)
	}
	// Payouts are never changed or deleted, even by the owner role of the database.
	for _, q := range []string{`update commission_payouts set amount = 1`, `delete from commission_payouts`} {
		tx, _ := r.d.Owner.Begin(ctx)
		_, _ = tx.Exec(ctx, "select set_config('app.business_id', $1, true)", r.a.biz.String())
		if _, err := tx.Exec(ctx, q); err == nil || false {
			t.Errorf("%s: %v, want it refused", q, err)
		}
		_ = tx.Rollback(ctx)
	}
	// The other business sees nothing of it.
	if n := r.visible(t, r.b.biz, `select count(*) from commission_payouts`); n != 0 {
		t.Fatalf("business b sees %d payouts", n)
	}
}

func TestCommissionStaffPerLineBeforeAndAfterTheSaleIsCounted(t *testing.T) {
	r := newCommissionAdvancedRig(t)
	ctx := context.Background()
	kasir := r.group(t, "Kasir", 1000)    // 10%
	stylist := r.group(t, "Penata", 2000) // 20%
	r.join(t, kasir, r.cashier)
	r.join(t, stylist, r.supervisor)

	// Named before the paid event is delivered: the tea line (Rp20.000) goes to the supervisor at 20%.
	s := r.sellAs(t, r.cashier)
	want(t, r.assign(t, s, 1, r.supervisor), syncapi.Applied, "")
	r.dispatch(t)
	rep := r.report(t, r.a.biz, nil, nil)
	if got := commissionOf(rep, r.cashier); got != 3000 { // 10% of coffee 30.000
		t.Fatalf("cashier %d, want 3000: %+v", got, rep.Rows)
	}
	if got := commissionOf(rep, r.supervisor); got != 4000 { // 20% of tea 20.000
		t.Fatalf("supervisor %d, want 4000", got)
	}
	// The same names again (a repeat) change nothing, and neither does naming someone else afterwards.
	want(t, r.assign(t, s, 1, r.supervisor), syncapi.Applied, "")
	want(t, r.assign(t, s, 1, r.cashier), syncapi.Applied, "")
	r.dispatch(t)
	if n := r.ledgerRows(t, r.a.biz); n != 2 {
		t.Fatalf("%d ledger rows, want 2", n)
	}

	// Named after the sale was counted: correction rows move the line, and the books still add up.
	s2 := r.sellAs(t, r.cashier)
	r.dispatch(t)
	before := commissionOf(r.report(t, r.a.biz, nil, nil), r.supervisor)
	want(t, r.assign(t, s2, 1, r.supervisor), syncapi.Applied, "")
	r.dispatch(t)
	rep = r.report(t, r.a.biz, nil, nil)
	if got := commissionOf(rep, r.supervisor) - before; got != 4000 {
		t.Fatalf("supervisor gained %d from the late name, want 4000", got)
	}
	if got := commissionOf(rep, r.cashier); got != 6000 { // coffee 30.000 x 10% twice; both tea lines moved away
		t.Fatalf("cashier %d, want 6000", got)
	}
	// A refund of a moved line takes the commission back from the staff member who holds it now.
	r.refundLine(t, s2, 1, 22200)
	r.dispatch(t)
	rep = r.report(t, r.a.biz, nil, nil)
	if got := commissionOf(rep, r.supervisor); got != 4000 { // 4000 (first sale) + 4000 - 4000 (refund)
		t.Fatalf("supervisor after the refund %d, want 4000", got)
	}
	if got := commissionOf(rep, r.cashier); got != 6000 {
		t.Fatalf("cashier after the refund %d, want 6000", got)
	}

	// Rejections: a line of another order, a stranger, an order of the other shop.
	bad := r.send(t, api.MutationLines, r.cashier, uuid.Nil, map[string]any{
		"order_id": s.id(), "lines": []map[string]any{{"line_id": uuid.New(), "staff_id": r.supervisor}},
	})
	want(t, bad, syncapi.Rejected, api.RejectUnknownLine)
	bad = r.send(t, api.MutationLines, r.cashier, uuid.Nil, map[string]any{
		"order_id": s.id(), "lines": []map[string]any{{"line_id": s.lines[0]["id"], "staff_id": uuid.New()}},
	})
	want(t, bad, syncapi.Rejected, api.RejectUnknownStaff)
	bad = r.send(t, api.MutationLines, r.cashier, uuid.Nil, map[string]any{"order_id": uuid.New(), "lines": []map[string]any{{"line_id": uuid.New(), "staff_id": r.supervisor}}})
	want(t, bad, syncapi.Rejected, api.RejectUnknownOrder)
	_ = ctx
}

func TestCommissionStaffPerLineRefusedWhileModuleIsOff(t *testing.T) {
	r := newCommissionAdvancedRig(t)
	s := r.sellAs(t, r.cashier)
	r.exec(t, r.a.biz, `delete from business_modules where module_key = 'staff.commission'`)
	want(t, r.assign(t, s, 0, r.supervisor), syncapi.Rejected, api.RejectModuleInactive)
}

func TestMdrTableReportRoundingAndHistory(t *testing.T) {
	r := newCommissionAdvancedRig(t)
	ctx := context.Background()
	run := tenant.New(r.d.App)
	pay := payments.New(run)
	rep := reports.New(run, platformcore.Business{})
	_ = rep
	r.exec(t, r.a.biz, `insert into payment_methods (id, business_id, code, name, kind, sort) values
		($1, $3, 'debit', 'Kartu debit', 'manual', 5), ($2, $3, 'dompet', 'Dompet digital', 'manual', 6) on conflict do nothing`, uuid.New(), uuid.New(), r.a.biz)

	// Empty until the owner types something.
	list, err := pay.ListMdr(ctx, r.a.biz)
	if err != nil || len(list) != 0 {
		t.Fatalf("mdr table %v, err %v: it must start empty", list, err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	older := time.Now().UTC().AddDate(0, 0, -5).Format("2006-01-02")
	add := func(code string, pct int32, fixed int64, from string) (paymentsapi.MdrRate, error) {
		return pay.AddMdr(ctx, r.a.biz, paymentsapi.MdrInput{MethodCode: code, PctBP: pct, FixedAmount: fixed, EffectiveFrom: from}, paymentsapi.Actor{})
	}
	for _, bad := range []struct {
		code  string
		pct   int32
		fixed int64
		from  string
	}{{"cash", 10, 0, today}, {"debit", 10001, 0, today}, {"debit", -1, 0, today}, {"debit", 10, -1, today}, {"debit", 10, 0, "kemarin"}} {
		if _, err := add(bad.code, bad.pct, bad.fixed, bad.from); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	if _, err := add("tidakada", 10, 0, today); err == nil {
		t.Error("an unknown method was accepted")
	}
	if _, err := add("debit", 70, 0, older); err != nil { // 0,7% from five days ago
		t.Fatal(err)
	}
	first, err := add("debit", 100, 250, today) // 1% + Rp250 from today
	if err != nil {
		t.Fatal(err)
	}
	if again, err := pay.AddMdr(ctx, r.a.biz, paymentsapi.MdrInput{ID: first.ID, MethodCode: "debit", PctBP: 100, FixedAmount: 250, EffectiveFrom: today}, paymentsapi.Actor{}); err != nil || again.ID != first.ID {
		t.Fatalf("resend: %+v %v", again, err)
	}
	if list, _ := pay.ListMdr(ctx, r.a.biz); len(list) != 2 {
		t.Fatalf("%d rows, want 2", len(list))
	}
	// Rows are never changed or deleted.
	for _, q := range []string{`update payment_mdr_rates set pct_bp = 1`, `delete from payment_mdr_rates`} {
		tx, _ := r.d.Owner.Begin(ctx)
		_, _ = tx.Exec(ctx, "select set_config('app.business_id', $1, true)", r.a.biz.String())
		if _, err := tx.Exec(ctx, q); err == nil {
			t.Errorf("%s was accepted", q)
		}
		_ = tx.Rollback(ctx)
	}
	if n := r.visible(t, r.b.biz, `select count(*) from payment_mdr_rates`); n != 0 {
		t.Fatalf("business b sees %d rows", n)
	}

	// Captured payments by card: five days ago Rp100.000 (0,7% = 700); today Rp100.000 (1.000 + 250 = 1.250) and
	// Rp1.375 (13,75 rounds up to 14, + 250 = 264); a wallet payment with no rate typed (gross only); and cash,
	// which never carries MDR.
	at := func(daysAgo int) time.Time { return time.Now().UTC().AddDate(0, 0, -daysAgo).Add(-time.Minute) }
	insert := func(code string, amount int64, when time.Time) {
		r.exec(t, r.a.biz, `insert into payments (id, business_id, outlet_id, method_code, status, amount, tendered, change_due, orphan, created_at)
			values ($1, $2, $3, $4, 'captured', $5, $5, 0, true, $6)`, uuid.New(), r.a.biz, r.a.outlet, code, amount, when)
	}
	insert("debit", 100000, at(5))
	insert("debit", 100000, at(0))
	insert("debit", 1375, at(0))
	insert("dompet", 50000, at(0))
	insert("cash", 80000, at(0))
	from := time.Now().UTC().AddDate(0, 0, -7).Format("2006-01-02")
	to := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	got, err := rep.MdrReport(ctx, r.a.biz, reportsapi.SalesQuery{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	byMethod := map[string]reportsapi.MdrRow{}
	for _, m := range got.Methods {
		byMethod[m.MethodCode] = m
	}
	if len(byMethod) != 2 {
		t.Fatalf("methods %+v: cash must not appear", got.Methods)
	}
	d := byMethod["debit"]
	if d.PaymentCount != 3 || d.Gross != 201375 || d.Mdr != 700+1250+264 || d.Net != 201375-2214 || d.UnratedAmount != 0 {
		t.Fatalf("debit %+v", d)
	}
	w := byMethod["dompet"]
	if w.Gross != 50000 || w.Mdr != 0 || w.UnratedAmount != 50000 || w.Net != 50000 {
		t.Fatalf("dompet %+v", w)
	}
	if got.Totals.Gross != 251375 || got.Totals.Mdr != 2214 || got.Totals.UnratedAmount != 50000 {
		t.Fatalf("totals %+v", got.Totals)
	}
	// History: five days ago still used the old rate (700), not today's.
	var old *reportsapi.MdrRow
	for i := range got.Days {
		if got.Days[i].MethodCode == "debit" && got.Days[i].Gross == 100000 && got.Days[i].Mdr == 700 {
			old = &got.Days[i]
		}
	}
	if old == nil {
		t.Fatalf("days %+v: the old day should keep its 0,7%% rate", got.Days)
	}
	// Another business has no payments and no rates.
	other, err := rep.MdrReport(ctx, r.b.biz, reportsapi.SalesQuery{From: from, To: to})
	if err != nil || other.Totals.Gross != 0 {
		t.Fatalf("business b %+v, err %v", other.Totals, err)
	}
	// A correction on the same day is a newer row: the latest typed row of the day wins.
	if _, err := add("debit", 50, 0, today); err != nil {
		t.Fatal(err)
	}
	got, _ = rep.MdrReport(ctx, r.a.biz, reportsapi.SalesQuery{From: from, To: to})
	for _, m := range got.Methods {
		if m.MethodCode == "debit" && m.Mdr != 700+500+7 { // 0,5% of 100.000 = 500; of 1.375 = 6,875 -> 7
			t.Fatalf("after the same-day correction debit mdr is %d, want 1207", m.Mdr)
		}
	}
}

// Review finding 3: editing the tiers later never changes the bonus of a month that already had its own version.
func TestCommissionTierEditDoesNotChangePastMonths(t *testing.T) {
	r := newCommissionAdvancedRig(t)
	ctx := context.Background()
	g := r.group(t, "Kasir", 200)
	r.join(t, g, r.cashier)
	if _, err := r.svc.PutTiers(ctx, r.a.biz, api.Actor{}, g, []api.Tier{{MinBase: 40000, BonusRateBP: 100}}); err != nil {
		t.Fatal(err)
	}
	r.sellAs(t, r.cashier) // net base 50.000
	r.dispatch(t)
	month := r.monthNow(t)
	bonus := func(m string) int64 {
		rep, err := r.svc.Payable(ctx, r.a.biz, m)
		if err != nil || len(rep.Rows) != 1 {
			t.Fatalf("%s: %+v %v", m, rep.Rows, err)
		}
		return rep.Rows[0].Bonus
	}
	if got := bonus(month); got != 500 {
		t.Fatalf("bonus %d, want 500", got)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := r.d.Owner.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Pretend that version was written in an earlier month, as the December edit would find it in November.
	first, _ := time.Parse("2006-01", month)
	prev := first.AddDate(0, -1, 0).Format("2006-01-02")
	exec(`update commission_tiers set effective_from = $1`, prev)
	exec(`update commission_tier_sets set effective_from = $1`, prev)
	// The edit of this month starts a new version (5%); the old one stays as it was.
	if _, err := r.svc.PutTiers(ctx, r.a.biz, api.Actor{}, g, []api.Tier{{MinBase: 40000, BonusRateBP: 500}}); err != nil {
		t.Fatal(err)
	}
	if got := bonus(month); got != 2500 {
		t.Fatalf("this month after the edit: bonus %d, want 2500", got)
	}
	var old int
	if err := r.d.Owner.QueryRow(ctx, `select count(*) from commission_tiers where effective_from = $1 and bonus_rate_bp = 100`, prev).Scan(&old); err != nil || old != 1 {
		t.Fatalf("old version rows %d, err %v", old, err)
	}
	// Seen from the month the old version covers (the new one starts later), the bonus is still the old 1%.
	exec(`update commission_tiers set effective_from = $1 where bonus_rate_bp = 500`, first.AddDate(0, 1, 0).Format("2006-01-02"))
	exec(`update commission_tier_sets set effective_from = $1 where effective_from = $2`, first.AddDate(0, 1, 0).Format("2006-01-02"), first.Format("2006-01-02"))
	if got := bonus(month); got != 500 {
		t.Fatalf("a month before the edit: bonus %d, want 500", got)
	}
	// An empty list removes the tiers from this month on, not before.
	exec(`delete from commission_tiers where bonus_rate_bp = 500`)
	exec(`delete from commission_tier_sets where effective_from > $1`, first.Format("2006-01-02"))
	if _, err := r.svc.PutTiers(ctx, r.a.biz, api.Actor{}, g, nil); err != nil {
		t.Fatal(err)
	}
	if got := bonus(month); got != 0 {
		t.Fatalf("after clearing: bonus %d, want 0", got)
	}
}

// Review finding 2: two corrections of one payout at the same time cannot take back more than it paid.
func TestCommissionConcurrentPayoutReversalsStayWithinThePayout(t *testing.T) {
	r := newCommissionAdvancedRig(t)
	ctx := context.Background()
	g := r.group(t, "Kasir", 200)
	r.join(t, g, r.cashier)
	r.sellAs(t, r.cashier)
	r.dispatch(t)
	month := r.monthNow(t)
	paidOn := time.Now().UTC().Format("2006-01-02")
	orig, err := r.svc.RecordPayout(ctx, r.a.biz, api.Actor{}, api.PayoutInput{MembershipID: r.cashier, Month: month, Amount: 1000, PaidOn: paidOn})
	if err != nil {
		t.Fatal(err)
	}
	const n = 6
	var wg sync.WaitGroup
	oks := make([]bool, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.svc.RecordPayout(ctx, r.a.biz, api.Actor{}, api.PayoutInput{MembershipID: r.cashier, Month: month, Amount: -600, PaidOn: paidOn, ReversesID: &orig.ID})
			oks[i] = err == nil
		}()
	}
	wg.Wait()
	done := 0
	for _, ok := range oks {
		if ok {
			done++
		}
	}
	if done != 1 {
		t.Fatalf("%d corrections of 600 succeeded against a payout of 1000, want exactly 1", done)
	}
	var net int64
	if err := r.d.Owner.QueryRow(ctx, `select sum(amount) from commission_payouts`).Scan(&net); err != nil || net != 400 {
		t.Fatalf("net %d, err %v", net, err)
	}
}
