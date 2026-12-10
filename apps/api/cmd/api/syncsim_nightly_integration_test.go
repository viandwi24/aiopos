//go:build integration && nightly

package main

// US-145: the long sync simulation, run every night (and by hand before a release).
//
//	cd apps/api && go test -tags 'integration nightly' -run TestNightlySyncConvergence -timeout 30m -v ./cmd/api
//
// Several virtual tablets of one outlet work offline, then reconnect. Each pushes many sales through
// core/sync and the real handlers main.go registers, over real Postgres as pos_app, while the
// network misbehaves: answers are lost so the batch is sent again, acknowledged mutations are sent
// a second time, batches arrive out of order, the same batch is sent twice at once (a reconnect
// racing the request still in flight), and a finished sale is re-sent inside a new mutation. Two
// kinds of conflict are mixed in: tablets that were given the same receipt number, and several
// tablets adding lines to one open bill. When every outbox is empty the server must hold exactly
// what the tablets created, and the books must add up: receipt numbers unique, totals and payments
// equal to what the tablets recorded, the stock ledger equal to the quantities sold.
//
// Knobs (environment): SYNC_NIGHTLY_DEVICES (default 6), SYNC_NIGHTLY_ORDERS per device (default
// 400), SYNC_NIGHTLY_SEED (default: from the clock; printed, so a failure can be replayed).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// vdevice is one virtual tablet: a row in devices with its own drawer and open shift.
type vdevice struct {
	dev   syncapi.Device
	code  string // K1, K2, ...
	shift uuid.UUID
	seq   int64
	rng   *rand.Rand

	// what the tablet recorded, the ground truth the server is compared with
	outbox []syncapi.Mutation
	acked  []syncapi.Mutation
	sales  []nightlySale
}

type nightlySale struct {
	orderID     uuid.UUID
	number      string
	coffee, tea int
	total, cash int64
}

// tally is what the devices created together.
type tally struct {
	mu                 sync.Mutex
	needsReview        int
	rejected           int
	retries            int
	dupAnswers         int
	lostAnswers        int
	dupSent            int
	shuffled           int
	concurrentResends  int
	resentAsNewMutated int
}

func (w *salesWorld) addDevices(t *testing.T, sh tenantShop, n int, seed uint64) []*vdevice {
	t.Helper()
	out := []*vdevice{{dev: sh.dev(), code: "K1", shift: sh.shift, rng: rand.New(rand.NewPCG(seed, 1))}}
	for i := 2; i <= n; i++ {
		id, drawer, shift := uuid.New(), uuid.New(), uuid.New()
		code := fmt.Sprintf("K%d", i)
		w.exec(t, sh.biz, `insert into devices (id, business_id, outlet_id, code, name, platform, token_hash, paired_by)
			values ($1, $2, $3, $4, $4, 'web', $5, $6)`, id, sh.biz, sh.outlet, code, uuid.NewString(), sh.cashier)
		w.exec(t, sh.biz, `insert into cash_drawers (id, business_id, outlet_id, name, device_id) values ($1, $2, $3, $4, $5)`, drawer, sh.biz, sh.outlet, "Laci "+code, id)
		w.exec(t, sh.biz, `insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, opened_by, opened_at, opening_cash)
			values ($1, $2, $3, $4, $5, $6, now(), 0)`, shift, sh.biz, sh.outlet, drawer, id, sh.cashier)
		out = append(out, &vdevice{dev: devOf(sh, id), code: code, shift: shift, rng: rand.New(rand.NewPCG(seed, uint64(i)))})
	}
	return out
}

// sale builds sale number n of the device: qc coffees (Rp15.000) and qt teas (Rp20.000), takeaway,
// 11% tax on top, paid in cash with change. Every price is a multiple of Rp5.000 so the tax is exact.
func (v *vdevice) sale(sh tenantShop, n int, at time.Time) (syncapi.Mutation, nightlySale) {
	qc, qt := 1+v.rng.IntN(4), v.rng.IntN(3)
	if qt == 0 && v.rng.IntN(2) == 0 {
		qt = 1
	}
	return v.saleWith(sh, fmt.Sprintf("KMG-%s-261209-%05d", v.code, n), qc, qt, at)
}

