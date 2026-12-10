//go:build integration

package main

// A sale pushed by a device (order.complete), through core/sync and the sales handler main.go
// registers, over real Postgres. It lives in cmd/api because only the composition root may join a
// domain implementation to core/sync (scripts/check-boundaries.ts).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
)

// tenantShop is one business with the people and things a sale needs. Tax is 11% added on top and
// service charge applies to dine_in only, so 2 x Rp15.000 + 1 x Rp20.000 = Rp50.000 is Rp55.500.
type tenantShop struct {
	biz, outlet, otherOutlet, device    uuid.UUID
	cashier, disabled, elsewhere, other uuid.UUID // memberships; other belongs to the second business
	coffee, tea                         uuid.UUID // variants: Rp15.000 (cost 6.000) and Rp20.000
	drawer, shift                       uuid.UUID
}

type salesWorld struct {
	d   *dbtest.DB
	svc *coresync.Service
	a   tenantShop
	b   tenantShop
	seq int64
}

// newSalesWorld is the core cashier world with every compiled-in module switched on for both shops
// (module-system.md section 5, rule 3): when a core test fails here, a module is at fault. When the
// test ends, the dispatcher delivers what the test published and no delivery may have failed.
func newSalesWorld(t *testing.T) *salesWorld {
	t.Helper()
	w := newBareSalesWorld(t)
	found, err := newFoundation(tenant.New(w.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, sh := range []tenantShop{w.a, w.b} {
		for _, key := range found.Registry.Keys() {
			if _, err := found.Modules.Enable(ctx, sh.biz, key, platformapi.Actor{}); err != nil {
				t.Fatalf("enable %s: %v", key, err)
			}
		}
	}
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		settle(t, found, w.d.Owner, w.a.biz, w.b.biz)
		for _, sh := range []tenantShop{w.a, w.b} {
			if n := w.count(t, sh.biz, `select count(*) from event_deliveries where status <> 'done'`); n != 0 {
				t.Errorf("%d deliveries failed or died with the modules on", n)
			}
		}
	})
	return w
}

