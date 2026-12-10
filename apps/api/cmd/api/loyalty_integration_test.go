//go:build integration

package main

// MOD-05 loyalty.promo end to end over real Postgres: a sale pushed by a tablet, the outbox
// dispatcher, the points ledger, the redeem mutation, the admin service and row level security as
// pos_app. It lives in cmd/api because only the composition root joins core, the registry and jobs.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/loyalty"
	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

type loyaltyRig struct {
	*salesWorld
	found *foundation
	svc   *loyalty.Service
	cust  uuid.UUID // a customer of shop a
}

// newLoyaltyRig has the module on for shop a only; shop b keeps it off.
func newLoyaltyRig(t *testing.T) *loyaltyRig {
	t.Helper()
	w := newBareSalesWorld(t)
	run := tenant.New(w.d.App)
	found, err := newFoundation(run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	registerLoyaltySync(w.svc, found.Modules)
	if _, err := found.Modules.Enable(context.Background(), w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	r := &loyaltyRig{salesWorld: w, found: found, svc: loyalty.NewService(run, found.Modules), cust: uuid.New()}
	w.exec(t, w.a.biz, `insert into customers (id, business_id, name, phone, created_at) values ($1, $2, 'Bu Sari', '08123', now())`, r.cust, w.a.biz)
	return r
}

func (r *loyaltyRig) dispatch(t *testing.T) {
	t.Helper()
	settle(t, r.found, r.d.Owner, r.a.biz, r.b.biz)
}

func (r *loyaltyRig) points(t *testing.T, customer uuid.UUID) (points, lifetime int64) {
	t.Helper()
	ctx := context.Background()
	tx, err := r.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", r.a.biz.String()); err != nil {
		t.Fatal(err)
	}
	err = tx.QueryRow(ctx, `select points, lifetime_points from loyalty_balances where customer_id = $1`, customer).Scan(&points, &lifetime)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return points, lifetime
}

func (r *loyaltyRig) ledger(t *testing.T) int {
	t.Helper()
	return r.count(t, r.a.biz, `select count(*) from loyalty_points_ledger`)
}

// event writes a core event the way core/sales does.
func (r *loyaltyRig) event(t *testing.T, typ string, payload map[string]any) {
	t.Helper()
	ev, err := events.New(typ, r.a.biz, payload)
	if err != nil {
		t.Fatal(err)
	}
	ev.OutletID = uuid.NullUUID{UUID: r.a.outlet, Valid: true}
	if err := tenant.New(r.d.App).Tx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error { return events.Publish(ctx, tx, ev) }); err != nil {
		t.Fatal(err)
	}
}

func (r *loyaltyRig) redeem(t *testing.T, sh tenantShop, mutation, order, customer uuid.UUID, points int64) syncapi.Result {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"order_id": order, "customer_id": customer, "points": points})
	r.seq++
	m := syncapi.Mutation{ID: mutation, DeviceSeq: r.seq, Type: api.MutationRedeem, CreatedAt: time.Now().Add(-time.Minute), ActorID: sh.cashier, Payload: raw}
	res, _, err := r.salesWorld.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push redeem: %v %v", res, err)
	}
	return res[0]
}

