//go:build integration

package main

// Shift and cash pushed by a device (shift.open, shift.close, shift.note, cash.movement), through
// core/sync and the handlers main.go registers, over real Postgres (docs/specs/cash.md). It lives
// in cmd/api for the same reason as sales_sync_integration_test.go.

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	syncapi "pos/api/internal/core/sync/api"
)

// cashWorld is the sales world with the people a drawer needs, and the preset shift closed so each
// test opens its own.
type cashWorld struct {
	*salesWorld
	owner, manager, supervisor, cashier uuid.UUID
	// lead, when set, dates the next mutations this far after now instead of a minute before; a test
	// that changes a member and then approves uses it so the approval comes after the change.
	lead time.Duration
}

func newCashWorld(t *testing.T) *cashWorld {
	t.Helper()
	c := &cashWorld{salesWorld: newSalesWorld(t), owner: uuid.New(), manager: uuid.New(), supervisor: uuid.New()}
	c.cashier = c.a.cashier
	c.exec(t, c.a.biz, `insert into memberships (id, business_id, display_name, role, all_outlets, status) values
		($1, $4, 'Pemilik', 'owner', true, 'active'), ($2, $4, 'Manajer', 'manager', true, 'active'), ($3, $4, 'Supervisor', 'supervisor', true, 'active')`,
		c.owner, c.manager, c.supervisor, c.a.biz)
	// The people have worked here since yesterday: their rights history (0014) starts then, so an
	// approval dated a minute ago is checked against what they could do at that moment.
	c.exec(t, c.a.biz, `insert into membership_rights_history (business_id, membership_id, valid_from, role, status,
		permissions_add, permissions_remove, discount_limit_bp, all_outlets, outlet_ids)
		select m.business_id, m.id, now() - interval '1 day', m.role, m.status, m.permissions_add, m.permissions_remove,
		       m.discount_limit_bp, m.all_outlets,
		       coalesce((select array_agg(mo.outlet_id) from membership_outlets mo where mo.membership_id = m.id), '{}')
		from memberships m where m.business_id = $1`, c.a.biz)
	c.exec(t, c.a.biz, `update shifts set status = 'closed', closed_by = $2, closed_at = now(), counted_cash = 100000 where id = $1`, c.a.shift, c.cashier)
	return c
}

// send pushes one mutation of the device and returns the answer.
func (c *cashWorld) send(t *testing.T, typ string, actor, approver uuid.UUID, payload map[string]any) syncapi.Result {
	t.Helper()
	res, _ := c.sendAs(t, uuid.New(), typ, actor, approver, payload)
	return res
}

func (c *cashWorld) sendAs(t *testing.T, id uuid.UUID, typ string, actor, approver uuid.UUID, payload map[string]any) (syncapi.Result, syncapi.Mutation) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	c.seq++
	made := time.Now().Add(-time.Minute)
	if c.lead != 0 {
		made = time.Now().Add(c.lead)
	}
	m := syncapi.Mutation{ID: id, DeviceSeq: c.seq, Type: typ, CreatedAt: made, ActorID: actor, Payload: raw}
	if approver != uuid.Nil {
		m.ApprovedBy = &approver
	}
	res, _, err := c.svc.Push(context.Background(), c.a.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push: %v %v", res, err)
	}
	return res[0], m
}

func (c *cashWorld) open(t *testing.T, actor uuid.UUID, opening int64) uuid.UUID {
	t.Helper()
	id := uuid.New()
	want(t, c.send(t, "shift.open", actor, uuid.Nil, map[string]any{"shift": map[string]any{
		"id": id, "business_id": c.a.biz, "outlet_id": c.a.outlet, "device_id": c.a.device, "status": "open",
		"opened_by": actor, "opened_at": time.Now().Add(-time.Hour).UTC(), "opening_cash": opening}}), syncapi.Applied, "")
	return id
}

func (c *cashWorld) movement(t *testing.T, actor, approver uuid.UUID, shift uuid.UUID, kind string, amount int64, category, note string) syncapi.Result {
	t.Helper()
	return c.send(t, "cash.movement", actor, approver, map[string]any{"id": uuid.New(), "shift_id": shift, "kind": kind, "amount": amount,
		"category": category, "note": note, "created_at": time.Now().Add(-time.Minute).UTC()})
}

func (c *cashWorld) closeShift(t *testing.T, actor, shift uuid.UUID, counted int64, note string) syncapi.Result {
	t.Helper()
	p := map[string]any{"shift_id": shift, "closed_at": time.Now().Add(-time.Second).UTC(), "counted_cash": counted}
	if note != "" {
		p["close_note"] = note
	}
	return c.send(t, "shift.close", actor, uuid.Nil, p)
}

// sell stores a cash sale of Rp55.500 (tendered Rp60.000) in the shift through core/sales.
func (c *cashWorld) sell(t *testing.T, shift uuid.UUID) {
	t.Helper()
	s := c.a.sale()
	s.order["shift_id"] = shift
	s.payments[0]["shift_id"] = shift
	want(t, c.push(t, c.a, c.cashier, s), syncapi.Applied, "")
}