func (v *vdevice) saleWith(sh tenantShop, number string, qc, qt int, at time.Time) (syncapi.Mutation, nightlySale) {
	id := uuid.New()
	ts := at.UTC().Format(time.RFC3339Nano)
	var lines []map[string]any
	subtotal := int64(0)
	add := func(variant uuid.UUID, name string, qty int, price int64) {
		if qty == 0 {
			return
		}
		g := int64(qty) * price
		subtotal += g
		lines = append(lines, map[string]any{"id": uuid.New(), "order_id": id, "product_id": uuid.New(), "variant_id": variant, "product_name": name,
			"variant_name": "", "qty": qty, "unit_price": price, "tax_exempt": false, "note": "", "status": "active", "created_at": ts,
			"gross": g, "line_discount": 0, "order_discount_alloc": 0, "net": g})
	}
	add(sh.coffee, "Kopi", qc, 15000)
	add(sh.tea, "Teh", qt, 20000)
	tax := subtotal * 11 / 100
	total := subtotal + tax
	tendered := (total/50000 + 1) * 50000
	s := &sale{
		order: map[string]any{
			"id": id, "number": number, "channel": "pos", "order_type": "takeaway", "shift_id": v.shift, "status": "paid",
			"tax_rate_bp": 1100, "tax_inclusive": false, "tax_includes_service": false, "service_charge_bp": 500, "rounding_mode": "none", "rounding_unit": 100,
			"subtotal": subtotal, "discount_total": 0, "service_charge_total": 0, "tax_total": tax, "rounding": 0, "total": total, "paid_total": total,
			"created_by": sh.cashier, "created_at": ts, "closed_by": sh.cashier, "closed_at": ts,
		},
		lines: lines,
		payments: []map[string]any{{"id": uuid.New(), "order_id": id, "shift_id": v.shift, "method_code": "cash", "status": "captured",
			"amount": total, "tendered": tendered, "change_due": tendered - total, "created_by": sh.cashier, "created_at": ts}},
	}
	v.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: v.seq, Type: "order.complete", CreatedAt: at, ActorID: sh.cashier, Payload: s.raw()}
	return m, nightlySale{orderID: id, number: number, coffee: qc, tea: qt, total: total, cash: total}
}

// resendAsNew is the same sale inside a fresh mutation: a bug or a retry that forgot its id.
func (v *vdevice) resendAsNew(m syncapi.Mutation) syncapi.Mutation {
	v.seq++
	m.ID, m.DeviceSeq = uuid.New(), v.seq
	return m
}

// run drains the outbox the way a tablet that keeps reconnecting would.
func (w *salesWorld) run(ctx context.Context, t *testing.T, v *vdevice, tl *tally) {
	for len(v.outbox) > 0 {
		n := min(1+v.rng.IntN(45), len(v.outbox))
		batch := append([]syncapi.Mutation(nil), v.outbox[:n]...)
		if len(v.acked) > 0 && v.rng.Float64() < 0.25 {
			batch = append(batch, v.acked[v.rng.IntN(len(v.acked))])
			tl.add(func() { tl.dupSent++ })
		}
		if v.rng.Float64() < 0.3 {
			v.rng.Shuffle(len(batch), func(i, j int) { batch[i], batch[j] = batch[j], batch[i] })
			tl.add(func() { tl.shuffled++ })
		}
		var res []syncapi.Result
		var err error
		if v.rng.Float64() < 0.15 {
			// Reconnect while the first request is still in flight: both reach the server at once.
			var wg sync.WaitGroup
			var e2 error
			wg.Add(1)
			go func() { defer wg.Done(); _, _, e2 = w.svc.Push(ctx, v.dev, batch) }()
			res, _, err = w.svc.Push(ctx, v.dev, batch)
			wg.Wait()
			if err == nil && e2 != nil {
				err = e2
			}
			tl.add(func() { tl.concurrentResends++ })
		} else {
			res, _, err = w.svc.Push(ctx, v.dev, batch)
		}
		if err != nil {
			t.Errorf("%s: push: %v", v.code, err)
			return
		}
		if v.rng.Float64() < 0.2 {
			// The answer never reached the tablet: nothing is marked done, the batch goes again.
			tl.add(func() { tl.lostAnswers++ })
			continue
		}
		done := map[uuid.UUID]bool{}
		for _, r := range res {
			switch r.Outcome {
			case syncapi.Applied:
				done[r.MutationID] = true
			case syncapi.Duplicate:
				done[r.MutationID] = true
				tl.add(func() { tl.dupAnswers++ })
			case syncapi.NeedsReview:
				done[r.MutationID] = true
				tl.add(func() { tl.needsReview++ })
			case syncapi.Rejected:
				done[r.MutationID] = true
				tl.add(func() { tl.rejected++ })
				t.Errorf("%s: mutation %s rejected: %s %s", v.code, r.MutationID, r.Code, r.Message)
			default:
				tl.add(func() { tl.retries++ })
			}
		}
		keep := v.outbox[:0]
		for _, m := range v.outbox {
			if done[m.ID] {
				v.acked = append(v.acked, m)
			} else {
				keep = append(keep, m)
			}
		}
		v.outbox = keep
	}
}

