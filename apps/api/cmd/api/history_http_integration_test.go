//go:build integration

package main

// Owner views of shifts and transactions over HTTP (US-093, US-102): GET /v1/shifts,
// /v1/shifts/{id}, /v1/orders, /v1/orders/{id}. Real auth guard, outlet scope (#143), permissions
// per role (report.view, report.view_own_shift, shift.view_expected), real Postgres.

import (
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
)

type historyWorld struct {
	*scopeWorld
	super       *browser
	superMember uuid.UUID
	drawerA     uuid.UUID
	drawerB     uuid.UUID
	variant     uuid.UUID
}

func newHistoryWorld(t *testing.T) *historyWorld {
	t.Helper()
	h := &historyWorld{scopeWorld: newScopeWorld(t), drawerA: uuid.New(), drawerB: uuid.New(), superMember: uuid.New()}
	h.super = h.newBrowser(t)
	user := h.super.signUp("085555555555", "rahasia-supervisor")
	h.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, all_outlets, permissions_remove)
		values ($1, $2, $3, 'Supervisor A', 'supervisor', false, '{}')`, h.superMember, h.biz, user)
	h.exec(t, `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, h.biz, h.superMember, h.outA)
	h.exec(t, `insert into cash_drawers (id, business_id, outlet_id, name, device_id) values ($1, $2, $3, 'Laci A', $4), ($5, $2, $6, 'Laci B', $7)`,
		h.drawerA, h.biz, h.outA, h.devA, h.drawerB, h.outB, h.devB)
	if err := h.d.Owner.QueryRow(h.ctx, `select id from product_variants where business_id = $1 order by id limit 1`, h.biz).Scan(&h.variant); err != nil {
		t.Fatal(err)
	}
	return h
}

// closedShift stores a closed shift of the drawer opened by who on 10 Jan 2020, with what the server
// stored at close.
func (h *historyWorld) closedShift(t *testing.T, outlet, drawer, device, who uuid.UUID, opening, counted, expected int64) uuid.UUID {
	t.Helper()
	id := uuid.New()
	at := time.Date(2020, 1, 10, 2, 0, 0, 0, time.UTC)
	h.exec(t, `insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, status, opened_by, opened_at, opening_cash,
			closed_by, closed_at, counted_cash, expected_cash, variance)
		values ($1, $2, $3, $4, $5, 'closed', $6, $7, $8, $6, $7::timestamptz + interval '8 hours', $9, $10, $9::bigint - $10::bigint)`,
		id, h.biz, outlet, drawer, device, who, at, opening, counted, expected)
	return id
}

// sale stores a paid cash order of one line in the shift.
func (h *historyWorld) sale(t *testing.T, outlet, device, shift, who uuid.UUID, number string, total int64, customer string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	at := time.Date(2020, 1, 10, 4, 0, 0, 0, time.UTC)
	var cust any
	if customer != "" {
		c := uuid.New()
		h.exec(t, `insert into customers (id, business_id, name, created_at) values ($1, $2, $3, now())`, c, h.biz, customer)
		cust = c
	}
	h.exec(t, `insert into orders (id, business_id, outlet_id, device_id, shift_id, number, status, customer_id, tax_rate_bp, tax_inclusive,
			tax_includes_service, service_charge_bp, rounding_mode, rounding_unit, subtotal, total, paid_total, created_by, created_at, closed_by, closed_at)
		values ($1, $2, $3, $4, $5, $6, 'paid', $7, 0, false, false, 0, 'none', 100, $8, $8, $8, $9, $10, $9, $10)`,
		id, h.biz, outlet, device, shift, number, cust, total, who, at)
	h.exec(t, `insert into order_lines (id, business_id, order_id, variant_id, product_name, qty, unit_price, gross, net, created_by, created_at)
		values ($1, $2, $3, $4, 'Kopi Susu', 1.5, $5, $5, $5, $6, $7)`, uuid.New(), h.biz, id, h.variant, total, who, at)
	h.exec(t, `insert into payments (id, business_id, outlet_id, device_id, shift_id, order_id, method_code, amount, tendered, change_due, created_by, created_at)
		values ($1, $2, $3, $4, $5, $6, 'cash', $7, $7, 0, $8, $9)`, uuid.New(), h.biz, outlet, device, shift, id, total, who, at)
	return id
}

func (h *historyWorld) get(t *testing.T, b *browser, path string) (int, map[string]any) {
	t.Helper()
	r, o := b.send("GET", path, "", "X-Business-Id", h.biz.String())
	return r.StatusCode, o
}

func items(o map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := o["items"].([]any)
	for _, it := range list {
		out = append(out, it.(map[string]any))
	}
	return out
}