func (c *cashWorld) events(t *testing.T, typ string) int {
	return c.count(t, c.a.biz, `select count(*) from outbox_events where business_id = $1 and type = $2`, c.a.biz, typ)
}

func (c *cashWorld) shiftRow(t *testing.T, id uuid.UUID) (status string, expected, variance, counted *int64, noteRequired bool, note, review *string) {
	t.Helper()
	if err := c.d.Owner.QueryRow(context.Background(), `select status, expected_cash, variance, counted_cash, note_required, close_note, review_code from shifts where id = $1`, id).
		Scan(&status, &expected, &variance, &counted, &noteRequired, &note, &review); err != nil {
		t.Fatal(err)
	}
	return
}

func TestShiftOpenIsStoredOnce(t *testing.T) {
	c := newCashWorld(t)
	id := uuid.New()
	payload := map[string]any{"shift": map[string]any{"id": id, "device_id": c.a.device, "opened_at": time.Now().Add(-time.Hour).UTC(), "opening_cash": 500000}}
	res, m := c.sendAs(t, uuid.New(), "shift.open", c.cashier, uuid.Nil, payload)
	want(t, res, syncapi.Applied, "")

	var drawer, openedBy, device uuid.UUID
	var status string
	var opening int64
	if err := c.d.Owner.QueryRow(context.Background(), `select cash_drawer_id, opened_by, device_id, status, opening_cash from shifts where id = $1`, id).
		Scan(&drawer, &openedBy, &device, &status, &opening); err != nil {
		t.Fatal(err)
	}
	if drawer != c.a.drawer || openedBy != c.cashier || device != c.a.device || status != "open" || opening != 500000 {
		t.Fatalf("shift %s %s %s %s %d", drawer, openedBy, device, status, opening)
	}
	if n := c.events(t, "shift.opened"); n != 1 {
		t.Fatalf("shift.opened events: %d", n)
	}

	// The same mutation again is a duplicate; the same shift in a new mutation changes nothing.
	got, _ := c.sendAs(t, m.ID, "shift.open", c.cashier, uuid.Nil, payload)
	want(t, got, syncapi.Duplicate, "")
	want(t, c.send(t, "shift.open", c.cashier, uuid.Nil, payload), syncapi.Applied, "")
	if n, e := c.count(t, c.a.biz, `select count(*) from shifts where id = $1`, id), c.events(t, "shift.opened"); n != 1 || e != 1 {
		t.Fatalf("after resends: %d shifts, %d events", n, e)
	}
}

func TestShiftOpenRefusals(t *testing.T) {
	c := newCashWorld(t)
	open := func(shift map[string]any, actor uuid.UUID) syncapi.Result {
		return c.send(t, "shift.open", actor, uuid.Nil, map[string]any{"shift": shift})
	}
	id := func() uuid.UUID { return uuid.New() }
	want(t, open(map[string]any{"id": id(), "opening_cash": -1}, c.cashier), syncapi.Rejected, "invalid_payload")
	want(t, open(map[string]any{"id": id()}, c.cashier), syncapi.Rejected, "invalid_payload")
	want(t, open(map[string]any{"opening_cash": 1}, c.cashier), syncapi.Rejected, "invalid_payload")
	want(t, open(map[string]any{"id": id(), "opening_cash": 1, "device_id": uuid.New()}, c.cashier), syncapi.Rejected, "wrong_scope")
	want(t, open(map[string]any{"id": id(), "opening_cash": 1}, uuid.New()), syncapi.Rejected, "unknown_actor")
	want(t, open(map[string]any{"id": id(), "opening_cash": 1}, c.a.other), syncapi.Rejected, "unknown_actor") // a member of the other business

	// A shift id of another business is taken.
	foreign := c.b.shift
	want(t, open(map[string]any{"id": foreign, "opening_cash": 1}, c.cashier), syncapi.Rejected, "shift_id_taken")
	if n := c.count(t, c.a.biz, `select count(*) from shifts where business_id = $1 and status <> 'closed'`, c.a.biz); n != 0 {
		t.Fatalf("refused openings left %d shifts", n)
	}
}

func TestShiftOpenedByWhoMayNotIsKept(t *testing.T) {
	for name, tc := range map[string]struct {
		actor func(*cashWorld) uuid.UUID
		code  string
	}{
		"disabled":  {func(c *cashWorld) uuid.UUID { return c.a.disabled }, "actor_disabled"},
		"elsewhere": {func(c *cashWorld) uuid.UUID { return c.a.elsewhere }, "actor_outlet"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCashWorld(t)
			id := uuid.New()
			want(t, c.send(t, "shift.open", tc.actor(c), uuid.Nil, map[string]any{"shift": map[string]any{"id": id, "opening_cash": 1000}}), syncapi.NeedsReview, tc.code)
			if status, _, _, _, _, _, _ := c.shiftRow(t, id); status != "open" {
				t.Fatalf("status %s", status)
			}
		})
	}
}