func (tl *tally) add(f func()) {
	tl.mu.Lock()
	f()
	tl.mu.Unlock()
}

// settleLong runs the outbox dispatcher until the business has no event left to publish. The shared
// settle gives up after 20 s, which is right for a test of one sale and too short for a day's worth.
func settleLong(t *testing.T, found *foundation, w *salesWorld, biz uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(15 * time.Minute)
	for {
		if err := found.Jobs.RunOnce(ctx, "outbox.dispatch"); err != nil {
			t.Fatalf("dispatch: %v", err)
		}
		pending := w.count(t, biz, `select count(*) from outbox_events o where o.published_at is null and not exists
			(select 1 from event_deliveries d where d.business_id = o.business_id and d.event_id = o.id)`)
		if pending == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d events still undelivered after 15 minutes", pending)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestNightlySyncConvergence(t *testing.T) {
	devices := envInt("SYNC_NIGHTLY_DEVICES", 6)
	perDevice := envInt("SYNC_NIGHTLY_ORDERS", 400)
	seed := uint64(envInt("SYNC_NIGHTLY_SEED", int(time.Now().Unix()%1_000_000)))
	t.Logf("devices=%d orders/device=%d seed=%d (replay: SYNC_NIGHTLY_SEED=%d)", devices, perDevice, seed, seed)

	w := newBareSalesWorld(t)
	found, err := newFoundation(tenant.New(w.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, key := range found.Registry.Keys() {
		if _, err := found.Modules.Enable(ctx, w.a.biz, key, platformapi.Actor{}); err != nil {
			t.Fatalf("enable %s: %v", key, err)
		}
	}
	registerSyncEntities(w.svc)
	sh := w.a
	vs := w.addDevices(t, sh, devices, seed)

	// Opening stock, put there by an owner, so the ledger has something to subtract from.
	owner := uuid.New()
	w.exec(t, sh.biz, `insert into memberships (id, business_id, display_name, role, all_outlets, status) values ($1, $2, 'Pemilik', 'owner', true, 'active')`, owner, sh.biz)
	const opening = 1_000_000
	stk := stock.New(tenant.New(w.d.App))
	for _, variant := range []uuid.UUID{sh.coffee, sh.tea} {
		in := stockapi.Adjustment{ID: uuid.New(), OutletID: sh.outlet, VariantID: variant, QtyDelta: strconv.Itoa(opening), Reason: stockapi.AdjustReceived}
		if _, err := stk.Adjust(ctx, sh.biz, in, ownerActor(owner)); err != nil {
			t.Fatal(err)
		}
	}

	// Offline day. Every tablet has its own sales; some numbers are shared on purpose.
	base := time.Now().Add(-6 * time.Hour)
	collisions := 0
	shared := map[string]bool{}
	for i, v := range vs {
		for n := 1; n <= perDevice; n++ {
			at := base.Add(time.Duration(n) * 20 * time.Second)
			m, s := v.sale(sh, n, at)
			if i > 0 && n%97 == 0 {
				// Same receipt number as tablet K1's sale n (as if two tablets had one code).
				victim := fmt.Sprintf("KMG-K1-261209-%05d", n)
				if !shared[victim] {
					shared[victim] = true
					collisions++
					m, s = v.saleWith(sh, victim, 1+v.rng.IntN(4), 1, at)
				}
			}
			v.outbox = append(v.outbox, m)
			v.sales = append(v.sales, s)
			if v.rng.Float64() < 0.03 {
				v.outbox = append(v.outbox, v.resendAsNew(m))
			}
		}
	}
	// Open bills shared by the outlet. K1 saves them (acknowledged first, as when it syncs before the
	// others come back), then every other tablet adds a line of its own to each bill, concurrently.
	const bills = 12
	billIDs := make([]uuid.UUID, bills)
	billMuts := make([]syncapi.Mutation, 0, bills)
	for i := range billIDs {
		id, payload := openBill(sh, "takeaway", base)
		billIDs[i] = id
		v := vs[0]
		v.seq++
		raw, _ := json.Marshal(payload)
		billMuts = append(billMuts, syncapi.Mutation{ID: uuid.New(), DeviceSeq: v.seq, Type: "order.save_open", CreatedAt: base, ActorID: sh.cashier, Payload: raw})
	}
	// The sale mutations above already took K1's seq 1..n; the bills come after them in seq but are
	// pushed first, so device_seq is not required to be contiguous or ordered.
	res, _, err := w.svc.Push(ctx, vs[0].dev, billMuts)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Outcome != syncapi.Applied {
			t.Fatalf("open bill: %s %s %s", r.Outcome, r.Code, r.Message)
		}
	}
	addedLines := 0
	for _, v := range vs[1:] {
		for i, id := range billIDs {
			_, payload := openBill(sh, "takeaway", base)
			payload["order"].(map[string]any)["id"] = id
			payload["order"].(map[string]any)["number"] = fmt.Sprintf("KMG-K1-261209-B%04d", i)
			payload["lines"] = []map[string]any{line(sh.coffee, "Kopi", "1", 15000, base.Add(time.Minute))}
			raw, _ := json.Marshal(payload)
			v.seq++
			v.outbox = append(v.outbox, syncapi.Mutation{ID: uuid.New(), DeviceSeq: v.seq, Type: "order.save_open", CreatedAt: base.Add(time.Minute), ActorID: sh.cashier, Payload: raw})
			addedLines++
		}
	}

	// Everybody comes back online.
	tl := &tally{}
	start := time.Now()
	var wg sync.WaitGroup
	for _, v := range vs {
		wg.Add(1)
		go func() { defer wg.Done(); w.run(ctx, t, v, tl) }()
	}
	wg.Wait()
	syncTime := time.Since(start)
	settleLong(t, found, w, sh.biz)
	if t.Failed() {
		return
	}

	// ---- The server must now hold exactly what the tablets created. ----
	var orders, coffee, tea int
	var total, cash int64
	numbers := map[string]bool{}
	ids := map[uuid.UUID]bool{}
	byShift := map[uuid.UUID]int64{}
	for _, v := range vs {
		for _, s := range v.sales {
			orders++
			coffee += s.coffee
			tea += s.tea
			total += s.total
			cash += s.cash
			byShift[v.shift] += s.cash
			ids[s.orderID] = true
			numbers[s.number] = true
		}
	}
	// A deliberately shared number is created twice but exists once as a base number.
	if len(numbers) != orders-collisions {
		t.Fatalf("harness: %d distinct numbers for %d sales and %d collisions", len(numbers), orders, collisions)
	}
	one := func(q string, args ...any) (n int64) {
		t.Helper()
		ctx := context.Background()
		tx, err := w.d.Owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", sh.biz.String()); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	eq := func(what string, got, want int64) {
		t.Helper()
		if got != want {
			t.Errorf("%s: server has %d, tablets created %d", what, got, want)
		}
	}

	// Receipts: one per distinct mutation (the bills were pushed by hand), none rejected.
	var sent int64
	for _, v := range vs {
		sent += int64(len(v.acked))
		if len(v.outbox) != 0 {
			t.Errorf("%s: outbox not empty (%d)", v.code, len(v.outbox))
		}
	}
	eq("sync receipts (one per distinct mutation)", one(`select count(*) from sync_receipts where business_id = $1`, sh.biz), sent+bills)
	eq("rejected receipts", one(`select count(*) from sync_receipts where business_id = $1 and result = 'rejected'`, sh.biz), 0)

	// Sales: each order exactly once, receipt numbers unique, one renamed per shared number.
	eq("paid orders", one(`select count(*) from orders where business_id = $1 and status = 'paid'`, sh.biz), int64(len(ids)))
	eq("distinct receipt numbers", one(`select count(distinct number) from orders where business_id = $1 and status = 'paid'`, sh.biz), int64(len(ids)))
	eq("receipt numbers renamed after a clash", one(`select count(*) from orders where business_id = $1 and number like '%~%'`, sh.biz), int64(collisions))
	// A shared number is flagged once or twice: when the tablet that does not own the number arrives
	// first it is flagged number_foreign and the owner's later sale number_conflict; when the owner
	// arrives first the other one carries both. Nothing else may be flagged.
	flagged := one(`select count(*) from sync_receipts where business_id = $1 and result = 'needs_review'`, sh.biz)
	if flagged < int64(collisions) || flagged > 2*int64(collisions) {
		t.Errorf("%d sales flagged for review for %d shared numbers, want between %d and %d", flagged, collisions, collisions, 2*collisions)
	}
	eq("sales flagged for a reason other than a receipt number", one(`select count(*) from sync_receipts where business_id = $1 and result = 'needs_review'
		and coalesce(error_code, '') not in ('number_conflict', 'number_foreign')`, sh.biz), 0)
	eq("orders with a total the server could not reproduce", one(`select count(*) from orders where business_id = $1 and total_mismatch`, sh.biz), 0)
	eq("sum of paid order totals", one(`select coalesce(sum(total), 0) from orders where business_id = $1 and status = 'paid'`, sh.biz), total)
	eq("sum of payments", one(`select coalesce(sum(amount), 0) from payments where business_id = $1 and status = 'captured'`, sh.biz), cash)
	eq("payment rows", one(`select count(*) from payments where business_id = $1`, sh.biz), int64(len(ids)))
	for _, v := range vs {
		eq("cash taken on shift of "+v.code, one(`select coalesce(sum(amount), 0) from payments where business_id = $1 and shift_id = $2 and method_code = 'cash'`, sh.biz, v.shift), byShift[v.shift])
	}

	// Stock: every sold unit left the shelf once; the cache equals the ledger.
	sold := func(variant uuid.UUID) int64 {
		return -one(`select coalesce(sum(qty_delta), 0)::bigint from stock_movements where business_id = $1 and variant_id = $2 and reason = 'sale'`, sh.biz, variant)
	}
	onHand := func(variant uuid.UUID) int64 {
		return one(`select on_hand::bigint from stock_balances where business_id = $1 and variant_id = $2`, sh.biz, variant)
	}
	eq("coffee sold (stock movements)", sold(sh.coffee), int64(coffee))
	eq("tea sold (stock movements)", sold(sh.tea), int64(tea))
	eq("coffee on hand", onHand(sh.coffee), opening-int64(coffee))
	eq("tea on hand", onHand(sh.tea), opening-int64(tea))
	eq("balances that differ from their ledger", one(`select count(*) from stock_balances b where b.business_id = $1 and b.on_hand <>
		(select coalesce(sum(m.qty_delta), 0) from stock_movements m where m.business_id = b.business_id and m.outlet_id = b.outlet_id and m.variant_id = b.variant_id)`, sh.biz), 0)
	eq("sale movements (one per order line)", one(`select count(*) from stock_movements where business_id = $1 and reason = 'sale'`, sh.biz),
		one(`select count(*) from order_lines l join orders o on o.business_id = l.business_id and o.id = l.order_id where l.business_id = $1 and o.status = 'paid'`, sh.biz))
	eq("order.paid events", one(`select count(*) from outbox_events where business_id = $1 and type = 'order.paid'`, sh.biz), int64(len(ids)))
	eq("event deliveries not done", one(`select count(*) from event_deliveries where business_id = $1 and status <> 'done'`, sh.biz), 0)

	// Open bills: every tablet's line is there once, and the total is what the lines say.
	eq("open bills", one(`select count(*) from orders where business_id = $1 and status = 'open'`, sh.biz), bills)
	eq("lines on open bills (2 own + 1 per other tablet)", one(`select count(*) from order_lines l join orders o on o.business_id = l.business_id and o.id = l.order_id where l.business_id = $1 and o.status = 'open'`, sh.biz), int64(bills*2+addedLines))
	eq("open bills whose total is not subtotal plus 11% tax", one(`select count(*) from orders where business_id = $1 and status = 'open' and total <> subtotal + subtotal * 11 / 100`, sh.biz), 0)

	// A device that pulls from nothing sees the same open bills.
	pulled := w.pullOpen(t, vs[0].dev)
	for _, id := range billIDs {
		if o := pulled[id]; o == nil || len(o.Lines) != 2+devices-1 {
			t.Errorf("open bill %s as pulled: %+v", id, o)
		}
	}

	t.Logf("simulated day: %d tablets x %d sales (+ %d open bills), %d receipts, wall time %s", devices, perDevice, bills, sent, syncTime.Round(time.Millisecond))
	t.Logf("chaos: lost answers=%d duplicates sent=%d (answered duplicate=%d) shuffled=%d concurrent resends=%d retry answers=%d needs_review=%d rejected=%d",
		tl.lostAnswers, tl.dupSent, tl.dupAnswers, tl.shuffled, tl.concurrentResends, tl.retries, tl.needsReview, tl.rejected)
	if tl.lostAnswers == 0 || tl.dupSent == 0 || tl.shuffled == 0 || tl.concurrentResends == 0 || tl.dupAnswers == 0 {
		t.Errorf("the run did not exercise every failure mode")
	}
}