func TestShiftsOverHTTP(t *testing.T) {
	h := newHistoryWorld(t)
	// Shift A by the supervisor: opening 100.000, a sale of 55.000, pay-out 20.000 approved, counted 130.000.
	shiftA := h.closedShift(t, h.outA, h.drawerA, h.devA, h.superMember, 100000, 130000, 135000)
	h.sale(t, h.outA, h.devA, shiftA, h.superMember, "SA-K1-0001", 55000, "")
	h.exec(t, `insert into cash_movements (id, business_id, outlet_id, shift_id, device_id, kind, amount, category, note, created_by, approved_by, created_at)
		values ($1, $2, $3, $4, $5, 'pay_out', 20000, 'belanja', 'es batu', $6, $7, '2020-01-10T05:00:00Z')`,
		uuid.New(), h.biz, h.outA, shiftA, h.devA, h.staffA, h.superMember)
	// Shift A by a cashier, and shift B.
	otherA := h.closedShift(t, h.outA, h.drawerA, h.devA, h.staffA, 50000, 50000, 50000)
	shiftB := h.closedShift(t, h.outB, h.drawerB, h.devB, h.staffB, 70000, 69000, 70000)
	const day = "from=2020-01-10&to=2020-01-10"

	t.Run("the owner lists every outlet and sees the figures", func(t *testing.T) {
		code, o := h.get(t, h.owner, "/v1/shifts?"+day)
		if code != 200 || len(items(o)) != 3 {
			t.Fatalf("%d %v", code, o)
		}
		code, o = h.get(t, h.owner, "/v1/shifts/"+shiftA.String())
		if code != 200 {
			t.Fatalf("%d %v", code, o)
		}
		b, _ := o["breakdown"].(map[string]any)
		if o["expected_cash"] != 135000.0 || o["variance"] != -5000.0 || o["counted_cash"] != 130000.0 ||
			b["opening_cash"] != 100000.0 || b["cash_sales"] != 55000.0 || b["pay_out"] != 20000.0 || o["sales_total"] != 55000.0 {
			t.Fatalf("detail %v", o)
		}
		moves, _ := o["movements"].([]any)
		if len(moves) != 1 {
			t.Fatalf("movements %v", o["movements"])
		}
		m := moves[0].(map[string]any)
		if ap, _ := m["approved_by"].(map[string]any); ap["name"] != "Supervisor A" {
			t.Fatalf("the approver is not named: %v", m)
		}
	})

	t.Run("a manager of outlet A sees A only; B is out of scope", func(t *testing.T) {
		code, o := h.get(t, h.mgr, "/v1/shifts?"+day)
		got := itemField(o, "id")
		if code != 200 || len(got) != 2 || contains(got, shiftB) {
			t.Fatalf("%d %v", code, got)
		}
		if code, o := h.get(t, h.mgr, "/v1/shifts/"+shiftB.String()); code != 403 || o["code"] != "outlet_out_of_scope" {
			t.Fatalf("shift of B: %d %v", code, o)
		}
		if code, o := h.get(t, h.mgr, "/v1/shifts?outlet_id="+h.outB.String()); code != 403 || o["code"] != "outlet_out_of_scope" {
			t.Fatalf("list of B: %d %v", code, o)
		}
		if code, o := h.get(t, h.mgr, "/v1/shifts/"+shiftA.String()); code != 200 || o["expected_cash"] != 135000.0 {
			t.Fatalf("a manager holds shift.view_expected: %d %v", code, o)
		}
	})

	t.Run("a supervisor sees only the own shift, without the system figures", func(t *testing.T) {
		code, o := h.get(t, h.super, "/v1/shifts?"+day)
		list := items(o)
		if code != 200 || len(list) != 1 || list[0]["id"] != shiftA.String() {
			t.Fatalf("%d %v", code, o)
		}
		if v, ok := list[0]["expected_cash"]; !ok || v != nil || list[0]["variance"] != nil || list[0]["counted_cash"] != 130000.0 {
			t.Fatalf("a blind supervisor saw the system figures: %v", list[0])
		}
		code, o = h.get(t, h.super, "/v1/shifts/"+shiftA.String())
		if code != 200 || o["breakdown"] != nil || o["expected_cash"] != nil {
			t.Fatalf("own detail %d %v", code, o)
		}
		if code, _ := h.get(t, h.super, "/v1/shifts/"+otherA.String()); code != 404 {
			t.Fatalf("someone else's shift: %d", code)
		}
	})

	t.Run("who may not read, and paging", func(t *testing.T) {
		cashier := h.newBrowser(t)
		h.member(t, h.biz, cashier.signUp("086666666666", "rahasia-kasir"), "cashier")
		if code, _ := h.get(t, cashier, "/v1/shifts"); code != 403 {
			t.Fatalf("a cashier read shifts: %d", code)
		}
		code, o := h.get(t, h.owner, "/v1/shifts?limit=2&"+day)
		cursor, _ := o["next_cursor"].(string)
		if code != 200 || len(items(o)) != 2 || cursor == "" {
			t.Fatalf("first page %d %v", code, o)
		}
		code, o = h.get(t, h.owner, "/v1/shifts?limit=2&"+day+"&cursor="+cursor)
		if code != 200 || len(items(o)) != 1 || o["next_cursor"] != nil {
			t.Fatalf("second page %d %v", code, o)
		}
		if code, _ := h.get(t, h.owner, "/v1/shifts?from=2020-01-11&to=2020-01-10"); code != 400 {
			t.Fatalf("from after to: %d", code)
		}
	})
}