func TestSecondOpenShiftOnADrawerIsKeptAndMarked(t *testing.T) {
	c := newCashWorld(t)
	first := c.open(t, c.cashier, 100000)

	second := uuid.New()
	res := c.send(t, "shift.open", c.cashier, uuid.Nil, map[string]any{"shift": map[string]any{"id": second, "opening_cash": 200000}})
	want(t, res, syncapi.NeedsReview, "shift_conflict")

	if status, _, _, _, _, _, review := c.shiftRow(t, second); status != "conflict" || review == nil || *review != "shift_conflict" {
		t.Fatalf("second shift: %s %v", status, review)
	}
	if status, _, _, _, _, _, _ := c.shiftRow(t, first); status != "open" {
		t.Fatalf("first shift: %s", status)
	}
	if n := c.count(t, c.a.biz, `select count(*) from shifts where cash_drawer_id = $1 and status = 'open'`, c.a.drawer); n != 1 {
		t.Fatalf("%d open shifts on the drawer", n)
	}
	// Its sales stay linked to it, and it can still be closed; the mark stays.
	c.sell(t, second)
	if n := c.count(t, c.a.biz, `select count(*) from payments where shift_id = $1`, second); n != 1 {
		t.Fatalf("payments of the second shift: %d", n)
	}
	want(t, c.closeShift(t, c.manager, second, 255500, ""), syncapi.Applied, "")
	if status, exp, _, _, _, _, review := c.shiftRow(t, second); status != "closed" || exp == nil || *exp != 255500 || review == nil {
		t.Fatalf("closed conflict shift: %s %v %v", status, exp, review)
	}
	// With the conflict closed, the first is still the one open shift, and a new open is a conflict again.
	if n := c.count(t, c.a.biz, `select count(*) from shifts where cash_drawer_id = $1 and status = 'open'`, c.a.drawer); n != 1 {
		t.Fatalf("%d open shifts on the drawer", n)
	}
}

func TestExpectedCashIsComputedFromTheDrawer(t *testing.T) {
	// opening 500.000 + sale 55.500 (cash, net of change) + cash in 10.000 - cash out 20.000 = 545.500
	build := func(t *testing.T, c *cashWorld) uuid.UUID {
		shift := c.open(t, c.cashier, 500000)
		c.sell(t, shift)
		want(t, c.movement(t, c.cashier, uuid.Nil, shift, "pay_in", 10000, "receh", ""), syncapi.Applied, "")
		want(t, c.movement(t, c.cashier, c.supervisor, shift, "pay_out", 20000, "belanja", "es batu"), syncapi.Applied, "")
		return shift
	}

	t.Run("a cashier closes blind", func(t *testing.T) {
		c := newCashWorld(t)
		shift := build(t, c)
		res := c.closeShift(t, c.cashier, shift, 543500, "") // 2.000 short: within the Rp5.000 limit
		want(t, res, syncapi.Applied, "")
		if len(res.Answer) != 0 {
			t.Fatalf("a cashier was told %v", res.Answer)
		}
		status, exp, variance, counted, noteRequired, _, _ := c.shiftRow(t, shift)
		if status != "closed" || *exp != 545500 || *variance != -2000 || *counted != 543500 || noteRequired {
			t.Fatalf("stored: %s expected %d variance %d counted %d note_required %v", status, *exp, *variance, *counted, noteRequired)
		}
		if n := c.events(t, "shift.closed"); n != 1 {
			t.Fatalf("shift.closed events: %d", n)
		}
	})

	t.Run("a manager sees expected cash, variance and the parts", func(t *testing.T) {
		c := newCashWorld(t)
		shift := build(t, c)
		res := c.closeShift(t, c.manager, shift, 547500, "")
		want(t, res, syncapi.Applied, "")
		got := map[string]any{"expected_cash": res.Answer["expected_cash"], "variance": res.Answer["variance"]}
		if !reflect.DeepEqual(got, map[string]any{"expected_cash": int64(545500), "variance": int64(2000)}) {
			t.Fatalf("answer %v", res.Answer)
		}
		parts, _ := res.Answer["breakdown"].(map[string]int64)
		if parts["opening_cash"] != 500000 || parts["cash_sales"] != 55500 || parts["pay_in"] != 10000 || parts["pay_out"] != 20000 || parts["refunds_cash"] != 0 {
			t.Fatalf("breakdown %v", res.Answer["breakdown"])
		}
		if _, there := res.Answer["note_required"]; there {
			t.Fatal("a variance of 2.000 needs no note")
		}
	})

	t.Run("a business that turned the blind close off shows the cashier", func(t *testing.T) {
		c := newCashWorld(t)
		c.exec(t, c.a.biz, `update business_settings set blind_close = false where business_id = $1`, c.a.biz)
		shift := build(t, c)
		res := c.closeShift(t, c.cashier, shift, 545500, "")
		if res.Answer["expected_cash"] != int64(545500) || res.Answer["variance"] != int64(0) {
			t.Fatalf("answer %v", res.Answer)
		}
	})

	t.Run("a refund in cash and a debt paid in cash count", func(t *testing.T) {
		c := newCashWorld(t)
		shift := c.open(t, c.cashier, 100000)
		order, customer, receivable := uuid.New(), uuid.New(), uuid.New()
		// Rows the sales and receivables domains will write; the drawer only reads them.
		c.exec(t, c.a.biz, `insert into orders (id, business_id, outlet_id, device_id, shift_id, number, channel, status, tax_rate_bp, tax_inclusive, tax_includes_service,
			service_charge_bp, rounding_mode, rounding_unit, subtotal, total, paid_total, created_by, created_at)
			values ($1, $2, $3, $4, $5, 'KMG-K1-X-1', 'pos', 'paid', 0, false, false, 0, 'none', 1, 30000, 30000, 30000, $6, now())`, order, c.a.biz, c.a.outlet, c.a.device, shift, c.cashier)
		c.exec(t, c.a.biz, `insert into customers (id, business_id, name, created_at) values ($1, $2, 'Pak Anton', now())`, customer, c.a.biz)
		c.exec(t, c.a.biz, `insert into receivables (id, business_id, customer_id, order_id, amount, paid_amount, due_date, status, created_by, created_at)
			values ($1, $2, $3, $4, 30000, 30000, current_date, 'paid', $5, now())`, receivable, c.a.biz, customer, order, c.cashier)
		c.exec(t, c.a.biz, `insert into payments (id, business_id, outlet_id, device_id, shift_id, receivable_id, method_code, amount, tendered, change_due, created_by, created_at)
			values ($1, $2, $3, $4, $5, $6, 'cash', 30000, 30000, 0, $7, now())`, uuid.New(), c.a.biz, c.a.outlet, c.a.device, shift, receivable, c.cashier)
		refund := uuid.New()
		c.exec(t, c.a.biz, `insert into refunds (id, business_id, outlet_id, device_id, shift_id, order_id, reason_code, total, created_by, approved_by, created_at)
			values ($1, $2, $3, $4, $5, $6, 'returned', 12000, $7, $8, now())`, refund, c.a.biz, c.a.outlet, c.a.device, shift, order, c.cashier, c.supervisor)
		c.exec(t, c.a.biz, `insert into refund_payments (id, business_id, refund_id, method_code, amount) values ($1, $2, $3, 'cash', 12000)`, uuid.New(), c.a.biz, refund)
		// 100.000 + 30.000 (debt paid in cash) - 12.000 (cash refund) = 118.000
		res := c.closeShift(t, c.owner, shift, 118000, "")
		want(t, res, syncapi.Applied, "")
		if res.Answer["expected_cash"] != int64(118000) {
			t.Fatalf("answer %v", res.Answer)
		}
	})
}

