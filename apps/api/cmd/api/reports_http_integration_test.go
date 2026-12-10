//go:build integration

package main

// GET /v1/reports/sales-summary over HTTP: the auth guard, permissions per role, the contract's
// error codes and the shape of the answer, over real Postgres (issue #150). The figures themselves
// are checked against real pushed sales in reports_integration_test.go; here the orders are rows.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// execIn runs one statement as the owner role inside the business, the way a seed does.
func (w *authWorld) execIn(t *testing.T, biz uuid.UUID, q string, args ...any) {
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

// paidOrder writes a paid order of one line with one captured payment, dated at, into the business.
func (w *authWorld) paidOrder(t *testing.T, biz uuid.UUID, at time.Time, price, tax int64) {
	t.Helper()
	w.paidOrderIn(t, biz, w.outlet(t, biz), at, price, tax)
}

// paidOrderIn is paidOrder in the given outlet.
func (w *authWorld) paidOrderIn(t *testing.T, biz, outlet uuid.UUID, at time.Time, price, tax int64) {
	t.Helper()
	var device, member, variant uuid.UUID
	for q, dst := range map[string]*uuid.UUID{
		`select id from devices where business_id = $1 order by id limit 1`:          &device,
		`select id from memberships where business_id = $1 order by id limit 1`:      &member,
		`select id from product_variants where business_id = $1 order by id limit 1`: &variant,
	} {
		if err := w.d.Owner.QueryRow(context.Background(), q, biz).Scan(dst); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	id, total := uuid.New(), price+tax
	w.execIn(t, biz, `insert into orders (id, business_id, outlet_id, device_id, number, status, tax_rate_bp, tax_inclusive,
			tax_includes_service, service_charge_bp, rounding_mode, rounding_unit, subtotal, tax_total, total, paid_total,
			created_by, created_at, closed_at)
		values ($1, $2, $3, $4, $5, 'paid', 1100, false, false, 0, 'none', 100, $6, $7, $8, $8, $9, $10, $10)`,
		id, biz, outlet, device, "RPT-"+id.String(), price, tax, total, member, at)
	w.execIn(t, biz, `insert into order_lines (id, business_id, order_id, variant_id, product_name, qty, unit_price, gross, net, created_by, created_at)
		values ($1, $2, $3, $4, 'Kopi', 1, $5, $5, $5, $6, $7)`, uuid.New(), biz, id, variant, price, member, at)
	w.execIn(t, biz, `insert into payments (id, business_id, outlet_id, order_id, method_code, amount, tendered, change_due, created_at)
		values ($1, $2, $3, $4, 'cash', $5, $5, 0, $6)`, uuid.New(), biz, outlet, id, total, at)
}

func TestSalesSummaryOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	supervisor := w.newBrowser(t)
	w.member(t, w.biz, supervisor.signUp("082222222222", "rahasia-supervisor"), "supervisor")
	cashier := w.newBrowser(t)
	w.member(t, w.biz, cashier.signUp("083333333333", "rahasia-kasir"), "cashier")
	outsider := w.newBrowser(t)
	w.member(t, w.other, outsider.signUp("084444444444", "rahasia-luar"), "owner")

	// The world seeds one order per business; January 2020 is clear of it. 10 Jan 2020, 10:00 in
	// Jakarta: Rp18.000 + Rp20.000 as one order with 11% tax, and a second order the other business holds.
	day := time.Date(2020, 1, 10, 3, 0, 0, 0, time.UTC)
	w.paidOrder(t, w.biz, day, 38000, 4180)
	w.paidOrder(t, w.other, day, 99000, 10890)
	const q = "/v1/reports/sales-summary?from=2020-01-10&to=2020-01-10"
	get := func(b *browser, biz uuid.UUID, path string) (int, map[string]any) {
		r, o := b.send("GET", path, "", "X-Business-Id", biz.String())
		return r.StatusCode, o
	}

	t.Run("the owner reads the figures", func(t *testing.T) {
		r, o := owner.send("GET", q, "", "X-Business-Id", w.biz.String())
		if r.StatusCode != 200 {
			t.Fatalf("%d %v", r.StatusCode, o)
		}
		for k, v := range map[string]any{
			"from": "2020-01-10", "to": "2020-01-10", "timezone": "Asia/Jakarta",
			"order_count": 1.0, "payment_count": 1.0, "gross_sales": 38000.0, "discounts": 0.0, "refunds": 0.0,
			"net_sales": 38000.0, "tax": 4180.0, "service_charge": 0.0, "total_sales": 42180.0, "average_order": 38000.0,
		} {
			if o[k] != v {
				t.Errorf("%s = %v, want %v", k, o[k], v)
			}
		}
		if v, ok := o["gross_profit"]; !ok || v != nil {
			t.Errorf("gross_profit = %v (present %v), want null: the server does not compute it yet", v, ok)
		}
		if cc := r.Header.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Cache-Control %q: a figure of today must not be cached", cc)
		}
	})

	t.Run("the standard reports, the owner summary and the export", func(t *testing.T) {
		const rng = "?from=2020-01-10&to=2020-01-10"
		for _, c := range []struct {
			path, key string
		}{
			{"/v1/reports/sales-by-product" + rng, "variants"},
			{"/v1/reports/payment-methods" + rng, "methods"},
			{"/v1/reports/shifts-cashiers" + rng, "cashiers"},
			{"/v1/reports/receivables" + rng, "customers"},
			{"/v1/reports/owner-summary?date=2020-01-10", "top_products"},
		} {
			code, o := get(owner, w.biz, c.path)
			if code != 200 {
				t.Fatalf("%s: %d %v", c.path, code, o)
			}
			if _, ok := o[c.key].([]any); !ok {
				t.Errorf("%s: %s is %v, want a list", c.path, c.key, o[c.key])
			}
			if code, _ := get(cashier, w.biz, c.path); code != 403 {
				t.Errorf("%s: a cashier got %d", c.path, code)
			}
			if code, _ := get(supervisor, w.biz, c.path); code != 403 {
				t.Errorf("%s: a supervisor got %d", c.path, code)
			}
		}
		code, o := get(owner, w.biz, "/v1/reports/sales-by-product"+rng)
		if tot, _ := o["totals"].(map[string]any); code != 200 || tot["gross_sales"] != 38000.0 || tot["net_sales"] != 38000.0 {
			t.Fatalf("per product totals: %v", o["totals"])
		}
		if code, o := get(owner, w.biz, "/v1/reports/payment-methods?from=2020-01-11&to=2020-01-10"); code != 400 {
			t.Fatalf("from after to: %d %v", code, o)
		}
		r, _ := owner.send("GET", "/v1/reports/sales-by-product/export"+rng+"&format=csv", "", "X-Business-Id", w.biz.String())
		if r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/csv") ||
			!strings.Contains(r.Header.Get("Content-Disposition"), "laporan-sales-by-product-2020-01-10-2020-01-10.csv") {
			t.Fatalf("csv export: %d %v", r.StatusCode, r.Header)
		}
		r, _ = owner.send("GET", "/v1/reports/receivables/export"+rng, "", "X-Business-Id", w.biz.String())
		if r.StatusCode != 200 || r.Header.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
			t.Fatalf("xlsx export: %d %v", r.StatusCode, r.Header)
		}
		if r, _ := owner.send("GET", "/v1/reports/laba/export"+rng, "", "X-Business-Id", w.biz.String()); r.StatusCode != 400 {
			t.Fatalf("unknown report: %d", r.StatusCode)
		}
		if r, _ := cashier.send("GET", "/v1/reports/sales-summary/export"+rng, "", "X-Business-Id", w.biz.String()); r.StatusCode != 403 {
			t.Fatalf("a cashier exported: %d", r.StatusCode)
		}
	})

	t.Run("a day without sales is zero, not an error", func(t *testing.T) {
		code, o := get(owner, w.biz, "/v1/reports/sales-summary?from=2020-01-11&to=2020-01-11")
		if code != 200 || o["order_count"] != 0.0 || o["average_order"] != 0.0 || o["total_sales"] != 0.0 {
			t.Fatalf("%d %v", code, o)
		}
	})

	t.Run("an outlet that holds no sale", func(t *testing.T) {
		code, o := get(owner, w.biz, q+"&outlet_id="+uuid.NewString())
		if code != 200 || o["order_count"] != 0.0 {
			t.Fatalf("%d %v", code, o)
		}
		out := w.outlet(t, w.biz)
		if code, o = get(owner, w.biz, q+"&outlet_id="+out.String()); code != 200 || o["order_count"] != 1.0 {
			t.Fatalf("the outlet of the sale: %d %v", code, o)
		}
	})

	t.Run("who may read", func(t *testing.T) {
		if code, o := get(cashier, w.biz, q); code != 403 {
			t.Fatalf("a cashier read the summary: %d %v", code, o)
		}
		// The supervisor passes the route guard (report.view_own_shift), but a summary of one shift does not
		// exist yet: refused, not shown the whole business.
		code, o := get(supervisor, w.biz, q)
		if code != 403 || o["code"] != "forbidden" {
			t.Fatalf("a supervisor read the whole business: %d %v", code, o)
		}
		if code, _ := get(outsider, w.biz, q); code != 403 { // an owner, but of another business
			t.Fatalf("a stranger read the summary: %d", code)
		}
		if r, _ := w.newBrowser(t).send("GET", q, "", "X-Business-Id", w.biz.String()); r.StatusCode != 401 {
			t.Fatalf("no session: %d", r.StatusCode)
		}
	})

	t.Run("each business sees its own", func(t *testing.T) {
		code, o := get(outsider, w.other, q)
		if code != 200 || o["order_count"] != 1.0 || o["gross_sales"] != 99000.0 || o["tax"] != 10890.0 {
			t.Fatalf("the other business: %d %v", code, o)
		}
		if _, o := get(owner, w.biz, q); o["gross_sales"] != 38000.0 {
			t.Fatalf("the first business saw %v", o["gross_sales"])
		}
	})

	t.Run("a caller's mistakes are 400", func(t *testing.T) {
		for name, path := range map[string]string{
			"no dates":        "/v1/reports/sales-summary",
			"no to":           "/v1/reports/sales-summary?from=2020-01-10",
			"not a date":      "/v1/reports/sales-summary?from=kemarin&to=2020-01-10",
			"from after to":   "/v1/reports/sales-summary?from=2020-01-11&to=2020-01-10",
			"a year and more": "/v1/reports/sales-summary?from=2020-01-01&to=2021-01-02",
			"outlet not uuid": q + "&outlet_id=satu",
		} {
			code, o := get(owner, w.biz, path)
			if code != 400 && code != 422 {
				t.Errorf("%s: %d %v", name, code, o)
			}
		}
		if code, o := get(owner, w.biz, "/v1/reports/sales-summary?from=2020-01-11&to=2020-01-10"); code != 400 || o["code"] != "bad_request" {
			t.Errorf("from after to: %d %v, want 400 bad_request", code, o)
		}
	})
}