// settle runs the outbox dispatcher until the businesses have no event it has not touched yet (an
// event whose subscriber failed has a delivery row and waits for its retry; that is not "untouched"). The
// dispatcher takes an event only once no transaction older than it is open anywhere in the cluster
// (pg_snapshot_xmin), so under a busy parallel `go test ./...` the first pass can find nothing yet.
func settle(t *testing.T, found *foundation, owner *pgxpool.Pool, bizs ...uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if err := found.Jobs.RunOnce(ctx, "outbox.dispatch"); err != nil {
			t.Errorf("dispatch: %v", err)
			return
		}
		pending := 0
		for _, biz := range bizs {
			tx, err := owner.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var n int
			if _, err = tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err == nil {
				err = tx.QueryRow(ctx, `select count(*) from outbox_events o where o.published_at is null and not exists
					(select 1 from event_deliveries d where d.business_id = o.business_id and d.event_id = o.id)`).Scan(&n)
			}
			tx.Rollback(ctx) //nolint:errcheck
			if err != nil {
				t.Fatal(err)
			}
			pending += n
		}
		if pending == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("%d events still undelivered after 20s", pending)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// newBareSalesWorld has every module off, for tests of a module's own switch.
func newBareSalesWorld(t *testing.T) *salesWorld {
	t.Helper()
	d := dbtest.New(t)
	w := &salesWorld{d: d, svc: coresync.New(tenant.New(d.App), nil)}
	registerSyncHandlers(w.svc)
	w.a = w.shop(t, "KMG")
	w.b = w.shop(t, "KMG")
	w.a.other = w.b.cashier
	return w
}

func (w *salesWorld) exec(t *testing.T, biz uuid.UUID, q string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func (w *salesWorld) shop(t *testing.T, code string) tenantShop {
	t.Helper()
	s := tenantShop{biz: uuid.New(), outlet: uuid.New(), otherOutlet: uuid.New(), device: uuid.New(),
		cashier: uuid.New(), disabled: uuid.New(), elsewhere: uuid.New(),
		coffee: uuid.New(), tea: uuid.New(), drawer: uuid.New(), shift: uuid.New()}
	user, product := uuid.New(), uuid.New()
	w.exec(t, s.biz, `insert into users (id, phone, password_hash, full_name) values ($1, $2, 'x', 'Pemilik')`, user, "+62"+fmt.Sprint(user.ID())+"1")
	w.exec(t, s.biz, `insert into businesses (id, name, business_type, created_by) values ($1, 'Kopi', 'fnb', $2)`, s.biz, user)
	w.exec(t, s.biz, `insert into business_settings (business_id, tax_rate_bp, tax_inclusive, service_charge_bp, rounding_mode)
		values ($1, 1100, false, 500, 'none')`, s.biz)
	w.exec(t, s.biz, `insert into outlets (id, business_id, code, name) values ($1, $3, $4, 'Utama'), ($2, $3, 'ZZZ', 'Cabang')`, s.outlet, s.otherOutlet, s.biz, code)
	w.exec(t, s.biz, `insert into memberships (id, business_id, display_name, role, all_outlets, status) values
		($1, $4, 'Sari', 'cashier', true, 'active'),
		($2, $4, 'Budi', 'cashier', true, 'disabled'),
		($3, $4, 'Wati', 'cashier', false, 'active')`, s.cashier, s.disabled, s.elsewhere, s.biz)
	w.exec(t, s.biz, `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, s.biz, s.elsewhere, s.otherOutlet)
	w.exec(t, s.biz, `insert into devices (id, business_id, outlet_id, code, name, platform, token_hash, paired_by)
		values ($1, $2, $3, 'K1', 'Kasir', 'web', $4, $5)`, s.device, s.biz, s.outlet, uuid.NewString(), s.cashier)
	w.exec(t, s.biz, `insert into products (id, business_id, name) values ($1, $2, 'Kopi')`, product, s.biz)
	w.exec(t, s.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price, cost) values
		($1, $3, $4, true, $5, 15000, 6000), ($2, $3, $4, false, $6, 20000, null)`, s.coffee, s.tea, s.biz, product, "S"+s.coffee.String(), "S"+s.tea.String())
	w.exec(t, s.biz, `insert into cash_drawers (id, business_id, outlet_id, name, device_id) values ($1, $2, $3, 'Laci', $4)`, s.drawer, s.biz, s.outlet, s.device)
	w.exec(t, s.biz, `insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, opened_by, opened_at, opening_cash)
		values ($1, $2, $3, $4, $5, $6, now(), 100000)`, s.shift, s.biz, s.outlet, s.drawer, s.device, s.cashier)
	return s
}

func (s tenantShop) dev() syncapi.Device {
	return syncapi.Device{BusinessID: s.biz, OutletID: s.outlet, ID: s.device, Role: syncapi.RoleCashier}
}

// sale is a payload the way the cashier app builds it; tweak the fields a test is about.
type sale struct {
	order     map[string]any
	lines     []map[string]any
	discounts []map[string]any // nil: the key is left out (an app from before CORE-12)
	payments  []map[string]any
}

func (s tenantShop) sale() *sale {
	id := uuid.New()
	now := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	return &sale{
		order: map[string]any{
			"id": id, "number": "KMG-K1-261206-" + fmt.Sprintf("%04d", id.ID()%9000+1), "channel": "pos", "order_type": "takeaway",
			"shift_id": s.shift, "status": "paid", "tax_rate_bp": 1100, "tax_inclusive": false, "tax_includes_service": false,
			"service_charge_bp": 500, "rounding_mode": "none", "rounding_unit": 100,
			"subtotal": 50000, "discount_total": 0, "service_charge_total": 0, "tax_total": 5500, "rounding": 0, "total": 55500,
			"paid_total": 55500, "created_by": s.cashier, "created_at": now, "closed_by": s.cashier, "closed_at": now,
		},
		lines: []map[string]any{
			{"id": uuid.New(), "order_id": id, "product_id": uuid.New(), "variant_id": s.coffee, "product_name": "Kopi", "variant_name": "",
				"qty": 2, "unit_price": 15000, "tax_exempt": false, "note": "", "status": "active", "created_at": now, "gross": 30000, "line_discount": 0, "order_discount_alloc": 0, "net": 30000},
			{"id": uuid.New(), "order_id": id, "product_id": uuid.New(), "variant_id": s.tea, "product_name": "Teh", "variant_name": "",
				"qty": 1, "unit_price": 20000, "tax_exempt": false, "note": "tanpa gula", "status": "active", "created_at": now, "gross": 20000, "line_discount": 0, "order_discount_alloc": 0, "net": 20000},
		},
		payments: []map[string]any{
			{"id": uuid.New(), "order_id": id, "shift_id": s.shift, "method_code": "cash", "status": "captured", "amount": 55500, "tendered": 60000, "change_due": 4500, "created_by": s.cashier, "created_at": now},
		},
	}
}

func (s *sale) id() uuid.UUID { return s.order["id"].(uuid.UUID) }

func (s *sale) raw() json.RawMessage {
	body := map[string]any{"order": s.order, "lines": s.lines, "payments": s.payments}
	if s.discounts != nil {
		body["discounts"] = s.discounts
	}
	b, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return b
}

func (w *salesWorld) push(t *testing.T, sh tenantShop, actor uuid.UUID, s *sale) syncapi.Result {
	t.Helper()
	return w.pushRaw(t, sh, actor, uuid.New(), s.raw())
}

func (w *salesWorld) pushRaw(t *testing.T, sh tenantShop, actor, mutation uuid.UUID, raw json.RawMessage) syncapi.Result {
	t.Helper()
	w.seq++
	m := syncapi.Mutation{ID: mutation, DeviceSeq: w.seq, Type: "order.complete", CreatedAt: time.Now().Add(-time.Minute), ActorID: actor, Payload: raw}
	res, _, err := w.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push: %v %v", res, err)
	}
	return res[0]
}

func (w *salesWorld) count(t *testing.T, biz uuid.UUID, q string, args ...any) (n int) {
	t.Helper()
	ctx := context.Background()
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func (w *salesWorld) rows(t *testing.T, sh tenantShop) (orders, lines, payments, paid, captured int) {
	t.Helper()
	return w.count(t, sh.biz, `select count(*) from orders where business_id = $1`, sh.biz), w.count(t, sh.biz, `select count(*) from order_lines where business_id = $1`, sh.biz),
		w.count(t, sh.biz, `select count(*) from payments where business_id = $1`, sh.biz), w.count(t, sh.biz, `select count(*) from outbox_events where business_id = $1 and type = 'order.paid'`, sh.biz),
		w.count(t, sh.biz, `select count(*) from outbox_events where business_id = $1 and type = 'payment.captured'`, sh.biz)
}

func want(t *testing.T, got syncapi.Result, outcome syncapi.Outcome, code string) {
	t.Helper()
	if got.Outcome != outcome || got.Code != code {
		t.Fatalf("outcome %s/%q (%s), want %s/%q", got.Outcome, got.Code, got.Message, outcome, code)
	}
}

func (w *salesWorld) nothingWritten(t *testing.T, sh tenantShop) {
	t.Helper()
	if o, l, p, e1, e2 := w.rows(t, sh); o+l+p+e1+e2 != 0 {
		t.Fatalf("a refused sale left rows: %d orders, %d lines, %d payments, %d+%d events", o, l, p, e1, e2)
	}
}

func TestSaleIsStoredOnce(t *testing.T) {
	w := newSalesWorld(t)
	s := w.a.sale()
	m := uuid.New()
	want(t, w.pushRaw(t, w.a, w.a.cashier, m, s.raw()), syncapi.Applied, "")

	var (
		status, number, channel  string
		subtotal, tax, total, pd int64
		mismatch                 bool
		shift, closedBy          uuid.UUID
	)
	if err := w.d.Owner.QueryRow(context.Background(), `select status, number, channel, subtotal, tax_total, total, paid_total, total_mismatch, shift_id, closed_by
		from orders where id = $1`, s.id()).Scan(&status, &number, &channel, &subtotal, &tax, &total, &pd, &mismatch, &shift, &closedBy); err != nil {
		t.Fatal(err)
	}
	if status != "paid" || number != s.order["number"] || channel != "pos" || subtotal != 50000 || tax != 5500 || total != 55500 || pd != 55500 || mismatch {
		t.Fatalf("order %s %s %s %d %d %d %d mismatch=%v", status, number, channel, subtotal, tax, total, pd, mismatch)
	}
	if shift != w.a.shift || closedBy != w.a.cashier {
		t.Fatalf("shift %s closed_by %s", shift, closedBy)
	}
	var qty string
	var cost *int64
	if err := w.d.Owner.QueryRow(context.Background(), `select qty::text, cost_snapshot from order_lines where order_id = $1 and variant_id = $2`, s.id(), w.a.coffee).Scan(&qty, &cost); err != nil {
		t.Fatal(err)
	}
	if qty != "2.000" || cost == nil || *cost != 6000 {
		t.Fatalf("line qty %s cost %v", qty, cost)
	}
	var tendered, change int64
	if err := w.d.Owner.QueryRow(context.Background(), `select tendered, change_due from payments where order_id = $1`, s.id()).Scan(&tendered, &change); err != nil || tendered != 60000 || change != 4500 {
		t.Fatalf("payment %d %d %v", tendered, change, err)
	}
	if o, l, p, e1, e2 := w.rows(t, w.a); o != 1 || l != 2 || p != 1 || e1 != 1 || e2 != 1 {
		t.Fatalf("rows: %d orders %d lines %d payments %d order.paid %d payment.captured", o, l, p, e1, e2)
	}

	// The same mutation again is a duplicate; the same sale in a new mutation changes nothing.
	want(t, w.pushRaw(t, w.a, w.a.cashier, m, s.raw()), syncapi.Duplicate, "")
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	if o, l, p, e1, e2 := w.rows(t, w.a); o != 1 || l != 2 || p != 1 || e1 != 1 || e2 != 1 {
		t.Fatalf("after resends: %d orders %d lines %d payments %d order.paid %d payment.captured", o, l, p, e1, e2)
	}
}

func TestSaleSentTwiceAtOnceIsStoredOnce(t *testing.T) {
	w := newSalesWorld(t)
	s := w.a.sale()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: int64(1000 + i), Type: "order.complete", CreatedAt: time.Now(), ActorID: w.a.cashier, Payload: s.raw()}
			if res, _, err := w.svc.Push(context.Background(), w.a.dev(), []syncapi.Mutation{m}); err != nil || res[0].Outcome != syncapi.Applied {
				t.Errorf("push %d: %v %+v", i, err, res)
			}
		}()
	}
	wg.Wait()
	if o, l, p, e1, e2 := w.rows(t, w.a); o != 1 || l != 2 || p != 1 || e1 != 1 || e2 != 1 {
		t.Fatalf("rows: %d orders %d lines %d payments %d order.paid %d payment.captured", o, l, p, e1, e2)
	}
}