func TestVarianceNeedsANoteOnlyAboveTheLimit(t *testing.T) {
	// The default limit is Rp5.000: exactly 5.000 needs no note, 5.001 does, either direction.
	for name, tc := range map[string]struct {
		counted int64
		note    string
		needed  bool
	}{
		"short by 5.000":                {95000, "", false},
		"short by 5.001":                {94999, "", true},
		"over by 5.000":                 {105000, "", false},
		"over by 5.001":                 {105001, "", true},
		"short by 5.001 with a note":    {94999, "uang receh hilang", false},
		"exactly right":                 {100000, "", false},
		"short by a lot, with the note": {50000, "kembalian salah", false},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCashWorld(t)
			shift := c.open(t, c.cashier, 100000)
			res := c.closeShift(t, c.cashier, shift, tc.counted, tc.note)
			want(t, res, syncapi.Applied, "")
			// The cashier is told whether a note is due and nothing else: no number, no direction.
			wantAnswer := map[string]any{}
			if tc.needed {
				wantAnswer["note_required"] = true
			}
			if !reflect.DeepEqual(res.Answer, wantAnswer) && !(len(res.Answer) == 0 && len(wantAnswer) == 0) {
				t.Fatalf("answer %v, want %v", res.Answer, wantAnswer)
			}
			if _, _, _, _, required, _, _ := c.shiftRow(t, shift); required != tc.needed {
				t.Fatalf("note_required stored %v", required)
			}
		})
	}

	t.Run("the owner changes the limit", func(t *testing.T) {
		c := newCashWorld(t)
		c.exec(t, c.a.biz, `update business_settings set cash_variance_note_threshold = 20000 where business_id = $1`, c.a.biz)
		shift := c.open(t, c.cashier, 100000)
		res := c.closeShift(t, c.cashier, shift, 85000, "")
		if len(res.Answer) != 0 {
			t.Fatalf("a variance of 15.000 under a limit of 20.000 needs no note: %v", res.Answer)
		}
	})
}