func TestOrderHistoryOverHTTP(t *testing.T) {
	h := newHistoryWorld(t)
	shiftA := h.closedShift(t, h.outA, h.drawerA, h.devA, h.superMember, 0, 0, 0)
	otherA := h.closedShift(t, h.outA, h.drawerA, h.devA, h.staffA, 0, 0, 0)
	shiftB := h.closedShift(t, h.outB, h.drawerB, h.devB, h.staffB, 0, 0, 0)
	o1 := h.sale(t, h.outA, h.devA, shiftA, h.staffA, "SA-K1-0001", 18000, "Bu Rina")
	o2 := h.sale(t, h.outA, h.devA, otherA, h.staffA, "SA-K1-0002", 25000, "Pak Budi")
	o3 := h.sale(t, h.outB, h.devB, shiftB, h.staffB, "SB-K1-0001", 18000, "Bu Rina")
	// A refund of o1 approved by the supervisor (CORE-07: the report names the approver).
	h.exec(t, `insert into refunds (id, business_id, outlet_id, device_id, shift_id, order_id, reason_code, total, created_by, approved_by, created_at)
		values ($1, $2, $3, $4, $5, $6, 'returned', 5000, $7, $8, '2020-01-10T06:00:00Z')`,
		uuid.New(), h.biz, h.outA, h.devA, shiftA, o1, h.staffA, h.superMember)
	const day = "from=2020-01-10&to=2020-01-10"
	ids := func(o map[string]any) []string { return itemField(o, "id") }

	t.Run("search by number, customer, and amount", func(t *testing.T) {
		for q, want := range map[string][]uuid.UUID{
			"number=K1-0002":                     {o2},
			"number=" + url.QueryEscape("sa-k1"): {o1, o2},
			"customer=rina":                      {o1, o3},
			"total=18000":                        {o1, o3},
			"number=" + url.QueryEscape("%"):     {}, // a wildcard is a character, not "everything"
			"status=voided":                      {},
		} {
			code, o := h.get(t, h.owner, "/v1/orders?"+day+"&"+q)
			got := ids(o)
			if code != 200 || len(got) != len(want) {
				t.Errorf("%s: %d %v, want %v", q, code, got, want)
				continue
			}
			for _, id := range want {
				if !contains(got, id) {
					t.Errorf("%s: %v misses %s", q, got, id)
				}
			}
		}
	})

	t.Run("detail names who acted and who approved", func(t *testing.T) {
		code, o := h.get(t, h.owner, "/v1/orders/"+o1.String())
		if code != 200 || o["number"] != "SA-K1-0001" || o["customer_name"] != "Bu Rina" || o["total"] != 18000.0 {
			t.Fatalf("%d %v", code, o)
		}
		lines, _ := o["lines"].([]any)
		pays, _ := o["payments"].([]any)
		refunds, _ := o["refunds"].([]any)
		if len(lines) != 1 || lines[0].(map[string]any)["qty"] != "1.500" || len(pays) != 1 || len(refunds) != 1 {
			t.Fatalf("lines %v payments %v refunds %v", lines, pays, refunds)
		}
		rf := refunds[0].(map[string]any)
		if ap, _ := rf["approved_by"].(map[string]any); ap["name"] != "Supervisor A" {
			t.Fatalf("refund approver %v", rf)
		}
		if by, _ := o["created_by"].(map[string]any); by["name"] != "Kasir A" {
			t.Fatalf("created_by %v", o["created_by"])
		}
	})

	t.Run("scope and own shift", func(t *testing.T) {
		code, o := h.get(t, h.mgr, "/v1/orders?"+day)
		if got := ids(o); code != 200 || len(got) != 2 || contains(got, o3) {
			t.Fatalf("manager of A: %d %v", code, got)
		}
		if code, o := h.get(t, h.mgr, "/v1/orders/"+o3.String()); code != 403 || o["code"] != "outlet_out_of_scope" {
			t.Fatalf("order of B: %d %v", code, o)
		}
		code, o = h.get(t, h.super, "/v1/orders?"+day)
		if got := ids(o); code != 200 || len(got) != 1 || got[0] != o1.String() {
			t.Fatalf("supervisor: %d %v", code, got)
		}
		if code, _ := h.get(t, h.super, "/v1/orders/"+o2.String()); code != 404 {
			t.Fatalf("an order of someone else's shift: %d", code)
		}
		if code, _ := h.get(t, h.super, "/v1/orders/"+o1.String()); code != 200 {
			t.Fatalf("own shift order: %d", code)
		}
		if code, _ := h.get(t, h.owner, "/v1/orders/"+uuid.NewString()); code != 404 {
			t.Fatalf("unknown order: %d", code)
		}
	})
}