func TestLoyaltyEarnsOnPaidOrderAndTakesBackOnRefund(t *testing.T) {
	r := newLoyaltyRig(t)

	// Rp55.500 with the default rule (Rp10.000 = 1 poin) is 5 points; a sale without a customer earns nothing.
	s := r.a.sale()
	s.order["customer_id"] = r.cust
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	want(t, r.push(t, r.a, r.a.cashier, r.a.sale()), syncapi.Applied, "")
	r.dispatch(t)
	if p, l := r.points(t, r.cust); p != 5 || l != 5 {
		t.Fatalf("after the sale: %d points, %d lifetime; want 5/5", p, l)
	}
	if n := r.ledger(t); n != 1 {
		t.Fatalf("%d ledger rows, want 1", n)
	}

	// The same order announced again (another event, same order) earns nothing more.
	r.event(t, "order.paid", map[string]any{"order_id": s.id(), "total": 55500, "customer_id": r.cust})
	r.dispatch(t)
	if p, _ := r.points(t, r.cust); p != 5 || r.ledger(t) != 1 {
		t.Fatalf("a repeated order.paid changed the points: %d", p)
	}

	// A part refund takes back its share (25.000 of 55.500 of 5 points = 2,25, floored to 2), once.
	refund := uuid.New()
	part := map[string]any{"refund_id": refund, "order_id": s.id(), "total": 25000, "order_status": "partially_refunded"}
	r.event(t, "refund.created", part)
	r.event(t, "refund.created", part) // delivered twice
	r.dispatch(t)
	if p, l := r.points(t, r.cust); p != 3 || l != 3 {
		t.Fatalf("after the part refund: %d points, %d lifetime; want 3/3", p, l)
	}

	// The refund that closes the order takes the rest.
	r.event(t, "refund.created", map[string]any{"refund_id": uuid.New(), "order_id": s.id(), "total": 30500, "order_status": "refunded"})
	r.dispatch(t)
	if p, l := r.points(t, r.cust); p != 0 || l != 0 {
		t.Fatalf("after the full refund: %d points, %d lifetime; want 0/0", p, l)
	}

	// The ledger is append-only, even for the table owner.
	if _, err := r.d.Owner.Exec(context.Background(), `update loyalty_points_ledger set points = 99`); err == nil {
		t.Fatal("the ledger accepted an update")
	}
	if _, err := r.d.Owner.Exec(context.Background(), `delete from loyalty_points_ledger`); err == nil {
		t.Fatal("the ledger accepted a delete")
	}
}

func TestLoyaltyTierMultipliesEarnedPoints(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}
	if _, err := r.svc.CreateTier(ctx, r.a.biz, uuid.New(), api.TierInput{Name: "Perak", MinPoints: 5, MultiplierBP: 20000}, by); err != nil {
		t.Fatal(err)
	}
	first := r.a.sale()
	first.order["customer_id"] = r.cust
	want(t, r.push(t, r.a, r.a.cashier, first), syncapi.Applied, "")
	r.dispatch(t)
	second := r.a.sale()
	second.order["customer_id"] = r.cust
	want(t, r.push(t, r.a, r.a.cashier, second), syncapi.Applied, "")
	r.dispatch(t)
	// 5 points made the customer Perak (from 5), so the second sale earns 5 x 2 = 10.
	if p, l := r.points(t, r.cust); p != 15 || l != 15 {
		t.Fatalf("%d points, %d lifetime; want 15/15", p, l)
	}
	d, err := r.svc.Member(ctx, r.a.biz, r.cust, nil, 10)
	if err != nil || d.Member.Tier == nil || d.Member.Tier.Name != "Perak" || len(d.Entries) != 2 {
		t.Fatalf("member detail: %+v, %v", d, err)
	}
}

// saleFor stores a plain sale of shop a for the customer and returns its order id: a redemption belongs to a sale.
func (r *loyaltyRig) saleFor(t *testing.T, customer uuid.UUID) uuid.UUID {
	t.Helper()
	s := r.a.sale()
	s.order["customer_id"] = customer
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	return s.id()
}