func TestShiftNote(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	res, closeM := c.sendAs(t, uuid.New(), "shift.close", c.cashier, uuid.Nil, map[string]any{"shift_id": shift, "counted_cash": 90000})
	want(t, res, syncapi.Applied, "")
	if res.Answer["note_required"] != true {
		t.Fatalf("answer %v", res.Answer)
	}

	// A device that lost the answer and sends the close again hears the same.
	again, _ := c.sendAs(t, closeM.ID, "shift.close", c.cashier, uuid.Nil, map[string]any{"shift_id": shift, "counted_cash": 90000})
	want(t, again, syncapi.Duplicate, "")
	if again.Answer["note_required"] != true {
		t.Fatalf("resent answer %v", again.Answer)
	}

	note := func(actor uuid.UUID, text string) syncapi.Result {
		return c.send(t, "shift.note", actor, uuid.Nil, map[string]any{"shift_id": shift, "close_note": text})
	}
	want(t, note(c.manager, "saya yang menulis"), syncapi.Rejected, "not_closer")
	want(t, note(c.cashier, "   "), syncapi.Rejected, "invalid_payload")
	want(t, note(c.cashier, "uang receh dipinjam bagian dapur"), syncapi.Applied, "")
	if _, _, _, _, required, text, _ := c.shiftRow(t, shift); required || text == nil || *text != "uang receh dipinjam bagian dapur" {
		t.Fatalf("after the note: required %v text %v", required, text)
	}
	want(t, note(c.cashier, "sekali lagi"), syncapi.Rejected, "note_not_required")

	// A shift that is still open takes no note, and a close that carried one needs none.
	open := c.open(t, c.cashier, 1000)
	want(t, c.send(t, "shift.note", c.cashier, uuid.Nil, map[string]any{"shift_id": open, "close_note": "x"}), syncapi.Rejected, "not_closer")
}

func TestShiftCloseChecks(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	closeWith := func(p map[string]any) syncapi.Result {
		p["shift_id"] = shift
		return c.send(t, "shift.close", c.cashier, uuid.Nil, p)
	}
	want(t, closeWith(map[string]any{}), syncapi.Rejected, "invalid_payload")
	want(t, closeWith(map[string]any{"counted_cash": -1}), syncapi.Rejected, "invalid_payload")
	want(t, closeWith(map[string]any{"counted_cash": 150000, "denominations": map[string]int{"100000": 1, "50000": 1, "2000": 1}}), syncapi.Rejected, "validation_failed")
	want(t, closeWith(map[string]any{"denominations": map[string]int{"abc": 1}}), syncapi.Rejected, "invalid_payload")
	want(t, closeWith(map[string]any{"denominations": map[string]int{"1000": -1}}), syncapi.Rejected, "invalid_payload")
	want(t, c.send(t, "shift.close", c.cashier, uuid.Nil, map[string]any{"shift_id": uuid.New(), "counted_cash": 1}), syncapi.Rejected, "unknown_shift")
	want(t, c.send(t, "shift.close", c.cashier, uuid.Nil, map[string]any{"shift_id": c.b.shift, "counted_cash": 1}), syncapi.Rejected, "unknown_shift")
	want(t, c.send(t, "shift.close", uuid.New(), uuid.Nil, map[string]any{"shift_id": shift, "counted_cash": 1}), syncapi.Rejected, "unknown_actor")
	if status, _, _, _, _, _, _ := c.shiftRow(t, shift); status != "open" {
		t.Fatalf("a refused close changed the shift: %s", status)
	}

	// Notes and coins per denomination are enough on their own, and are kept as sent.
	want(t, closeWith(map[string]any{"denominations": map[string]int{"50000": 1, "20000": 2, "10000": 1}}), syncapi.Applied, "")
	var counted int64
	var detail string
	if err := c.d.Owner.QueryRow(context.Background(), `select counted_cash, counted_detail::text from shifts where id = $1`, shift).Scan(&counted, &detail); err != nil || counted != 100000 {
		t.Fatalf("counted %d %v", counted, err)
	}
	var kept map[string]int
	if err := json.Unmarshal([]byte(detail), &kept); err != nil || kept["20000"] != 2 {
		t.Fatalf("detail %s", detail)
	}

	// Closing a closed shift again changes nothing and publishes nothing more.
	want(t, closeWith(map[string]any{"counted_cash": 100000}), syncapi.Applied, "")
	if n := c.events(t, "shift.closed"); n != 1 {
		t.Fatalf("shift.closed events: %d", n)
	}
}