func TestServerRecomputesTotals(t *testing.T) {
	w := newSalesWorld(t)
	s := w.a.sale()
	s.order["total"], s.order["tax_total"] = 50000, 0 // a device that forgot the tax
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.NeedsReview, "total_mismatch")
	var total int64
	var mismatch bool
	if err := w.d.Owner.QueryRow(context.Background(), `select total, total_mismatch from orders where id = $1`, s.id()).Scan(&total, &mismatch); err != nil || total != 55500 || !mismatch {
		t.Fatalf("the server's total is kept: %d mismatch=%v %v", total, mismatch, err)
	}

	short := w.a.sale()
	short.payments[0]["amount"], short.payments[0]["tendered"], short.payments[0]["change_due"] = 50000, 50000, 0
	want(t, w.push(t, w.a, w.a.cashier, short), syncapi.NeedsReview, "payment_short")

	// Service charge follows the order type of the cart: dine_in is charged, takeaway is not.
	dine := w.a.sale()
	dine.order["order_type"] = "dine_in"
	want(t, w.push(t, w.a, w.a.cashier, dine), syncapi.NeedsReview, "total_mismatch") // 50.000 + 2.500 service + 5.500 tax (not on service) = 58.000
	var service, dtotal int64
	if err := w.d.Owner.QueryRow(context.Background(), `select service_charge_total, total from orders where id = $1`, dine.id()).Scan(&service, &dtotal); err != nil || service != 2500 || dtotal != 58000 {
		t.Fatalf("service %d total %d %v", service, dtotal, err)
	}

	frac := w.a.sale()
	frac.lines = frac.lines[:1]
	frac.lines[0]["qty"], frac.lines[0]["gross"], frac.lines[0]["net"] = 0.5, 7500, 7500
	frac.order["subtotal"], frac.order["tax_total"], frac.order["total"] = 7500, 825, 8325
	frac.payments[0]["amount"], frac.payments[0]["tendered"], frac.payments[0]["change_due"] = 8325, 10000, 1675
	want(t, w.push(t, w.a, w.a.cashier, frac), syncapi.Applied, "")
}

