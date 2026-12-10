//go:build integration && perf

package main

// US-161: server-side measurements for NFR-02 and NFR-05 and for the report queries, on real Postgres.
// Not part of `bun run check` (it loads a million orders). Run it with:
//
//	cd apps/api && go test -tags 'integration perf' -run TestPerf -timeout 60m -v ./cmd/api
//
// Knobs: PERF_BUSINESSES (default 100) and PERF_ORDERS per business (default 10000): the pilot size of
// docs/engineering/testing-strategy.md section 4 is 100 businesses and one million transactions.
// Results are printed with t.Logf; copy them into docs/qa/performance-report.md.

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	platform "pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

func pct(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[min(len(s)-1, int(float64(len(s))*p))]
}

func summarize(t *testing.T, name string, d []time.Duration) {
	t.Helper()
	t.Logf("%-44s n=%-5d p50=%-9s p95=%-9s p99=%-9s max=%s", name, len(d), pct(d, .50).Round(10*time.Microsecond), pct(d, .95).Round(10*time.Microsecond), pct(d, .99).Round(10*time.Microsecond), pct(d, 1).Round(10*time.Microsecond))
}

// pushSales sends n sales from a device, batch mutations per request, and returns the time of each
// request.
func (w *salesWorld) pushSales(t *testing.T, sh tenantShop, dev syncapi.Device, code string, shift uuid.UUID, from, n, batch int) []time.Duration {
	t.Helper()
	ctx := context.Background()
	var times []time.Duration
	for i := 0; i < n; i += batch {
		var ms []syncapi.Mutation
		for j := i; j < min(i+batch, n); j++ {
			s := sh.sale()
			s.order["number"] = fmt.Sprintf("KMG-%s-261209-P%07d", code, from+j)
			s.order["shift_id"] = shift
			s.payments[0]["shift_id"] = shift
			ms = append(ms, syncapi.Mutation{ID: uuid.New(), DeviceSeq: int64(from + j + 1), Type: "order.complete", CreatedAt: time.Now().Add(-time.Minute), ActorID: sh.cashier, Payload: s.raw()})
		}
		start := time.Now()
		res, _, err := w.svc.Push(ctx, dev, ms)
		times = append(times, time.Since(start))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range res {
			if r.Outcome != syncapi.Applied {
				t.Fatalf("push: %s %s %s", r.Outcome, r.Code, r.Message)
			}
		}
	}
	return times
}