func TestCashMovementChecks(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	move := func(kind string, amount int64, category, note string) syncapi.Result {
		return c.movement(t, c.manager, uuid.Nil, shift, kind, amount, category, note)
	}
	want(t, move("pay_in", 0, "receh", ""), syncapi.Rejected, "invalid_payload")
	want(t, move("pay_in", -5, "receh", ""), syncapi.Rejected, "invalid_payload")
	want(t, move("pay_out", 5000, "es_batu", ""), syncapi.Rejected, "invalid_payload")
	want(t, move("pay_out", 5000, "", ""), syncapi.Rejected, "invalid_payload")
	want(t, move("pay_out", 5000, "lainnya", ""), syncapi.Rejected, "invalid_payload")
	want(t, move("transfer", 5000, "receh", ""), syncapi.Rejected, "invalid_payload")
	want(t, move("no_sale_open", 100, "", ""), syncapi.Rejected, "invalid_payload")
	want(t, move("pay_in", 2_000_000_001, "receh", ""), syncapi.Rejected, "invalid_payload")
	want(t, c.send(t, "cash.movement", c.manager, uuid.Nil, map[string]any{"id": uuid.New(), "shift_id": uuid.New(), "kind": "pay_in", "amount": 1, "category": "receh"}), syncapi.Rejected, "unknown_shift")
	want(t, c.send(t, "cash.movement", c.manager, uuid.Nil, map[string]any{"id": uuid.New(), "shift_id": c.b.shift, "kind": "pay_in", "amount": 1, "category": "receh"}), syncapi.Rejected, "unknown_shift")
	want(t, c.movement(t, uuid.New(), uuid.Nil, shift, "pay_in", 1, "receh", ""), syncapi.Rejected, "unknown_actor")
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements`); n != 0 {
		t.Fatalf("refused movements left %d rows", n)
	}

	// Every category, with the note "lainnya" needs.
	for _, cat := range []string{"belanja", "receh", "setoran"} {
		want(t, move("pay_in", 1000, cat, ""), syncapi.Applied, "")
	}
	want(t, move("pay_out", 1000, "lainnya", "parkir"), syncapi.Applied, "")

	// A movement is stored once, whatever mutation brought it.
	id := uuid.New()
	p := map[string]any{"id": id, "shift_id": shift, "kind": "pay_in", "amount": 7000, "category": "setoran"}
	want(t, c.send(t, "cash.movement", c.manager, uuid.Nil, p), syncapi.Applied, "")
	want(t, c.send(t, "cash.movement", c.manager, uuid.Nil, p), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements where id = $1`, id); n != 1 {
		t.Fatalf("%d rows for one movement", n)
	}
	p["id"] = uuid.New()
	p["shift_id"] = c.b.shift
	want(t, c.send(t, "cash.movement", c.manager, uuid.Nil, p), syncapi.Rejected, "unknown_shift")
	p["id"], p["shift_id"] = id, uuid.New()
	want(t, c.send(t, "cash.movement", c.manager, uuid.Nil, p), syncapi.Rejected, "movement_id_taken") // the id belongs to a movement of another shift

	// Movements are append-only: a closed shift takes no more.
	want(t, c.closeShift(t, c.manager, shift, 100000, ""), syncapi.Applied, "")
	want(t, move("pay_in", 1000, "receh", ""), syncapi.Rejected, "shift_closed")
}

func TestPayOutNeedsASupervisor(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	out := func(actor, approver uuid.UUID) syncapi.Result {
		return c.movement(t, actor, approver, shift, "pay_out", 20000, "belanja", "es batu")
	}

	want(t, out(c.cashier, uuid.Nil), syncapi.Rejected, "approval_required")
	want(t, out(c.cashier, c.cashier), syncapi.Rejected, "approver_invalid")  // nobody approves themselves
	want(t, out(c.cashier, uuid.New()), syncapi.Rejected, "approver_invalid") // no such member
	want(t, out(c.cashier, c.a.other), syncapi.Rejected, "approver_invalid")  // a member of another business
	want(t, out(c.cashier, c.a.elsewhere), syncapi.Rejected, "approver_invalid")
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements`); n != 0 {
		t.Fatalf("refused pay-outs left %d rows", n)
	}

	// A supervisor who lost the right, or was disabled, before approving does not approve.
	c.lead = 2 * time.Second // the approvals below come after the changes
	c.exec(t, c.a.biz, `update memberships set permissions_remove = '{cash.pay_out}' where id = $1`, c.supervisor)
	want(t, out(c.cashier, c.supervisor), syncapi.Rejected, "approver_invalid")
	c.exec(t, c.a.biz, `update memberships set permissions_remove = '{}' where id = $1`, c.supervisor)
	c.exec(t, c.a.biz, `update memberships set status = 'disabled' where id = $1`, c.supervisor)
	want(t, out(c.cashier, c.supervisor), syncapi.Rejected, "approver_invalid")
	c.exec(t, c.a.biz, `update memberships set status = 'active' where id = $1`, c.supervisor)
	c.lead = 0

	want(t, out(c.cashier, c.supervisor), syncapi.Applied, "")
	var by, approvedBy uuid.UUID
	var amount int64
	var category string
	if err := c.d.Owner.QueryRow(context.Background(), `select created_by, approved_by, amount, category from cash_movements where kind = 'pay_out'`).Scan(&by, &approvedBy, &amount, &category); err != nil {
		t.Fatal(err)
	}
	if by != c.cashier || approvedBy != c.supervisor || amount != 20000 || category != "belanja" {
		t.Fatalf("pay-out by %s approved by %s: %d %s", by, approvedBy, amount, category)
	}
	var audited uuid.UUID
	if err := c.d.Owner.QueryRow(context.Background(), `select approved_by from audit_log where action = 'cash.pay_out' and target_id = $1 and actor_membership_id = $2`, shift, c.cashier).Scan(&audited); err != nil || audited != c.supervisor {
		t.Fatalf("audit of the pay-out: %v %v", audited, err)
	}
	if n := c.events(t, "cash.movement_recorded"); n != 1 {
		t.Fatalf("cash.movement_recorded events: %d", n)
	}

	// A person who holds the right does not need an approval, and a named approver is not recorded.
	want(t, out(c.manager, c.supervisor), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements where created_by = $1 and approved_by is null`, c.manager); n != 1 {
		t.Fatalf("manager pay-out: %d rows without approver", n)
	}

	// The pay-out lowers the expected cash by its amount (20.000 twice here).
	res := c.closeShift(t, c.owner, shift, 60000, "")
	if res.Answer["expected_cash"] != int64(60000) {
		t.Fatalf("expected cash %v, want 100.000 - 2 x 20.000", res.Answer["expected_cash"])
	}
}