func TestWhoMayCompleteASale(t *testing.T) {
	w := newSalesWorld(t)
	for _, c := range []struct {
		name  string
		actor uuid.UUID
		code  string
	}{
		{"disabled before the sale arrived", w.a.disabled, "actor_disabled"},
		{"works in another outlet only", w.a.elsewhere, "actor_outlet"},
	} {
		t.Run(c.name, func(t *testing.T) {
			want(t, w.push(t, w.a, c.actor, w.a.sale()), syncapi.NeedsReview, c.code) // money moved: kept, flagged
		})
	}
	for name, actor := range map[string]uuid.UUID{"a member of another business": w.a.other, "nobody": uuid.New()} {
		t.Run(name, func(t *testing.T) {
			before, _, _, _, _ := w.rows(t, w.a)
			want(t, w.push(t, w.a, actor, w.a.sale()), syncapi.Rejected, "unknown_actor")
			if after, _, _, _, _ := w.rows(t, w.a); after != before {
				t.Fatal("a sale by a stranger was stored")
			}
		})
	}
	// created_by that is no member is replaced by the cashier, and says so.
	s := w.a.sale()
	s.order["created_by"] = uuid.New()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.NeedsReview, "creator_unknown")
}

func TestSaleOfAnotherBusinessIsRefused(t *testing.T) {
	w := newSalesWorld(t)

	foreign := w.a.sale()
	foreign.lines[0]["variant_id"] = w.b.coffee // a variant of the other business
	want(t, w.push(t, w.a, w.a.cashier, foreign), syncapi.Rejected, "unknown_variant")
	w.nothingWritten(t, w.a)

	for field, id := range map[string]uuid.UUID{"business_id": w.b.biz, "outlet_id": w.b.outlet, "device_id": w.b.device} {
		s := w.a.sale()
		s.order[field] = id
		want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Rejected, "wrong_scope")
	}
	w.nothingWritten(t, w.a)

	// An order id already used by the other business cannot be taken, and the other business keeps its sale.
	theirs := w.b.sale()
	want(t, w.push(t, w.b, w.b.cashier, theirs), syncapi.Applied, "")
	clash := w.a.sale()
	clash.order["id"] = theirs.id()
	clash.lines[0]["order_id"], clash.lines[1]["order_id"], clash.payments[0]["order_id"] = theirs.id(), theirs.id(), theirs.id()
	want(t, w.push(t, w.a, w.a.cashier, clash), syncapi.Rejected, "order_id_taken")
	w.nothingWritten(t, w.a)
	if o, _, _, _, _ := w.rows(t, w.b); o != 1 {
		t.Fatalf("the other business has %d orders", o)
	}

	// Row level security: the business sees only its own sale.
	err := tenant.New(w.d.App).ReadTx(context.Background(), w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from orders`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("business A sees %d orders of B: %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReceiptNumberFromTheDevice(t *testing.T) {
	w := newSalesWorld(t)
	first := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, first), syncapi.Applied, "")

	// The same number on another order: kept under a suffix, never lost.
	second := w.a.sale()
	second.order["number"] = first.order["number"]
	want(t, w.push(t, w.a, w.a.cashier, second), syncapi.NeedsReview, "number_conflict")
	var number string
	if err := w.d.Owner.QueryRow(context.Background(), `select number from orders where id = $1`, second.id()).Scan(&number); err != nil || !strings.HasPrefix(number, first.order["number"].(string)+"~") {
		t.Fatalf("number %q %v", number, err)
	}

	// A number made for another outlet or device is flagged, and kept as it is.
	other := w.a.sale()
	other.order["number"] = "ABC-K9-261206-0001"
	want(t, w.push(t, w.a, w.a.cashier, other), syncapi.NeedsReview, "number_foreign")

	// Another business may use the same number: unique per business.
	want(t, w.push(t, w.b, w.b.cashier, w.b.sale()), syncapi.Applied, "")
	same := w.b.sale()
	same.order["number"] = first.order["number"]
	want(t, w.push(t, w.b, w.b.cashier, same), syncapi.Applied, "")
}

func TestShiftOfTheSale(t *testing.T) {
	w := newSalesWorld(t)
	known := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, known), syncapi.Applied, "")

	// A shift the server has not been told about yet (shift.open is a separate mutation): the sale is
	// taken, linked to nothing, and the claim is kept.
	unknown, claimed := w.a.sale(), uuid.New()
	unknown.order["shift_id"] = claimed
	want(t, w.push(t, w.a, w.a.cashier, unknown), syncapi.Applied, "")
	var shift *uuid.UUID
	var ext string
	if err := w.d.Owner.QueryRow(context.Background(), `select shift_id, ext->>'claimed_shift_id' from orders where id = $1`, unknown.id()).Scan(&shift, &ext); err != nil || shift != nil || ext != claimed.String() {
		t.Fatalf("shift %v claimed %q %v", shift, ext, err)
	}

	none := w.a.sale()
	none.order["shift_id"] = nil // the business switched the shift rule off
	want(t, w.push(t, w.a, w.a.cashier, none), syncapi.Applied, "")
}

func TestOnlyWellFormedSalesAreApplied(t *testing.T) {
	w := newSalesWorld(t)
	for name, c := range map[string]struct {
		mutate func(*sale)
		code   string
	}{
		"no lines":       {func(s *sale) { s.lines = nil }, "no_lines"},
		"no payments":    {func(s *sale) { s.payments = nil }, "no_payments"},
		"no order id":    {func(s *sale) { s.order["id"] = uuid.Nil }, "invalid_payload"},
		"no number":      {func(s *sale) { s.order["number"] = "" }, "invalid_payload"},
		"four decimals":  {func(s *sale) { s.lines[0]["qty"] = 1.2345 }, "invalid_quantity"},
		"zero quantity":  {func(s *sale) { s.lines[0]["qty"] = 0 }, "invalid_quantity"},
		"negative price": {func(s *sale) { s.lines[0]["unit_price"] = -1 }, "invalid_payload"},
		"huge sale":      {func(s *sale) { s.lines[0]["unit_price"] = 2_000_000_000; s.lines[0]["qty"] = 5 }, "amount_too_large"},
		"qris without intent": {func(s *sale) {
			s.payments[0]["method_code"] = "qris"
			delete(s.payments[0], "tendered")
			delete(s.payments[0], "change_due")
		}, "qris_intent_invalid"}, // CORE-17: QRIS money must name the intent the server saw paid
		"cash without change": {func(s *sale) { delete(s.payments[0], "change_due") }, "invalid_payload"},
		"zero payment":        {func(s *sale) { s.payments[0]["amount"] = 0 }, "invalid_payload"},
		"payment of another":  {func(s *sale) { s.payments[0]["order_id"] = uuid.New() }, "payment_wrong_order"},
		"line of another":     {func(s *sale) { s.lines[0]["order_id"] = uuid.New() }, "invalid_payload"},
		"unknown tax rate":    {func(s *sale) { s.order["tax_rate_bp"] = 20000 }, "invalid_payload"},
		"unknown order type":  {func(s *sale) { s.order["order_type"] = "drive_thru" }, "invalid_payload"},
	} {
		t.Run(name, func(t *testing.T) {
			s := w.a.sale()
			c.mutate(s)
			want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Rejected, c.code)
			w.nothingWritten(t, w.a)
		})
	}
	want(t, w.pushRaw(t, w.a, w.a.cashier, uuid.New(), json.RawMessage(`"nope"`)), syncapi.Rejected, "invalid_payload")

	// A payment id that is already taken refuses the whole sale; no half sale is left.
	first := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, first), syncapi.Applied, "")
	again := w.a.sale()
	again.payments[0]["id"] = first.payments[0]["id"]
	want(t, w.push(t, w.a, w.a.cashier, again), syncapi.Rejected, "payment_id_taken")
	if o, l, p, _, _ := w.rows(t, w.a); o != 1 || l != 2 || p != 1 {
		t.Fatalf("a refused sale left rows: %d orders %d lines %d payments", o, l, p)
	}
}

func TestDiscountIsFlaggedNotTrusted(t *testing.T) {
	w := newSalesWorld(t)
	s := w.a.sale()
	s.lines[0]["line_discount"], s.lines[0]["gross"], s.lines[0]["net"] = 3000, 30000, 27000
	s.order["discount_total"], s.order["subtotal"], s.order["tax_total"], s.order["total"] = 3000, 47000, 5170, 52170
	s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 52170, 60000, 7830
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.NeedsReview, "discount_unverified")
	var disc int64
	if err := w.d.Owner.QueryRow(context.Background(), `select discount_total from orders where id = $1`, s.id()).Scan(&disc); err != nil || disc != 3000 {
		t.Fatalf("discount %d %v", disc, err)
	}
}