func TestLoyaltyRedeemIsIdempotentAndRejectsOverdraw(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), 50, "bonus awal", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	order := r.saleFor(t, r.cust)
	m := uuid.New()
	want(t, r.redeem(t, r.a, m, order, r.cust, 20), syncapi.Applied, "")
	if p, _ := r.points(t, r.cust); p != 30 {
		t.Fatalf("%d points after redeeming 20 of 50", p)
	}
	// Resent, and sent again under another mutation id for the same order: taken once.
	want(t, r.redeem(t, r.a, m, order, r.cust, 20), syncapi.Duplicate, "")
	want(t, r.redeem(t, r.a, uuid.New(), order, r.cust, 20), syncapi.Applied, "")
	if p, _ := r.points(t, r.cust); p != 30 {
		t.Fatalf("a second redeem of the same order changed the balance: %d", p)
	}

	// More than the server has: rejected with a code, nothing written.
	before := r.ledger(t)
	want(t, r.redeem(t, r.a, uuid.New(), r.saleFor(t, r.cust), r.cust, 31), syncapi.Rejected, api.RejectInsufficientPoints)
	if p, _ := r.points(t, r.cust); p != 30 || r.ledger(t) != before {
		t.Fatalf("a rejected redeem left traces: %d points, %d rows", p, r.ledger(t))
	}
	want(t, r.redeem(t, r.a, uuid.New(), uuid.New(), uuid.New(), 1), syncapi.Rejected, api.RejectUnknownCustomer)
	want(t, r.redeem(t, r.a, uuid.New(), uuid.New(), r.cust, 0), syncapi.Rejected, api.RejectInvalidPayload)
	// A redemption needs its sale on the server, and the sale must be this customer's.
	want(t, r.redeem(t, r.a, uuid.New(), uuid.New(), r.cust, 1), syncapi.Rejected, api.RejectUnknownOrder)
	other := uuid.New()
	r.exec(t, r.a.biz, `insert into customers (id, business_id, name, created_at) values ($1, $2, 'Pak Budi', now())`, other, r.a.biz)
	want(t, r.redeem(t, r.a, uuid.New(), r.saleFor(t, r.cust), other, 1), syncapi.Rejected, api.RejectOrderCustomer)
	// Shop b has the module off.
	want(t, r.redeem(t, r.b, uuid.New(), uuid.New(), r.cust, 1), syncapi.Rejected, api.RejectModuleInactive)

	// A bill that took points and is then voided gives them back, once.
	r.dispatch(t) // the plain sales above earned their own points; settle them first
	beforeVoid, _ := r.points(t, r.cust)
	r.event(t, "order.voided", map[string]any{"order_id": order, "reason_code": "mistake"})
	r.event(t, "order.voided", map[string]any{"order_id": order, "reason_code": "mistake"})
	r.dispatch(t)
	// The 20 redeemed points of that order come back, once, and what it earned (5) goes.
	if p, _ := r.points(t, r.cust); p != beforeVoid+20-5 {
		t.Fatalf("%d points after the void, want %d", p, beforeVoid+20-5)
	}
}

func TestLoyaltyPointsAreIsolatedByBusiness(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), 10, "uji", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	// Shop b's transaction as pos_app sees none of shop a's rows, and cannot write one for shop a.
	err := tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"loyalty_points_ledger", "loyalty_balances", "loyalty_settings", "loyalty_tiers", "loyalty_promos"} {
			var n int
			if err := tx.QueryRow(ctx, `select count(*) from `+table).Scan(&n); err != nil || n != 0 {
				t.Errorf("shop b sees %d rows of %s (%v)", n, table, err)
			}
		}
		_, err := tx.Exec(ctx, `insert into loyalty_balances (business_id, customer_id, points) values ($1, $2, 99)`, r.a.biz, r.cust)
		if err == nil {
			t.Error("shop b wrote a balance for shop a")
		}
		return errors.New("rollback")
	})
	if err == nil || err.Error() != "rollback" {
		t.Fatalf("unexpected: %v", err)
	}
	// The admin service of shop b: the module is off there.
	if _, err := r.svc.GetSettings(ctx, r.b.biz); !loyaltyCode(err, "module_not_active") {
		t.Fatalf("settings of a shop with the module off: %v", err)
	}
}

func loyaltyCode(err error, code string) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code() == code
}