// bulkOrders inserts n paid orders (2 lines, 1 payment each) over the last 30 days with set-based
// SQL, the way a business that has traded for a month looks to the report queries.
func (w *salesWorld) bulkOrders(t *testing.T, sh tenantShop, n int) {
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
	for _, q := range []string{
		`create temp table gen on commit drop as
			select gen_random_uuid() as id, g as n, now() - (g::float / $2 * interval '30 days') as ts, 1 + g % 3 as q
			from generate_series(1, $2) g`,
		`insert into orders (id, business_id, outlet_id, device_id, shift_id, number, channel, order_type, status, tax_rate_bp, tax_inclusive,
				tax_includes_service, service_charge_bp, rounding_mode, rounding_unit, subtotal, tax_total, total, paid_total, created_by, created_at, closed_by, closed_at)
			select id, $1, $3, $4, $5, 'BULK-' || n, 'pos', 'takeaway', 'paid', 1100, false, false, 0, 'none', 100,
				15000 * q + 20000, (15000 * q + 20000) * 11 / 100, (15000 * q + 20000) * 111 / 100, (15000 * q + 20000) * 111 / 100, $6, ts, $6, ts from gen`,
		`insert into order_lines (id, business_id, order_id, variant_id, product_name, qty, unit_price, gross, net, cost_snapshot, created_by, created_at)
			select gen_random_uuid(), $1, id, $7, 'Kopi', q, 15000, 15000 * q, 15000 * q, 6000, $6, ts from gen
			union all
			select gen_random_uuid(), $1, id, $8, 'Teh', 1, 20000, 20000, 20000, null, $6, ts from gen`,
		`insert into payments (id, business_id, outlet_id, device_id, shift_id, order_id, method_code, status, amount, tendered, change_due, created_by, created_at)
			select gen_random_uuid(), $1, $3, $4, $5, id, case when n % 3 = 0 then 'qris' else 'cash' end, 'captured', (15000 * q + 20000) * 111 / 100,
				(15000 * q + 20000) * 111 / 100, 0, $6, ts from gen`,
	} {
		// Literals, not arguments: the statements use different subsets of the values (all are our own).
		q = strings.NewReplacer("$1", "'"+sh.biz.String()+"'::uuid", "$2", strconv.Itoa(n), "$3", "'"+sh.outlet.String()+"'::uuid", "$4", "'"+sh.device.String()+"'::uuid",
			"$5", "'"+sh.shift.String()+"'::uuid", "$6", "'"+sh.cashier.String()+"'::uuid", "$7", "'"+sh.coffee.String()+"'::uuid", "$8", "'"+sh.tea.String()+"'::uuid").Replace(q)
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatalf("bulk: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func perfInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// tablet is another device of the outlet with its own drawer and open shift.
func (w *salesWorld) secondTabletCode(t *testing.T, sh tenantShop, code string) k2 {
	t.Helper()
	k := k2{id: uuid.New(), shift: uuid.New()}
	drawer := uuid.New()
	w.exec(t, sh.biz, `insert into devices (id, business_id, outlet_id, code, name, platform, token_hash, paired_by)
		values ($1, $2, $3, $4, $4, 'web', $5, $6)`, k.id, sh.biz, sh.outlet, code, uuid.NewString(), sh.cashier)
	w.exec(t, sh.biz, `insert into cash_drawers (id, business_id, outlet_id, name, device_id) values ($1, $2, $3, $4, $5)`, drawer, sh.biz, sh.outlet, "Laci "+code, k.id)
	w.exec(t, sh.biz, `insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, opened_by, opened_at, opening_cash)
		values ($1, $2, $3, $4, $5, $6, now(), 0)`, k.shift, sh.biz, sh.outlet, drawer, k.id, sh.cashier)
	return k
}

func TestPerfServer(t *testing.T) {
	w := newBareSalesWorld(t)
	registerSyncEntities(w.svc)
	sh := w.a
	ctx := context.Background()

	// ---- NFR-02 (server half) and NFR-05: sync push of sales ----
	t.Log("== sync push: order.complete (real handler, real Postgres)")
	one := w.pushSales(t, sh, sh.dev(), "K1", sh.shift, 0, 1000, 1)
	summarize(t, "push 1 sale per request, sequential", one)
	var sum time.Duration
	for _, d := range one {
		sum += d
	}
	t.Logf("  -> %.0f sales/s on one device", float64(len(one))/sum.Seconds())

	start := time.Now()
	b50 := w.pushSales(t, sh, sh.dev(), "K1", sh.shift, 1000, 500, 50)
	el := time.Since(start)
	summarize(t, "push 50 sales per request (500 sales)", b50)
	t.Logf("  -> NFR-05 server half: 500 sales in %s (%.0f sales/s); the link time of the 3G profile is measured by syncsim", el.Round(time.Millisecond), 500/el.Seconds())

	// Many tablets at once: 8 devices of one business, 250 sales each, 1 sale per request.
	var devs []syncapi.Device
	var shifts []uuid.UUID
	var codes []string
	for i := 0; i < 8; i++ {
		code := fmt.Sprintf("K%d", 10+i)
		k := w.secondTabletCode(t, sh, code)
		codes = append(codes, code)
		devs = append(devs, devOf(sh, k.id))
		shifts = append(shifts, k.shift)
	}
	var mu sync.Mutex
	var all []time.Duration
	var wg sync.WaitGroup
	start = time.Now()
	for i := range devs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := w.pushSales(t, sh, devs[i], codes[i], shifts[i], 10000*(i+1), 250, 1)
			mu.Lock()
			all = append(all, d...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	el = time.Since(start)
	summarize(t, "push 1 sale/request, 8 devices in parallel", all)
	t.Logf("  -> %.0f sales/s for the business with 8 devices (%d sales in %s)", float64(len(all))/el.Seconds(), len(all), el.Round(time.Millisecond))

	// ---- sync pull ----
	t.Log("== sync pull")
	// Sales are not pulled (only catalog, settings and open bills are), so give the log 5000 product
	// changes to page through, as a business that edits its menu a lot would have.
	w.exec(t, sh.biz, `insert into change_log (business_id, outlet_id, entity, entity_id, op)
		select $1, null, 'product', gen_random_uuid(), 'upsert' from generate_series(1, 5000)`, sh.biz)
	var pages []time.Duration
	cursor, changes := int64(0), 0
	for {
		s := time.Now()
		p, err := w.svc.Pull(ctx, sh.dev(), cursor, 500)
		pages = append(pages, time.Since(s))
		if err != nil {
			t.Fatal(err)
		}
		changes += len(p.Changes)
		cursor = p.Cursor
		if !p.HasMore {
			break
		}
	}
	summarize(t, "pull page of 500 changes", pages)
	t.Logf("  -> a new device catches up on %d changes in %d pages", changes, len(pages))
	var tails []time.Duration
	for i := 0; i < 200; i++ {
		s := time.Now()
		if _, err := w.svc.Pull(ctx, sh.dev(), cursor, 500); err != nil {
			t.Fatal(err)
		}
		tails = append(tails, time.Since(s))
	}
	summarize(t, "pull with nothing new (poll)", tails)

	// ---- reports on pilot-size data ----
	businesses, perBiz := perfInt("PERF_BUSINESSES", 100), perfInt("PERF_ORDERS", 10000)
	t.Logf("== reports: %d businesses x %d orders (%d total), 30 days", businesses, perBiz, businesses*perBiz)
	loadStart := time.Now()
	shops := []tenantShop{sh}
	for i := 1; i < businesses; i++ {
		shops = append(shops, w.shop(t, "KMG"))
	}
	for _, s := range shops {
		w.bulkOrders(t, s, perBiz)
	}
	t.Logf("  loaded in %s", time.Since(loadStart).Round(time.Second))
	w.exec(t, sh.biz, `analyze orders`)
	svc := reports.New(tenant.New(w.d.App), platform.Business{})
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(jkt)
	q := api.SalesQuery{From: today.AddDate(0, 0, -29).Format("2006-01-02"), To: today.Format("2006-01-02"), ShowProfit: true, ShowExpected: true}
	day := api.SalesQuery{From: today.Format("2006-01-02"), To: today.Format("2006-01-02"), ShowProfit: true, ShowExpected: true}
	target := shops[len(shops)/2]
	timeIt := func(name string, f func() error) {
		var d []time.Duration
		for i := 0; i < 11; i++ {
			s := time.Now()
			if err := f(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if i > 0 { // the first run warms the caches
				d = append(d, time.Since(s))
			}
		}
		summarize(t, name, d)
	}
	for _, rg := range []struct {
		label string
		q     api.SalesQuery
	}{{"30 days", q}, {"today", day}} {
		timeIt("sales summary, "+rg.label, func() error { _, err := svc.SalesSummary(ctx, target.biz, rg.q); return err })
		timeIt("sales by product, "+rg.label, func() error { _, err := svc.SalesByProduct(ctx, target.biz, rg.q); return err })
		timeIt("payment methods, "+rg.label, func() error { _, err := svc.PaymentMethods(ctx, target.biz, rg.q); return err })
		timeIt("shifts and cashiers, "+rg.label, func() error { _, err := svc.ShiftsCashiers(ctx, target.biz, rg.q); return err })
		timeIt("receivables, "+rg.label, func() error { _, err := svc.Receivables(ctx, target.biz, rg.q); return err })
	}
	timeIt("owner summary (today)", func() error {
		_, err := svc.OwnerSummary(ctx, target.biz, api.OwnerQuery{Date: today.Format("2006-01-02"), ShowProfit: true, ShowExpected: true})
		return err
	})
	timeIt("order history, first page", func() error { _, err := svc.ListOrders(ctx, target.biz, api.OrderQuery{}); return err })
}