// A shift of another device of the same outlet is "unknown" to this one, for every mutation that
// names a shift, and nothing of it changes (review of #119).
func TestShiftOfAnotherDeviceIsUnknown(t *testing.T) {
	c := newCashWorld(t)
	otherDevice, otherDrawer, otherShift := uuid.New(), uuid.New(), uuid.New()
	c.exec(t, c.a.biz, `insert into devices (id, business_id, outlet_id, code, name, platform, token_hash, paired_by)
		values ($1, $2, $3, 'K2', 'Kasir 2', 'web', $4, $5)`, otherDevice, c.a.biz, c.a.outlet, uuid.NewString(), c.cashier)
	c.exec(t, c.a.biz, `insert into cash_drawers (id, business_id, outlet_id, name, device_id) values ($1, $2, $3, 'Laci 2', $4)`, otherDrawer, c.a.biz, c.a.outlet, otherDevice)
	c.exec(t, c.a.biz, `insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, opened_by, opened_at, opening_cash)
		values ($1, $2, $3, $4, $5, $6, now(), 100000)`, otherShift, c.a.biz, c.a.outlet, otherDrawer, otherDevice, c.cashier)

	want(t, c.closeShift(t, c.cashier, otherShift, 100000, ""), syncapi.Rejected, "unknown_shift")
	want(t, c.send(t, "shift.note", c.cashier, uuid.Nil, map[string]any{"shift_id": otherShift, "close_note": "x"}), syncapi.Rejected, "unknown_shift")
	want(t, c.movement(t, c.manager, uuid.Nil, otherShift, "pay_in", 5000, "receh", ""), syncapi.Rejected, "unknown_shift")

	if status, _, _, _, _, _, _ := c.shiftRow(t, otherShift); status != "open" {
		t.Fatalf("a refused close changed the shift of the other device: %s", status)
	}
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements where shift_id = $1`, otherShift); n != 0 {
		t.Fatalf("a refused movement left %d rows in the shift of the other device", n)
	}
	if n := c.events(t, "shift.closed"); n != 0 {
		t.Fatalf("shift.closed events: %d", n)
	}
}

// A supervisor who holds the right but works in another outlet does not approve a pay-out here;
// once they work in this outlet too, they do (review of #119).
func TestApproverFromAnotherOutletIsRefused(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	away := uuid.New()
	c.exec(t, c.a.biz, `insert into memberships (id, business_id, display_name, role, all_outlets, status) values
		($1, $2, 'Supervisor Cabang', 'supervisor', false, 'active')`, away, c.a.biz)
	c.exec(t, c.a.biz, `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, c.a.biz, away, c.a.otherOutlet)
	out := func() syncapi.Result {
		return c.movement(t, c.cashier, away, shift, "pay_out", 20000, "belanja", "es batu")
	}

	want(t, out(), syncapi.Rejected, "approver_invalid")
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements`); n != 0 {
		t.Fatalf("a pay-out approved from another outlet left %d rows", n)
	}

	c.exec(t, c.a.biz, `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, c.a.biz, away, c.a.outlet)
	want(t, out(), syncapi.Applied, "")
}

