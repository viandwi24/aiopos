//go:build integration

package main

// PAR-09 staff.commission end to end over real Postgres: a sale and a refund pushed by a tablet, the outbox
// dispatcher, the commission ledger, the admin service, the report and row level security as pos_app.

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/commission"
	"pos/api/internal/modules/commission/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

type commissionRig struct {
	*cashWorld
	found      *foundation
	svc        *commission.Service
	catDrink   uuid.UUID
	prodKopi   uuid.UUID // coffee variant's product
	prodTeh    uuid.UUID // tea variant's product, in category catDrink
	shift      uuid.UUID
	from, to   string
	actorOwner api.Actor
}

func newCommissionRig(t *testing.T) *commissionRig {
	t.Helper()
	c := newCashWorld(t) // every module is on for both shops, commission included
	run := tenant.New(c.d.App)
	found, err := newFoundation(run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r := &commissionRig{cashWorld: c, found: found, svc: commission.NewService(run, found.Modules), catDrink: uuid.New(), prodTeh: uuid.New()}
	r.exec(t, c.a.biz, `insert into categories (id, business_id, name) values ($1, $2, 'Minuman')`, r.catDrink, c.a.biz)
	r.exec(t, c.a.biz, `insert into products (id, business_id, name, category_id) values ($1, $2, 'Teh', $3)`, r.prodTeh, c.a.biz, r.catDrink)
	r.exec(t, c.a.biz, `update product_variants set product_id = $1 where id = $2`, r.prodTeh, c.a.tea)
	if err := tenant.New(c.d.App).ReadTx(context.Background(), c.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select product_id from product_variants where id = $1`, c.a.coffee).Scan(&r.prodKopi)
	}); err != nil {
		t.Fatal(err)
	}
	r.shift = c.open(t, c.cashier, 100000)
	r.from = time.Now().UTC().Add(-48 * time.Hour).Format("2006-01-02")
	r.to = time.Now().UTC().Add(48 * time.Hour).Format("2006-01-02")
	return r
}

func (r *commissionRig) dispatch(t *testing.T) {
	t.Helper()
	settle(t, r.found, r.d.Owner, r.a.biz, r.b.biz)
}

// sellAs pushes the standard sale (2 x Rp15.000 coffee + 1 x Rp20.000 tea, tax added on top) closed by actor.
func (r *commissionRig) sellAs(t *testing.T, actor uuid.UUID) *sale {
	t.Helper()
	s := r.a.sale()
	at := time.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339Nano)
	s.order["shift_id"], s.order["created_at"], s.order["closed_at"], s.order["closed_by"], s.order["created_by"] = r.shift, at, at, actor, actor
	s.lines[1]["category_id"] = r.catDrink
	for _, l := range s.lines {
		l["created_at"] = at
	}
	id := s.id()
	s.payments = []map[string]any{{"id": uuid.New(), "order_id": id, "method_code": "cash", "amount": 55500, "tendered": 55500, "change_due": 0, "created_at": at}}
	want(t, r.push(t, r.a, actor, s), syncapi.Applied, "")
	return s
}

func (r *commissionRig) refundLine(t *testing.T, s *sale, line int, total int64) {
	t.Helper()
	body := refundBody(s.id(), r.shift, "returned", total, []map[string]any{rline(s.lines[line]["id"].(uuid.UUID), "1")}, rpay("cash", total))
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, body), syncapi.Applied, "")
}

func (r *commissionRig) report(t *testing.T, biz uuid.UUID, member *uuid.UUID, outlets []uuid.UUID) api.Report {
	t.Helper()
	rep, err := r.svc.Report(context.Background(), biz, api.ReportQuery{From: r.from, To: r.to, MembershipID: member, Outlets: outlets, Detail: true})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func (r *commissionRig) group(t *testing.T, name string, bp int32) uuid.UUID {
	t.Helper()
	d, err := r.svc.CreateGroup(context.Background(), r.a.biz, api.Actor{}, api.GroupInput{Name: name, RateBP: bp})
	if err != nil {
		t.Fatal(err)
	}
	return d.Group.ID
}

func (r *commissionRig) join(t *testing.T, group, staff uuid.UUID) {
	t.Helper()
	from := time.Now().UTC().Add(-72 * time.Hour).Format("2006-01-02")
	if _, err := r.svc.CreateMember(context.Background(), r.a.biz, api.Actor{}, api.MemberInput{MembershipID: staff, GroupID: group, ValidFrom: from}); err != nil {
		t.Fatal(err)
	}
}

func (r *commissionRig) rule(t *testing.T, group uuid.UUID, scope string, target *uuid.UUID, bp int32) {
	t.Helper()
	if _, err := r.svc.PutRule(context.Background(), r.a.biz, api.Actor{}, group, api.RuleInput{Scope: scope, TargetID: target, RateBP: bp}); err != nil {
		t.Fatal(err)
	}
}

func (r *commissionRig) ledgerRows(t *testing.T, biz uuid.UUID) int {
	return r.count(t, biz, `select count(*) from commission_ledger`)
}

func TestCommissionPercentPrecedenceRefundAndIdempotency(t *testing.T) {
	r := newCommissionRig(t)
	// Default 5%, "all" 2%, category Minuman 10%: coffee (no category) takes the "all" rule, tea the category rule.
	g := r.group(t, "Kasir", 500)
	r.rule(t, g, api.ScopeAll, nil, 200)
	r.rule(t, g, api.ScopeCategory, &r.catDrink, 1000)
	r.join(t, g, r.cashier)

	s := r.sellAs(t, r.cashier)
	r.dispatch(t)
	rep := r.report(t, r.a.biz, nil, nil)
	if len(rep.Rows) != 1 || rep.Rows[0].MembershipID != r.cashier {
		t.Fatalf("rows %+v", rep.Rows)
	}
	// coffee 30.000 x 2% = 600; tea 20.000 x 10% = 2.000 (tax is on top, so the base is the net value).
	if row := rep.Rows[0]; row.SalesBase != 50000 || row.Earned != 2600 || row.Commission != 2600 || row.OrderCount != 1 || row.TakenBack != 0 {
		t.Fatalf("after the sale: %+v", row)
	}
	if len(rep.Entries) != 2 {
		t.Fatalf("%d entries, want 2", len(rep.Entries))
	}

	// The same order announced again, and the same sale pushed again, add nothing.
	r.event(t, s.id())
	r.push(t, r.a, r.cashier, s) // a resent sale (new mutation id) is a no-op
	r.dispatch(t)
	if n := r.ledgerRows(t, r.a.biz); n != 2 {
		t.Fatalf("%d ledger rows after a repeated order.paid, want 2", n)
	}

	// A product rule beats the category rule (and 0 switches commission off); changing a rule does not
	// rewrite what is already in the ledger.
	r.rule(t, g, api.ScopeProduct, &r.prodTeh, 1500)
	s2 := r.sellAs(t, r.cashier)
	r.dispatch(t)
	rep = r.report(t, r.a.biz, nil, nil)
	if row := rep.Rows[0]; row.Earned != 2600+600+3000 || row.OrderCount != 2 {
		t.Fatalf("after the second sale: %+v", row)
	}
	r.rule(t, g, api.ScopeProduct, &r.prodTeh, 0)
	r.sellAs(t, r.cashier)
	r.dispatch(t)
	if row := r.report(t, r.a.biz, nil, nil).Rows[0]; row.Earned != 2600+3600+600 {
		t.Fatalf("a product rule of 0 must earn nothing on tea: %+v", row)
	}

	// One coffee of the first sale comes back: Rp15.000 at the 2% the sale used, taken back as a negative
	// row (-300), though the rules say something else now.
	r.rule(t, g, api.ScopeProduct, &r.prodKopi, 9000)
	r.refundLine(t, s, 0, 16650)
	r.dispatch(t)
	rep = r.report(t, r.a.biz, nil, nil)
	row := rep.Rows[0]
	if row.TakenBack != -300 || row.RefundBase != -15000 || row.Commission != 2600+3600+600-300 {
		t.Fatalf("after the refund: %+v", row)
	}
	var refunds int
	for _, e := range rep.Entries {
		if e.Kind == "refund" {
			refunds++
			if e.Amount != -300 || e.BaseAmount != -15000 || e.RateBP != 200 {
				t.Fatalf("refund entry %+v", e)
			}
		}
	}
	if refunds != 1 {
		t.Fatalf("%d refund entries, want 1", refunds)
	}
	r.event(t, s.id()) // a late repeat of the sale does not bring the refunded commission back
	r.dispatch(t)
	if got := r.report(t, r.a.biz, nil, nil).Rows[0].Commission; got != 2600+3600+600-300 {
		t.Fatalf("commission %d after a repeat", got)
	}

	// The report is the ledger by staff: nobody else earned anything, and a filter on someone else is empty.
	other := r.supervisor
	if rows := r.report(t, r.a.biz, &other, nil).Rows; len(rows) != 0 {
		t.Fatalf("rows for a staff member with no commission: %+v", rows)
	}
	_ = s2
}

// event announces a paid order again, the way core/sales does (a redelivery or a second subscriber's retry).
func (r *commissionRig) event(t *testing.T, order uuid.UUID) {
	t.Helper()
	ev, err := events.New("order.paid", r.a.biz, map[string]any{"order_id": order, "total": 55500})
	if err != nil {
		t.Fatal(err)
	}
	ev.OutletID = uuid.NullUUID{UUID: r.a.outlet, Valid: true}
	if err := tenant.New(r.d.App).Tx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error { return events.Publish(ctx, tx, ev) }); err != nil {
		t.Fatal(err)
	}
}

func TestCommissionRoundsHalfUpPerLine(t *testing.T) {
	r := newCommissionRig(t)
	g := r.group(t, "Setengah", 0)
	// 0,05%: two coffees (Rp30.000) earn 15; one coffee back (Rp15.000) is 7,5, rounded half up to 8.
	r.rule(t, g, api.ScopeProduct, &r.prodKopi, 5)
	r.join(t, g, r.cashier)
	s := r.sellAs(t, r.cashier)
	r.refundLine(t, s, 0, 16650)
	r.dispatch(t)
	row := r.report(t, r.a.biz, nil, nil).Rows[0]
	if row.Earned != 15 || row.TakenBack != -8 || row.Commission != 7 {
		t.Fatalf("%+v, want earned 15, taken back -8, net 7", row)
	}
}

func TestCommissionStaffOutsideAGroupEarnsNothingAndArchivedGroupStops(t *testing.T) {
	r := newCommissionRig(t)
	g := r.group(t, "Kasir", 1000)
	r.join(t, g, r.cashier)
	r.sellAs(t, r.supervisor) // the supervisor is in no group
	r.dispatch(t)
	if n := r.ledgerRows(t, r.a.biz); n != 0 {
		t.Fatalf("a sale by someone in no group wrote %d rows", n)
	}
	r.sellAs(t, r.cashier)
	r.dispatch(t)
	if n := r.ledgerRows(t, r.a.biz); n != 2 {
		t.Fatalf("%d rows, want 2", n)
	}
	// An archived group earns nothing new; the rows already written stay.
	if _, err := r.svc.UpdateGroup(context.Background(), r.a.biz, api.Actor{}, g, api.GroupUpdate{Name: "Kasir", RateBP: 1000, Archived: true}); err != nil {
		t.Fatal(err)
	}
	r.sellAs(t, r.cashier)
	r.dispatch(t)
	if n := r.ledgerRows(t, r.a.biz); n != 2 {
		t.Fatalf("%d rows after archiving, want 2", n)
	}
	if got := r.report(t, r.a.biz, nil, nil).Rows[0].Commission; got != 5000 {
		t.Fatalf("commission %d, want 5000 (10%% of 50.000)", got)
	}
}

func TestCommissionModuleOffWritesNothingAndRefusesTheAdmin(t *testing.T) {
	w := newBareSalesWorld(t) // every module off
	run := tenant.New(w.d.App)
	found, err := newFoundation(run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	svc := commission.NewService(run, found.Modules)
	if _, err := svc.ListGroups(context.Background(), w.a.biz, false); err == nil {
		t.Fatal("the admin worked with the module off")
	} else {
		wantProblem(t, err, "module_not_active")
	}
	if _, err := svc.Report(context.Background(), w.a.biz, api.ReportQuery{From: "2026-01-01", To: "2026-01-02"}); err == nil {
		t.Fatal("the report worked with the module off")
	}
	// Configuration put in place by hand (as if the module had been on and was switched off).
	g, m := uuid.New(), uuid.New()
	w.exec(t, w.a.biz, `insert into commission_groups (id, business_id, name, rate_bp) values ($1, $2, 'Kasir', 1000)`, g, w.a.biz)
	w.exec(t, w.a.biz, `insert into commission_members (id, business_id, membership_id, group_id, valid_from) values ($1, $2, $3, $4, current_date - 3)`, m, w.a.biz, w.a.cashier, g)
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	settle(t, found, w.d.Owner, w.a.biz)
	if n := w.count(t, w.a.biz, `select count(*) from commission_ledger`); n != 0 {
		t.Fatalf("the module was off and wrote %d ledger rows", n)
	}
	// Switched on later: it is not recounted (sales made while it was off stay out), new ones count.
	if _, err := found.Modules.Enable(context.Background(), w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	settle(t, found, w.d.Owner, w.a.biz)
	if n := w.count(t, w.a.biz, `select count(*) from commission_ledger`); n != 0 {
		t.Fatalf("switching on recounted %d rows", n)
	}
	want(t, w.push(t, w.a, w.a.cashier, w.a.sale()), syncapi.Applied, "")
	settle(t, found, w.d.Owner, w.a.biz)
	if n := w.count(t, w.a.biz, `select count(*) from commission_ledger`); n != 2 {
		t.Fatalf("%d rows after switching on, want 2", n)
	}
}

func TestCommissionIsolationBetweenBusinessesAndOutletScope(t *testing.T) {
	r := newCommissionRig(t)
	g := r.group(t, "Kasir", 1000)
	r.join(t, g, r.cashier)
	r.sellAs(t, r.cashier)
	r.dispatch(t)

	// The other business sees none of it, in the service and as pos_app straight in SQL.
	if rep := r.report(t, r.b.biz, nil, nil); len(rep.Rows) != 0 || len(rep.Entries) != 0 {
		t.Fatalf("business b sees %+v", rep)
	}
	for _, q := range []string{`select count(*) from commission_ledger`, `select count(*) from commission_groups`, `select count(*) from commission_members`, `select count(*) from commission_rules`} {
		var n int
		err := tenant.New(r.d.App).ReadTx(context.Background(), r.b.biz, func(ctx context.Context, tx pgx.Tx) error { return tx.QueryRow(ctx, q).Scan(&n) })
		if err != nil || n != 0 {
			t.Fatalf("%s as business b: %d %v", q, n, err)
		}
	}
	// Business b cannot reach a's group or put a's staff in its own group.
	if _, err := r.svc.GetGroup(context.Background(), r.b.biz, g); err == nil {
		t.Fatal("business b read a's group")
	}
	// (module is on for b too)
	gb, err := r.svc.CreateGroup(context.Background(), r.b.biz, api.Actor{}, api.GroupInput{Name: "B", RateBP: 100})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.CreateMember(context.Background(), r.b.biz, api.Actor{}, api.MemberInput{MembershipID: r.cashier, GroupID: gb.Group.ID, ValidFrom: "2026-01-01"})
	wantProblem(t, err, "commission_invalid")

	// Outlet scope: nil = all, the outlet of the sale = visible, another outlet or none = empty.
	if rows := r.report(t, r.a.biz, nil, []uuid.UUID{r.a.outlet}).Rows; len(rows) != 1 {
		t.Fatalf("own outlet: %+v", rows)
	}
	if rows := r.report(t, r.a.biz, nil, []uuid.UUID{r.a.otherOutlet}).Rows; len(rows) != 0 {
		t.Fatalf("other outlet: %+v", rows)
	}
	if rows := r.report(t, r.a.biz, nil, []uuid.UUID{}).Rows; len(rows) != 0 {
		t.Fatalf("no outlet: %+v", rows)
	}
}

func TestCommissionAdminValidation(t *testing.T) {
	r := newCommissionRig(t)
	ctx := context.Background()
	g := r.group(t, "Kasir", 500)

	_, err := r.svc.CreateGroup(ctx, r.a.biz, api.Actor{}, api.GroupInput{Name: " KASIR ", RateBP: 100})
	wantProblem(t, err, "commission_name_taken")
	_, err = r.svc.CreateGroup(ctx, r.a.biz, api.Actor{}, api.GroupInput{Name: "Terlalu", RateBP: 10001})
	wantProblem(t, err, "commission_invalid")
	_, err = r.svc.CreateGroup(ctx, r.a.biz, api.Actor{}, api.GroupInput{Name: "  ", RateBP: 1})
	wantProblem(t, err, "commission_invalid")
	// A resent id returns the same group and writes nothing.
	id := uuid.New()
	for i := 0; i < 2; i++ {
		d, err := r.svc.CreateGroup(ctx, r.a.biz, api.Actor{}, api.GroupInput{ID: id, Name: "Sekali", RateBP: 100})
		if err != nil || d.Group.ID != id {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	if n := r.count(t, r.a.biz, `select count(*) from commission_groups where id = $1`, id); n != 1 {
		t.Fatalf("%d groups with the id", n)
	}

	// Rules: scope and target must agree and exist; a second PUT changes the rate, it does not add one.
	_, err = r.svc.PutRule(ctx, r.a.biz, api.Actor{}, g, api.RuleInput{Scope: api.ScopeCategory, RateBP: 100})
	wantProblem(t, err, "commission_invalid")
	missing := uuid.New()
	_, err = r.svc.PutRule(ctx, r.a.biz, api.Actor{}, g, api.RuleInput{Scope: api.ScopeProduct, TargetID: &missing, RateBP: 100})
	wantProblem(t, err, "commission_invalid")
	_, err = r.svc.PutRule(ctx, r.a.biz, api.Actor{}, g, api.RuleInput{Scope: api.ScopeAll, TargetID: &missing, RateBP: 100})
	wantProblem(t, err, "commission_invalid")
	_, err = r.svc.PutRule(ctx, r.a.biz, api.Actor{}, g, api.RuleInput{Scope: api.ScopeAll, RateBP: 10001})
	wantProblem(t, err, "commission_invalid")
	r.rule(t, g, api.ScopeAll, nil, 100)
	r.rule(t, g, api.ScopeAll, nil, 300)
	r.rule(t, g, api.ScopeCategory, &r.catDrink, 700)
	d, err := r.svc.GetGroup(ctx, r.a.biz, g)
	if err != nil || len(d.Rules) != 2 {
		t.Fatalf("rules %+v %v", d.Rules, err)
	}
	var named bool
	for _, rule := range d.Rules {
		if rule.Scope == api.ScopeAll && rule.RateBP != 300 {
			t.Fatalf("rate %d, want 300", rule.RateBP)
		}
		if rule.Scope == api.ScopeCategory && rule.TargetName != nil && *rule.TargetName == "Minuman" {
			named = true
		}
	}
	if !named {
		t.Fatal("the category rule has no target name")
	}
	if err := r.svc.DeleteRule(ctx, r.a.biz, api.Actor{}, g, d.Rules[0].ID); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, r.svc.DeleteRule(ctx, r.a.biz, api.Actor{}, g, d.Rules[0].ID), "commission_not_found")

	// Members: ranges of one staff member do not overlap; an unknown staff or group, and an archived group, are refused.
	in := api.MemberInput{MembershipID: r.cashier, GroupID: g, ValidFrom: "2026-01-01", ValidTo: "2026-01-31"}
	m, err := r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, in)
	if err != nil || m.StaffName != "Sari" || m.ValidTo != "2026-01-31" {
		t.Fatalf("member %+v %v", m, err)
	}
	_, err = r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: r.cashier, GroupID: g, ValidFrom: "2026-01-31"})
	wantProblem(t, err, "commission_member_overlap")
	next, err := r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: r.cashier, GroupID: g, ValidFrom: "2026-02-01"})
	if err != nil || next.ValidTo != "" {
		t.Fatalf("open ended member %+v %v", next, err)
	}
	_, err = r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: r.cashier, GroupID: g, ValidFrom: "2025-12-01"})
	wantProblem(t, err, "commission_member_overlap") // open ended
	_, err = r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: uuid.New(), GroupID: g, ValidFrom: "2026-01-01"})
	wantProblem(t, err, "commission_invalid")
	_, err = r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: r.supervisor, GroupID: uuid.New(), ValidFrom: "2026-01-01"})
	wantProblem(t, err, "commission_invalid")
	_, err = r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: r.supervisor, GroupID: g, ValidFrom: "2026-03-01", ValidTo: "2026-02-01"})
	wantProblem(t, err, "commission_invalid")
	_, err = r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: r.supervisor, GroupID: g, ValidFrom: "bukan tanggal"})
	wantProblem(t, err, "commission_invalid")
	// Closing the first range is an update that never overlaps itself; moving the staff is refused.
	in.ValidTo = "2026-01-15"
	if _, err := r.svc.UpdateMember(ctx, r.a.biz, api.Actor{}, m.ID, in); err != nil {
		t.Fatal(err)
	}
	in.MembershipID = r.supervisor
	_, err = r.svc.UpdateMember(ctx, r.a.biz, api.Actor{}, m.ID, in)
	wantProblem(t, err, "commission_invalid")
	if err := r.svc.DeleteMember(ctx, r.a.biz, api.Actor{}, next.ID); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, r.svc.DeleteMember(ctx, r.a.biz, api.Actor{}, next.ID), "commission_not_found")
	if _, err := r.svc.UpdateGroup(ctx, r.a.biz, api.Actor{}, g, api.GroupUpdate{Name: "Kasir", RateBP: 500, Archived: true}); err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.CreateMember(ctx, r.a.biz, api.Actor{}, api.MemberInput{MembershipID: r.supervisor, GroupID: g, ValidFrom: "2026-01-01"})
	wantProblem(t, err, "commission_invalid")
	list, _ := r.svc.ListGroups(ctx, r.a.biz, false)
	for _, x := range list {
		if x.ID == g {
			t.Fatal("an archived group is listed")
		}
	}
	if all, _ := r.svc.ListGroups(ctx, r.a.biz, true); len(all) != len(list)+1 {
		t.Fatalf("%d groups with archived, %d without", len(all), len(list))
	}

	// The audit log records the changes.
	if n := r.count(t, r.a.biz, `select count(*) from audit_log where action like 'commission.%'`); n < 8 {
		t.Fatalf("%d audit rows", n)
	}

	// Report periods: a range the wrong way round, a date that is not one, and one longer than a year.
	for _, q := range []api.ReportQuery{{From: "2026-02-01", To: "2026-01-01"}, {From: "x", To: "2026-01-01"}, {From: "2025-01-01", To: "2026-06-01"}} {
		if _, err := r.svc.Report(ctx, r.a.biz, q); err == nil {
			t.Fatalf("report %+v accepted", q)
		}
	}
}

func TestCommissionExportMatchesReport(t *testing.T) {
	r := newCommissionRig(t)
	g := r.group(t, "Kasir", 1000)
	r.join(t, g, r.cashier)
	r.sellAs(t, r.cashier)
	r.dispatch(t)
	q := api.ReportQuery{From: r.from, To: r.to}
	f, err := r.svc.Export(context.Background(), r.a.biz, q, "csv")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(f.Data)).ReadAll()
	if err != nil || len(rows) != 3 { // header, one staff, total
		t.Fatalf("csv %v %v", rows, err)
	}
	if rows[1][0] != "Sari" || rows[1][7] != "5000" || rows[2][0] != "Total" || rows[2][7] != "5000" {
		t.Fatalf("csv rows %v", rows)
	}
	if !strings.HasPrefix(f.FileName, "komisi-") || f.ContentType != "text/csv; charset=utf-8" {
		t.Fatalf("file %s %s", f.FileName, f.ContentType)
	}
	q.Detail = true
	d, err := r.svc.Export(context.Background(), r.a.biz, q, "csv")
	if err != nil {
		t.Fatal(err)
	}
	if rows, _ := csv.NewReader(bytes.NewReader(d.Data)).ReadAll(); len(rows) != 3 { // header and two lines
		t.Fatalf("detail csv %v", rows)
	}
	if _, err := r.svc.Export(context.Background(), r.a.biz, q, "xlsx"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Export(context.Background(), r.a.biz, q, "pdf"); err == nil {
		t.Fatal("pdf accepted")
	}
}