func TestLoyaltyAdminSettingsTiersPromosAndAdjust(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}

	s, err := r.svc.GetSettings(ctx, r.a.biz)
	if err != nil || !s.IsDefault || s.EarnAmount != 10000 || s.RedeemValue != 100 || s.RedeemMaxBP != 5000 {
		t.Fatalf("defaults: %+v, %v", s, err)
	}
	if _, err := r.svc.SaveSettings(ctx, r.a.biz, api.Settings{EarnAmount: 0, EarnPoints: 1, RedeemValue: 100, RedeemMinPoints: 1, RedeemMaxBP: 5000}, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("bad settings: %v", err)
	}
	s, err = r.svc.SaveSettings(ctx, r.a.biz, api.Settings{EarnAmount: 5000, EarnPoints: 2, RedeemValue: 50, RedeemMinPoints: 10, RedeemMaxBP: 3000}, by)
	if err != nil || s.IsDefault || s.EarnAmount != 5000 {
		t.Fatalf("saved: %+v, %v", s, err)
	}

	t1 := uuid.New()
	if _, err := r.svc.CreateTier(ctx, r.a.biz, t1, api.TierInput{Name: "Emas", MinPoints: 100, MultiplierBP: 12500}, by); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CreateTier(ctx, r.a.biz, uuid.New(), api.TierInput{Name: "Lain", MinPoints: 100, MultiplierBP: 10000}, by); !loyaltyCode(err, "loyalty_tier_taken") {
		t.Fatalf("same threshold: %v", err)
	}
	if _, err := r.svc.CreateTier(ctx, r.a.biz, uuid.New(), api.TierInput{Name: "Murah", MinPoints: 1, MultiplierBP: 9000}, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("multiplier below 1x: %v", err)
	}
	if _, err := r.svc.UpdateTier(ctx, r.a.biz, t1, api.TierInput{Name: "Emas", MinPoints: 100, MultiplierBP: 12500, Archived: true}, by); err != nil {
		t.Fatal(err)
	}
	if ts, _ := r.svc.ListTiers(ctx, r.a.biz); len(ts) != 0 {
		t.Fatalf("an archived tier is listed: %+v", ts)
	}

	pid := uuid.New()
	one, nine := int32(540), int32(1140)
	in := api.PromoInput{Name: "Happy hour", Active: true, DaysMask: 127, StartMinute: &one, EndMinute: &nine, Scope: "order", RewardKind: "percent", RewardValue: 1000}
	if _, err := r.svc.CreatePromo(ctx, r.a.biz, pid, in, by); err != nil {
		t.Fatal(err)
	}
	bad := in
	bad.Scope, bad.RewardKind, bad.RewardValue = "order", "percent", 10001
	if _, err := r.svc.CreatePromo(ctx, r.a.biz, uuid.New(), bad, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("percent over 100: %v", err)
	}
	unknown := uuid.New()
	bad = in
	bad.Scope, bad.ProductID = "items", &unknown
	if _, err := r.svc.CreatePromo(ctx, r.a.biz, uuid.New(), bad, by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("unknown product: %v", err)
	}
	ps, err := r.svc.ListPromos(ctx, r.a.biz)
	if err != nil || len(ps) != 1 || ps[0].Name != "Happy hour" {
		t.Fatalf("promos: %+v, %v", ps, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity in ('loyalty_program', 'loyalty_promo')`); n < 3 {
		t.Fatalf("devices were told %d times, want the settings, a tier and a promo at least", n)
	}

	// The devices get the program and the promo; an archived promo is gone for them.
	dev := r.a.dev()
	err = tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		got, err := loyalty.PromoReader().Read(ctx, tx, dev, []uuid.UUID{pid})
		if err != nil || len(got) != 1 {
			t.Errorf("promo read: %v, %v", got, err)
		}
		prog, err := loyalty.ProgramReader().Snapshot(ctx, tx, dev, uuid.Nil, 10)
		if err != nil || len(prog) != 1 {
			t.Errorf("program snapshot: %v, %v", prog, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	in.Archived = true
	if _, err := r.svc.UpdatePromo(ctx, r.a.biz, pid, in, by); err != nil {
		t.Fatal(err)
	}
	_ = tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		if got, _ := loyalty.PromoReader().Read(ctx, tx, dev, []uuid.UUID{pid}); len(got) != 0 {
			t.Errorf("an archived promo is still served: %v", got)
		}
		return nil
	})

	// Manual points: needs a note, and cannot take more than the balance.
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), 20, "", by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("adjust without a note: %v", err)
	}
	adj := uuid.New()
	m, err := r.svc.Adjust(ctx, r.a.biz, r.cust, adj, 20, "koreksi", by)
	if err != nil || m.Points != 20 {
		t.Fatalf("adjust: %+v, %v", m, err)
	}
	// The same call sent again (a dropped connection) counts once and answers with the balance.
	if m, err = r.svc.Adjust(ctx, r.a.biz, r.cust, adj, 20, "koreksi", by); err != nil || m.Points != 20 {
		t.Fatalf("adjust sent again: %+v, %v", m, err)
	}
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), -21, "terlalu banyak", by); !loyaltyCode(err, "loyalty_invalid") {
		t.Fatalf("overdraw by adjustment: %v", err)
	}
	ms, err := r.svc.ListMembers(ctx, r.a.biz, "sari", 10)
	if err != nil || len(ms) != 1 || ms[0].Points != 20 {
		t.Fatalf("members: %+v, %v", ms, err)
	}
	if _, err := r.svc.Member(ctx, r.a.biz, uuid.New(), nil, 10); !loyaltyCode(err, "loyalty_not_found") {
		t.Fatalf("unknown member: %v", err)
	}
}

// A discount that a module made ("modul:" reason) needs no supervisor even though the cashier's own
// limit is 0%; any other reason still does (CORE-12 rule 3).
// discountOn puts one order discount on a fresh sale of 50.000: a percent discount of `value` basis points
// or an amount of `value` rupiah, with the totals a device would have computed (tax 11%, no service on
// takeaway), so the only thing the server can object to is the discount itself.
func discountOn(s *sale, by uuid.UUID, reason string, kind string, value int64) {
	amount := value
	if kind == "percent" {
		amount = (50000*value + 5000) / 10000
	}
	net := 50000 - amount
	tax := (net*1100 + 5000) / 10000
	total := net + tax
	s.discounts = []map[string]any{{"id": uuid.New(), "order_line_id": nil, "kind": kind, "value": value, "amount": amount,
		"reason": reason, "created_by": by, "created_at": s.order["created_at"]}}
	a1 := amount * 30000 / 50000
	s.lines[0]["order_discount_alloc"], s.lines[0]["net"] = a1, 30000-a1
	s.lines[1]["order_discount_alloc"], s.lines[1]["net"] = amount-a1, 20000-(amount-a1)
	s.order["discount_total"], s.order["tax_total"], s.order["total"], s.order["paid_total"] = amount, tax, total, total
	s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = total, 100000, 100000-total
}

// A "modul:" discount skips the limit and the approval only when its module confirms it on the server.
// Everything else is an ordinary discount: the cashier's limit is 0%, so it is flagged for review.
func TestModuleDiscountsAreVerifiedByTheServer(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}
	promo := func(in api.PromoInput) uuid.UUID {
		t.Helper()
		id := uuid.New()
		if _, err := r.svc.CreatePromo(ctx, r.a.biz, id, in, by); err != nil {
			t.Fatal(err)
		}
		return id
	}
	base := api.PromoInput{Name: "Diskon 10%", Active: true, DaysMask: 127, Scope: "order", RewardKind: "percent", RewardValue: 1000}
	push := func(sh tenantShop, reason, kind string, value int64, customer *uuid.UUID) syncapi.Result {
		t.Helper()
		s := sh.sale()
		discountOn(s, sh.cashier, reason, kind, value)
		if customer != nil {
			s.order["customer_id"] = *customer
		}
		return r.push(t, sh, sh.cashier, s)
	}
	flagged := func(res syncapi.Result) { t.Helper(); want(t, res, syncapi.NeedsReview, "discount_unapproved") }
	cust := r.cust

	t.Run("a real promo that applies stands without approval", func(t *testing.T) {
		id := promo(base)
		want(t, push(r.a, api.ReasonPromoPrefix+id.String(), "percent", 1000, nil), syncapi.Applied, "")
	})
	t.Run("a promo that does not exist is an ordinary discount", func(t *testing.T) {
		flagged(push(r.a, api.ReasonPromoPrefix+uuid.NewString(), "percent", 1000, nil))
		flagged(push(r.a, api.ReasonPromoPrefix+"bukan-uuid", "percent", 1000, nil))
	})
	t.Run("an inactive promo is an ordinary discount", func(t *testing.T) {
		in := base
		in.Active = false
		flagged(push(r.a, api.ReasonPromoPrefix+promo(in).String(), "percent", 1000, nil))
	})
	t.Run("an archived promo is an ordinary discount", func(t *testing.T) {
		id := promo(base)
		in := base
		in.Archived = true
		if _, err := r.svc.UpdatePromo(ctx, r.a.biz, id, in, by); err != nil {
			t.Fatal(err)
		}
		flagged(push(r.a, api.ReasonPromoPrefix+id.String(), "percent", 1000, nil))
	})
	t.Run("a bigger discount than the promo gives is ordinary", func(t *testing.T) {
		id := promo(base)
		flagged(push(r.a, api.ReasonPromoPrefix+id.String(), "percent", 5000, nil))
		flagged(push(r.a, api.ReasonPromoPrefix+id.String(), "amount", 5000, nil))
	})
	t.Run("a promo whose conditions do not hold is ordinary", func(t *testing.T) {
		in := base
		in.MinSubtotal = 90000
		flagged(push(r.a, api.ReasonPromoPrefix+promo(in).String(), "percent", 1000, nil))
		in = base
		in.MembersOnly = true
		id := promo(in)
		flagged(push(r.a, api.ReasonPromoPrefix+id.String(), "percent", 1000, nil))
		want(t, push(r.a, api.ReasonPromoPrefix+id.String(), "percent", 1000, &cust), syncapi.Applied, "")
		// A customer id the business does not know is no member.
		stranger := uuid.New()
		flagged(push(r.a, api.ReasonPromoPrefix+id.String(), "percent", 1000, &stranger))
	})
	t.Run("a promo outside its schedule is ordinary", func(t *testing.T) {
		// The sale is stamped a minute ago, so "today" in Jakarta is the one weekday left out here.
		day := (int(time.Now().Add(-time.Minute).In(time.FixedZone("WIB", 7*3600)).Weekday()) + 6) % 7
		in := base
		in.DaysMask = int32(127 &^ (1 << day))
		flagged(push(r.a, api.ReasonPromoPrefix+promo(in).String(), "percent", 1000, nil))
		past := "2020-01-01"
		in = base
		in.EndsOn = &past
		flagged(push(r.a, api.ReasonPromoPrefix+promo(in).String(), "percent", 1000, nil))
	})

	// Points: 100 on the balance, 1 point = Rp100, at most 50% of the subtotal (250 points on 50.000).
	if _, err := r.svc.Adjust(ctx, r.a.biz, cust, uuid.New(), 100, "saldo uji", by); err != nil {
		t.Fatal(err)
	}
	t.Run("points the customer has are taken with the sale", func(t *testing.T) {
		want(t, push(r.a, api.ReasonRedeemPrefix+"20", "amount", 2000, &cust), syncapi.Applied, "")
		if p, _ := r.points(t, cust); p != 80 {
			t.Fatalf("%d points after redeeming 20 of 100 with the sale", p)
		}
	})
	t.Run("an inflated points discount is ordinary and takes nothing", func(t *testing.T) {
		before := r.ledger(t)
		flagged(push(r.a, api.ReasonRedeemPrefix+"20", "amount", 5000, &cust))
		flagged(push(r.a, api.ReasonRedeemPrefix+"20", "percent", 1000, &cust))
		flagged(push(r.a, api.ReasonRedeemPrefix+"020", "amount", 2000, &cust))
		if r.ledger(t) != before {
			t.Fatal("a refused points discount wrote to the ledger")
		}
	})
	t.Run("points the customer lacks, or without a customer, are ordinary", func(t *testing.T) {
		flagged(push(r.a, api.ReasonRedeemPrefix+"200", "amount", 20000, &cust))
		flagged(push(r.a, api.ReasonRedeemPrefix+"20", "amount", 2000, nil))
		stranger := uuid.New()
		flagged(push(r.a, api.ReasonRedeemPrefix+"20", "amount", 2000, &stranger))
		if p, _ := r.points(t, cust); p != 80 {
			t.Fatalf("balance moved to %d", p)
		}
	})
	t.Run("more than the owner's share of the subtotal is ordinary", func(t *testing.T) {
		if _, err := r.svc.Adjust(ctx, r.a.biz, cust, uuid.New(), 1000, "banyak", by); err != nil {
			t.Fatal(err)
		}
		before, _ := r.points(t, cust)
		flagged(push(r.a, api.ReasonRedeemPrefix+"300", "amount", 30000, &cust))
		if p, _ := r.points(t, cust); p != before {
			t.Fatalf("balance moved from %d to %d", before, p)
		}
	})
	t.Run("the redeem mutation after a verified sale takes nothing twice", func(t *testing.T) {
		s := r.a.sale()
		discountOn(s, r.a.cashier, api.ReasonRedeemPrefix+"10", "amount", 1000)
		s.order["customer_id"] = cust
		before, _ := r.points(t, cust)
		want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
		want(t, r.redeem(t, r.a, uuid.New(), s.id(), cust, 10), syncapi.Applied, "")
		if p, _ := r.points(t, cust); p != before-10 {
			t.Fatalf("%d points, want %d (taken once)", p, before-10)
		}
	})
	t.Run("a sale that is pushed again takes the points once", func(t *testing.T) {
		s := r.a.sale()
		discountOn(s, r.a.cashier, api.ReasonRedeemPrefix+"10", "amount", 1000)
		s.order["customer_id"] = cust
		before, _ := r.points(t, cust)
		want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
		r.push(t, r.a, r.a.cashier, s)
		if p, _ := r.points(t, cust); p != before-10 {
			t.Fatalf("%d points, want %d", p, before-10)
		}
	})

	t.Run("with the module off, every modul: discount is ordinary", func(t *testing.T) {
		flagged(push(r.b, api.ReasonPromoPrefix+uuid.NewString(), "percent", 1000, nil))
		flagged(push(r.b, api.ReasonRedeemPrefix+"20", "amount", 2000, nil))
		// The same promo that stands in shop a is nothing in shop b.
		id := promo(base)
		flagged(push(r.b, api.ReasonPromoPrefix+id.String(), "percent", 1000, nil))
	})
	t.Run("a module the core does not know is ordinary", func(t *testing.T) {
		flagged(push(r.a, "modul:lain:1", "percent", 1000, nil))
	})
}

// A redemption already taken with the sale (the verifier) must agree with the loyalty.redeem that follows.
func TestLoyaltyRedeemMustMatchTheRedemptionTakenWithTheSale(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), 100, "saldo", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	s := r.a.sale()
	discountOn(s, r.a.cashier, api.ReasonRedeemPrefix+"20", "amount", 2000)
	s.order["customer_id"] = r.cust
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	// Other points than the sale took: kept for review, nothing moves.
	res := r.redeem(t, r.a, uuid.New(), s.id(), r.cust, 5)
	want(t, res, syncapi.NeedsReview, api.ReviewRedeemMismatch)
	if p, _ := r.points(t, r.cust); p != 80 {
		t.Fatalf("%d points, want 80", p)
	}
}

// A refund that was handled before the earn (the module was off, or the first try died) leaves no points behind.
func TestLoyaltyLateEarnOfARefundedOrderEarnsNothing(t *testing.T) {
	r := newLoyaltyRig(t)
	order := r.saleFor(t, r.cust)
	r.exec(t, r.a.biz, `update orders set status = 'refunded' where id = $1`, order)
	r.event(t, "order.paid", map[string]any{"order_id": order, "total": 55500, "customer_id": r.cust})
	r.dispatch(t)
	if p, _ := r.points(t, r.cust); p != 0 {
		t.Fatalf("%d points for an order that is already refunded", p)
	}
}