func TestApproverWhoChangedAfterwardsIsKeptForReview(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	// The supervisor lost the right after the pay-out was made (a staff audit entry later than the
	// mutation): the pay-out is kept and flagged, not refused (auth-and-roles section 5, rule 5).
	c.exec(t, c.a.biz, `update memberships set permissions_remove = '{cash.pay_out}' where id = $1`, c.supervisor)
	c.exec(t, c.a.biz, `insert into audit_log (business_id, actor_membership_id, action, target_type, target_id) values ($1, $2, 'staff.update', 'membership', $3)`, c.a.biz, c.owner, c.supervisor)
	want(t, c.movement(t, c.cashier, c.supervisor, shift, "pay_out", 20000, "belanja", "es batu"), syncapi.NeedsReview, "approver_changed")
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements where approved_by = $1`, c.supervisor); n != 1 {
		t.Fatalf("the flagged pay-out was not stored: %d", n)
	}
}

func TestCashInRaisesTheExpectedCash(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	want(t, c.movement(t, c.cashier, uuid.Nil, shift, "pay_in", 10000, "receh", "dari bank"), syncapi.Applied, "")
	res := c.closeShift(t, c.manager, shift, 110000, "")
	if res.Answer["expected_cash"] != int64(110000) || res.Answer["variance"] != int64(0) {
		t.Fatalf("answer %v", res.Answer)
	}

	// A cashier whose pay-in right was taken away: the money is in the drawer, so it is kept and flagged.
	c2 := newCashWorld(t)
	shift2 := c2.open(t, c2.cashier, 100000)
	c2.exec(t, c2.a.biz, `update memberships set permissions_remove = '{cash.pay_in}' where id = $1`, c2.cashier)
	want(t, c2.movement(t, c2.cashier, uuid.Nil, shift2, "pay_in", 10000, "receh", ""), syncapi.NeedsReview, "actor_permission")
}

func TestOpeningTheDrawerWithoutASaleIsAudited(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	open := func(actor, approver uuid.UUID) syncapi.Result {
		return c.send(t, "cash.movement", actor, approver, map[string]any{"id": uuid.New(), "shift_id": shift, "kind": "no_sale_open", "amount": 0, "note": "tukar uang"})
	}
	want(t, open(c.cashier, uuid.Nil), syncapi.Rejected, "approval_required") // the cashier lacks cash.drawer.open
	if n := c.count(t, c.a.biz, `select count(*) from audit_log where action = 'cash.drawer_opened'`); n != 0 {
		t.Fatalf("a refused opening was audited: %d", n)
	}
	want(t, open(c.manager, uuid.Nil), syncapi.Applied, "")
	want(t, open(c.cashier, c.supervisor), syncapi.Applied, "")

	rows, err := c.d.Owner.Query(context.Background(), `select actor_membership_id, approved_by, device_id, data->>'occurred_at' from audit_log where action = 'cash.drawer_opened' order by id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []uuid.UUID
	for rows.Next() {
		var actor uuid.UUID
		var approver *uuid.UUID
		var device uuid.UUID
		var at *string
		if err := rows.Scan(&actor, &approver, &device, &at); err != nil {
			t.Fatal(err)
		}
		if device != c.a.device || at == nil || *at == "" {
			t.Fatalf("audit entry without device or time: %s %v", device, at)
		}
		got = append(got, actor)
	}
	if !reflect.DeepEqual(got, []uuid.UUID{c.manager, c.cashier}) {
		t.Fatalf("audited actors %v", got)
	}
	// It moves no money.
	res := c.closeShift(t, c.manager, shift, 100000, "")
	if res.Answer["expected_cash"] != int64(100000) {
		t.Fatalf("answer %v", res.Answer)
	}
}

func TestShiftOpenByWhoLacksTheRightIsKept(t *testing.T) {
	c := newCashWorld(t)
	// Effective rights, not the role: a cashier can open a shift, and loses it when the owner removes it.
	want(t, c.send(t, "shift.open", c.cashier, uuid.Nil, map[string]any{"shift": map[string]any{"id": uuid.New(), "opening_cash": 1000}}), syncapi.Applied, "")
	c.exec(t, c.a.biz, `update shifts set status = 'closed', closed_at = now(), counted_cash = 0 where business_id = $1 and status = 'open'`, c.a.biz)
	c.exec(t, c.a.biz, `update memberships set permissions_remove = '{shift.open_close}' where id = $1`, c.cashier)
	id := uuid.New()
	want(t, c.send(t, "shift.open", c.cashier, uuid.Nil, map[string]any{"shift": map[string]any{"id": id, "opening_cash": 1000}}), syncapi.NeedsReview, "actor_permission")
	if status, _, _, _, _, _, _ := c.shiftRow(t, id); status != "open" {
		t.Fatalf("status %s", status)
	}
	// A manager just opens (once the drawer is free again).
	c.exec(t, c.a.biz, `update shifts set status = 'closed', closed_at = now(), counted_cash = 0 where business_id = $1 and status = 'open'`, c.a.biz)
	want(t, c.send(t, "shift.open", c.manager, uuid.Nil, map[string]any{"shift": map[string]any{"id": uuid.New(), "opening_cash": 1000}}), syncapi.Applied, "")
}

func TestSalesLandOnTheOpenedShift(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 500000)
	c.sell(t, shift)
	if n := c.count(t, c.a.biz, `select count(*) from payments where business_id = $1 and shift_id = $2`, c.a.biz, shift); n != 1 {
		t.Fatalf("payments of the shift: %d", n)
	}
}