// A member limited to some outlets reads only those outlets in the summary (issue #143): without
// outlet_id it adds up their outlets, not the business; an outlet outside the scope is 403.
func TestSalesSummaryOutletScope(t *testing.T) {
	s := newScopeWorld(t)
	day := time.Date(2020, 1, 10, 3, 0, 0, 0, time.UTC)
	s.paidOrderIn(t, s.biz, s.outA, day, 10000, 1100) // 11.100 in A
	s.paidOrderIn(t, s.biz, s.outB, day, 20000, 2200) // 22.200 in B
	s.paidOrderIn(t, s.biz, s.outB, day, 30000, 3300) // 33.300 in B
	const q = "/v1/reports/sales-summary?from=2020-01-10&to=2020-01-10"
	get := func(b *browser, path string) (int, map[string]any) {
		r, o := b.send("GET", path, "", "X-Business-Id", s.biz.String())
		return r.StatusCode, o
	}
	want := func(t *testing.T, o map[string]any, orders, gross, total float64) {
		t.Helper()
		if o["order_count"] != orders || o["gross_sales"] != gross || o["total_sales"] != total {
			t.Fatalf("orders %v gross %v total %v, want %v %v %v", o["order_count"], o["gross_sales"], o["total_sales"], orders, gross, total)
		}
	}

	t.Run("the owner adds up every outlet", func(t *testing.T) {
		code, o := get(s.owner, q)
		if code != 200 {
			t.Fatalf("%d %v", code, o)
		}
		want(t, o, 3, 60000, 66600)
	})
	t.Run("a manager of outlet A sees A only, with or without outlet_id", func(t *testing.T) {
		code, o := get(s.mgr, q)
		if code != 200 {
			t.Fatalf("%d %v", code, o)
		}
		want(t, o, 1, 10000, 11100)
		code, o = get(s.mgr, q+"&outlet_id="+s.outA.String())
		if code != 200 {
			t.Fatalf("%d %v", code, o)
		}
		want(t, o, 1, 10000, 11100)
	})
	t.Run("outlet B is refused to that manager, the owner may ask for it", func(t *testing.T) {
		r, o := s.mgr.send("GET", q+"&outlet_id="+s.outB.String(), "", "X-Business-Id", s.biz.String())
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		code, o := get(s.owner, q+"&outlet_id="+s.outB.String())
		if code != 200 {
			t.Fatalf("%d %v", code, o)
		}
		want(t, o, 2, 50000, 55500)
	})
	t.Run("a manager of every outlet is not limited", func(t *testing.T) {
		all := s.newBrowser(t)
		s.w(t, all.signUp("085555555555", "rahasia-semua"))
		code, o := get(all, q)
		if code != 200 {
			t.Fatalf("%d %v", code, o)
		}
		want(t, o, 3, 60000, 66600)
	})
	t.Run("a member without outlets sees zero, not the business", func(t *testing.T) {
		none := s.newBrowser(t)
		u := none.signUp("086666666666", "rahasia-kosong")
		s.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, all_outlets, permissions_remove)
			values (gen_random_uuid(), $1, $2, 'Tanpa outlet', 'manager', false, '{}')`, s.biz, u)
		code, o := get(none, q)
		if code != 200 {
			t.Fatalf("%d %v", code, o)
		}
		want(t, o, 0, 0, 0)
	})
}
