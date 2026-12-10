//go:build integration

package main

// Customers and kasbon (CORE-30, CORE-20, docs/specs/customers.md) through core/sync, core/sales and
// the customers service over real Postgres, as pos_app.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/customers"
	customersapi "pos/api/internal/core/customers/api"
	platformcore "pos/api/internal/core/platform"
	reports "pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// upsert pushes customer.upsert as the cashier with the mutation dated at.
func (w *salesWorld) upsert(t *testing.T, sh tenantShop, payload map[string]any, at time.Time) syncapi.Result {
	t.Helper()
	raw, _ := json.Marshal(payload)
	w.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: w.seq, Type: customersapi.MutationCustomerUpsert, CreatedAt: at, ActorID: sh.cashier, Payload: raw}
	res, _, err := w.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push: %v %v", res, err)
	}
	return res[0]
}

func (w *salesWorld) customerRow(t *testing.T, sh tenantShop, id uuid.UUID) (name string, phone, note, conflict *string) {
	t.Helper()
	ctx := context.Background()
	if err := w.d.Owner.QueryRow(ctx, `select name, phone, note, phone_conflict from customers where id = $1 and business_id = $2`, id, sh.biz).
		Scan(&name, &phone, &note, &conflict); err != nil {
		t.Fatal(err)
	}
	return
}

func str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestCustomerUpsertFromTheCashier(t *testing.T) {
	w := newBareSalesWorld(t)
	registerSyncEntities(w.svc)
	id, other := uuid.New(), uuid.New()
	t0 := time.Now().Add(-time.Hour).UTC()

	want(t, w.upsert(t, w.a, map[string]any{"id": id, "name": "  Pak  Anton ", "phone": "+62 812-1111-2222"}, t0), syncapi.Applied, "")
	if name, phone, note, _ := w.customerRow(t, w.a, id); name != "Pak Anton" || str(phone) != "081211112222" || note != nil {
		t.Fatalf("created %q %s %s", name, str(phone), str(note))
	}
	// A new customer needs a name; a phone must be a phone.
	want(t, w.upsert(t, w.a, map[string]any{"id": uuid.New(), "phone": "0812"}, t0), syncapi.Rejected, "invalid_payload")
	want(t, w.upsert(t, w.a, map[string]any{"id": uuid.New(), "name": "X", "phone": "abc"}, t0), syncapi.Rejected, "invalid_payload")

	// Column by column, latest change wins: an older rename arriving late is ignored, the note is not.
	want(t, w.upsert(t, w.a, map[string]any{"id": id, "name": "Anton Baru"}, t0.Add(10*time.Minute)), syncapi.Applied, "")
	want(t, w.upsert(t, w.a, map[string]any{"id": id, "name": "Anton Lama", "note": "langganan"}, t0.Add(5*time.Minute)), syncapi.Applied, "")
	if name, _, note, _ := w.customerRow(t, w.a, id); name != "Anton Baru" || str(note) != "langganan" {
		t.Fatalf("merged %q %s", name, str(note))
	}

	// A phone another customer has is not stored: kept for the admin, flagged.
	got := w.upsert(t, w.a, map[string]any{"id": other, "name": "Bu Rina", "phone": "081211112222"}, t0)
	want(t, got, syncapi.NeedsReview, "phone_taken")
	if _, phone, _, conflict := w.customerRow(t, w.a, other); phone != nil || str(conflict) != "081211112222" {
		t.Fatalf("conflict: phone %s conflict %s", str(phone), str(conflict))
	}

	// The same id in another business is refused, not merged.
	res := func() syncapi.Result {
		raw, _ := json.Marshal(map[string]any{"id": id, "name": "Penyusup"})
		w.seq++
		m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: w.seq, Type: customersapi.MutationCustomerUpsert, CreatedAt: t0, ActorID: w.b.cashier, Payload: raw}
		r, _, err := w.svc.Push(context.Background(), w.b.dev(), []syncapi.Mutation{m})
		if err != nil {
			t.Fatal(err)
		}
		return r[0]
	}()
	want(t, res, syncapi.Rejected, "customer_id_taken")

	// An unknown actor is refused.
	raw, _ := json.Marshal(map[string]any{"id": uuid.New(), "name": "X"})
	w.seq++
	r, _, err := w.svc.Push(context.Background(), w.a.dev(), []syncapi.Mutation{{ID: uuid.New(), DeviceSeq: w.seq, Type: customersapi.MutationCustomerUpsert, CreatedAt: t0, ActorID: w.b.cashier, Payload: raw}})
	if err != nil {
		t.Fatal(err)
	}
	want(t, r[0], syncapi.Rejected, "unknown_actor")

	// The tablets of the business download both customers; the other business sees none of them.
	page, err := w.svc.Bootstrap(context.Background(), w.a.dev(), "")
	for err == nil && page.NextToken != "" {
		var next syncapi.BootstrapPage
		next, err = w.svc.Bootstrap(context.Background(), w.a.dev(), page.NextToken)
		page.Entities = append(page.Entities, next.Entities...)
		page.NextToken = next.NextToken
	}
	if err != nil {
		t.Fatal(err)
	}
	var seen int
	for _, c := range page.Entities {
		if c.Entity != customersapi.EntityCustomer {
			continue
		}
		var dc customers.DeviceCustomer
		strict(t, c.Data, &dc)
		if dc.ID == id && dc.Name == "Anton Baru" && str(dc.Phone) == "081211112222" {
			seen++
		}
		if dc.ID == other && dc.Phone == nil {
			seen++
		}
	}
	if seen != 2 {
		t.Fatalf("bootstrap customers: %d of 2", seen)
	}
	// As pos_app (the owner role of the test database may bypass row level security).
	page2, err := customers.New(tenant.New(w.d.App)).ListCustomers(context.Background(), w.b.biz, customersapi.CustomerFilter{})
	if err != nil || len(page2.Items) != 0 {
		t.Fatalf("business B sees %d customers (%v)", len(page2.Items), err)
	}
}

// kasbonWorld is the cash world with a customer whose limit is Rp100.000.
type kasbonWorld struct {
	*cashWorld
	customer uuid.UUID
	shift    uuid.UUID
}

func newKasbonWorld(t *testing.T) *kasbonWorld {
	t.Helper()
	k := &kasbonWorld{cashWorld: newCashWorld(t), customer: uuid.New()}
	k.exec(t, k.a.biz, `insert into customers (id, business_id, name, receivable_limit, created_at) values ($1, $2, 'Pak Anton', 100000, now())`, k.customer, k.a.biz)
	k.shift = k.open(t, k.cashier, 100000)
	return k
}

// kasbonSale is the Rp55.500 sale paid with kasbon due in a week.
func (k *kasbonWorld) kasbonSale(customer any, due any) (*sale, uuid.UUID) {
	s := k.a.sale()
	s.order["shift_id"] = k.shift
	if customer != nil {
		s.order["customer_id"] = customer
	}
	pay := uuid.New()
	p := map[string]any{"id": pay, "method_code": "receivable", "amount": 55500, "created_at": s.order["created_at"]}
	if due != nil {
		p["due_date"] = due
	}
	s.payments = []map[string]any{p}
	return s, pay
}

func (k *kasbonWorld) pushSale(t *testing.T, actor uuid.UUID, s *sale, approvals ...syncapi.Approval) syncapi.Result {
	t.Helper()
	k.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: k.seq, Type: "order.complete", CreatedAt: time.Now().Add(-time.Minute), ActorID: actor, Payload: s.raw(), Approvals: approvals}
	res, _, err := k.svc.Push(context.Background(), k.a.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push: %v %v", res, err)
	}
	return res[0]
}

func (k *kasbonWorld) repay(t *testing.T, payload map[string]any) syncapi.Result {
	t.Helper()
	return k.send(t, customersapi.MutationReceivablePayment, k.cashier, uuid.Nil, payload)
}

func (k *kasbonWorld) receivableRow(t *testing.T, id uuid.UUID) (amount, paid int64, status string, overLimit bool, approvedBy *uuid.UUID) {
	t.Helper()
	if err := k.d.Owner.QueryRow(context.Background(), `select amount, paid_amount, status, over_limit, approved_by from receivables where id = $1`, id).
		Scan(&amount, &paid, &status, &overLimit, &approvedBy); err != nil {
		t.Fatal(err)
	}
	return
}

func TestKasbonSaleAndRepayment(t *testing.T) {
	k := newKasbonWorld(t)
	due := time.Now().AddDate(0, 0, 7).Format(time.DateOnly)

	t.Run("refusals write nothing", func(t *testing.T) {
		s, _ := k.kasbonSale(nil, due)
		want(t, k.pushSale(t, k.cashier, s), syncapi.Rejected, "customer_required")
		s, _ = k.kasbonSale(k.customer, nil)
		want(t, k.pushSale(t, k.cashier, s), syncapi.Rejected, "due_date_required")
		s, _ = k.kasbonSale(k.customer, "2001-01-01")
		want(t, k.pushSale(t, k.cashier, s), syncapi.Rejected, "due_date_required")
		s, _ = k.kasbonSale(uuid.New(), due)
		want(t, k.pushSale(t, k.cashier, s), syncapi.Rejected, "unknown_customer")
		if n := k.count(t, k.a.biz, `select count(*) from receivables`); n != 0 {
			t.Fatalf("%d receivables after refusals", n)
		}
	})

	t.Run("a sale with an unknown customer and no kasbon is kept without the link", func(t *testing.T) {
		s := k.a.sale()
		s.order["shift_id"] = k.shift
		s.order["customer_id"] = uuid.New()
		want(t, k.pushSale(t, k.cashier, s), syncapi.NeedsReview, "customer_unknown")
	})

	// Within the limit: the order is paid, the kasbon is open, the order is the customer's.
	s, first := k.kasbonSale(k.customer, due)
	want(t, k.pushSale(t, k.cashier, s), syncapi.Applied, "")
	if amount, paid, status, over, _ := k.receivableRow(t, first); amount != 55500 || paid != 0 || status != "open" || over {
		t.Fatalf("kasbon %d %d %s %v", amount, paid, status, over)
	}
	var orderCustomer uuid.UUID
	var orderStatus string
	if err := k.d.Owner.QueryRow(context.Background(), `select customer_id, status from orders where id = $1`, s.id()).Scan(&orderCustomer, &orderStatus); err != nil ||
		orderCustomer != k.customer || orderStatus != "paid" {
		t.Fatalf("order %s %s %v", orderCustomer, orderStatus, err)
	}
	// Resent in another mutation: still one kasbon.
	want(t, k.pushSale(t, k.cashier, s), syncapi.Applied, "")

	// Over the limit (55.500 owed + 55.500 > 100.000): the cashier may not, without approval it is
	// kept and flagged; with the supervisor's approval it is clean.
	s2, over := k.kasbonSale(k.customer, due)
	want(t, k.pushSale(t, k.cashier, s2), syncapi.NeedsReview, "receivable_over_limit")
	if _, _, _, flagged, by := k.receivableRow(t, over); !flagged || by != nil {
		t.Fatalf("over-limit kasbon flagged=%v approved_by=%v", flagged, by)
	}
	s3, approved := k.kasbonSale(k.customer, due)
	want(t, k.pushSale(t, k.cashier, s3, syncapi.Approval{
		Permission: string(auth.ReceivableOverLimit), ApproverID: k.supervisor, ApprovedAt: time.Now().Add(-time.Minute), TargetID: &approved,
	}), syncapi.Applied, "")
	if _, _, _, flagged, by := k.receivableRow(t, approved); flagged || by == nil || *by != k.supervisor {
		t.Fatalf("approved kasbon flagged=%v approved_by=%v", flagged, by)
	}

	// Repayments: part in cash into the drawer, then the rest by transfer.
	cash := uuid.New()
	want(t, k.repay(t, map[string]any{"customer_id": k.customer, "shift_id": k.shift, "payments": []map[string]any{
		{"id": cash, "receivable_id": first, "method_code": "cash", "amount": 20000, "tendered": 50000, "change_due": 30000},
	}}), syncapi.Applied, "")
	if _, paid, status, _, _ := k.receivableRow(t, first); paid != 20000 || status != "open" {
		t.Fatalf("after part: %d %s", paid, status)
	}
	if n := k.count(t, k.a.biz, `select coalesce(sum(amount), 0)::int from payments where shift_id = $1 and method_code = 'cash' and receivable_id is not null`, k.shift); n != 20000 {
		t.Fatalf("receivable cash in the shift: %d", n)
	}
	// The same repayment in a new mutation writes nothing.
	want(t, k.repay(t, map[string]any{"shift_id": k.shift, "payments": []map[string]any{
		{"id": cash, "receivable_id": first, "method_code": "cash", "amount": 20000, "tendered": 50000, "change_due": 30000},
	}}), syncapi.Applied, "")
	want(t, k.repay(t, map[string]any{"payments": []map[string]any{
		{"id": uuid.New(), "receivable_id": first, "method_code": "transfer", "amount": 35500, "reference": "BCA 1"},
	}}), syncapi.Applied, "")
	if _, paid, status, _, _ := k.receivableRow(t, first); paid != 55500 || status != "paid" {
		t.Fatalf("after full: %d %s", paid, status)
	}
	// Money for a closed kasbon is kept and flagged; more than owed too.
	want(t, k.repay(t, map[string]any{"payments": []map[string]any{
		{"id": uuid.New(), "receivable_id": first, "method_code": "transfer", "amount": 1000},
	}}), syncapi.NeedsReview, "receivable_closed")
	want(t, k.repay(t, map[string]any{"payments": []map[string]any{
		{"id": uuid.New(), "receivable_id": over, "method_code": "transfer", "amount": 60000},
	}}), syncapi.NeedsReview, "repayment_over")
	if _, paid, status, _, _ := k.receivableRow(t, over); paid != 55500 || status != "paid" {
		t.Fatalf("over-paid kasbon: %d %s", paid, status)
	}
	// The same repayment in two mutations pushed at the same moment (outbox rebuilt while an old
	// push is in flight): both answer applied, the money is recorded once, nothing is flagged.
	t.Run("concurrent pushes of one repayment record it once", func(t *testing.T) {
		pay := uuid.New()
		raw, _ := json.Marshal(map[string]any{"payments": []map[string]any{
			{"id": pay, "receivable_id": approved, "method_code": "transfer", "amount": 500},
		}})
		var wg sync.WaitGroup
		res := make([]syncapi.Result, 4)
		for i := range res {
			m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: int64(1000 + i), Type: customersapi.MutationReceivablePayment,
				CreatedAt: time.Now().Add(-time.Minute), ActorID: k.cashier, Payload: raw}
			wg.Add(1)
			go func() {
				defer wg.Done()
				out, _, err := k.svc.Push(context.Background(), k.a.dev(), []syncapi.Mutation{m})
				if err == nil && len(out) == 1 {
					res[i] = out[0]
				}
			}()
		}
		wg.Wait()
		for i, r := range res {
			if r.Outcome != syncapi.Applied {
				t.Errorf("push %d: %s %s", i, r.Outcome, r.Code)
			}
		}
		if n := k.count(t, k.a.biz, `select count(*) from payments where id = $1`, pay); n != 1 {
			t.Fatalf("%d payment rows", n)
		}
		if _, paid, _, _, _ := k.receivableRow(t, approved); paid != 500 {
			t.Fatalf("paid %d after concurrent pushes, want 500", paid)
		}
	})

	// Refusals.
	want(t, k.repay(t, map[string]any{"payments": []map[string]any{
		{"id": uuid.New(), "receivable_id": uuid.New(), "method_code": "cash", "amount": 1000, "tendered": 1000, "change_due": 0},
	}}), syncapi.Rejected, "unknown_receivable")
	want(t, k.repay(t, map[string]any{"payments": []map[string]any{
		{"id": uuid.New(), "receivable_id": approved, "method_code": "receivable", "amount": 1000},
	}}), syncapi.Rejected, "unsupported_payment")
	want(t, k.repay(t, map[string]any{"payments": []map[string]any{}}), syncapi.Rejected, "invalid_payload")

	// The kasbon report has real figures: 3 x 55.500 made, 55.500 + 55.500 + 500 paid (the extra
	// 4.500 is not counted in paid), 55.000 outstanding and not yet due.
	svc := reports.New(tenant.New(k.d.App), platformcore.Business{})
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(jkt)
	rep, err := svc.Receivables(context.Background(), k.a.biz, reportsapi.SalesQuery{From: today.AddDate(0, 0, -1).Format(time.DateOnly), To: today.Format(time.DateOnly)})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Customers) != 1 || rep.Totals.Total != 166500 || rep.Totals.Paid != 111500 || rep.Totals.Outstanding != 55000 || rep.Totals.Overdue != 0 {
		t.Fatalf("receivable report %+v", rep.Totals)
	}

	// Tablets: the open kasbon is served, the paid ones arrive as archive.
	registerSyncEntities(k.svc)
	pg, err := k.svc.Pull(context.Background(), k.a.dev(), 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	last := map[uuid.UUID]syncapi.Change{}
	for _, c := range pg.Changes {
		if c.Entity == customersapi.EntityReceivable {
			last[c.EntityID] = c
		}
	}
	if last[first].Op != "archive" || last[over].Op != "archive" || last[approved].Op != "upsert" {
		t.Fatalf("receivable changes: first %s over %s approved %s", last[first].Op, last[over].Op, last[approved].Op)
	}
	var dr customers.DeviceReceivable
	strict(t, last[approved].Data, &dr)
	if dr.Outstanding != 55000 || dr.CustomerID != k.customer || dr.DueDate != due || dr.OrderNumber == "" {
		t.Fatalf("device receivable %+v", dr)
	}

	t.Run("receivable rows are never deleted and their facts never change", func(t *testing.T) {
		ctx := context.Background()
		for _, q := range []string{
			`delete from receivables where id = $1`,
			`update receivables set amount = amount + 1 where id = $1`,
			`update receivables set paid_amount = 0 where id = $1`,
			`update receivables set status = 'open' where id = $1`,
		} {
			tx, err := k.d.Owner.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", k.a.biz.String()); err != nil {
				t.Fatal(err)
			}
			tag, err := tx.Exec(ctx, q, first)
			tx.Rollback(ctx) //nolint:errcheck
			if err == nil {
				t.Errorf("%s: allowed (%d rows)", q, tag.RowsAffected())
			}
		}
	})
}

func TestCustomerAdmin(t *testing.T) {
	k := newKasbonWorld(t)
	ctx := context.Background()
	svc := customers.New(tenant.New(k.d.App))
	owner := customersapi.Actor{MembershipID: k.owner, Perms: auth.Effective(auth.RoleOwner, nil, nil), Scope: auth.ScopeAll()}
	cashier := customersapi.Actor{MembershipID: k.cashier, Perms: auth.Effective(auth.RoleCashier, nil, nil), Scope: auth.ScopeAll()}
	code := func(err error) string {
		var ae *apperr.Error
		if errors.As(err, &ae) {
			return ae.Code()
		}
		return ""
	}

	phone := "0813-5555-6666"
	limit := int64(50000)
	c, err := svc.CreateCustomer(ctx, k.a.biz, customersapi.CustomerInput{Name: "Bu Sri", Phone: &phone, ReceivableLimit: &limit}, owner)
	if err != nil || c.Phone == nil || *c.Phone != "081355556666" || c.ReceivableLimit == nil || *c.ReceivableLimit != 50000 {
		t.Fatalf("create %+v %v", c, err)
	}
	if _, err := svc.CreateCustomer(ctx, k.a.biz, customersapi.CustomerInput{Name: "Lain", Phone: &phone}, owner); code(err) != "customer_phone_taken" {
		t.Fatalf("phone taken: %v", err)
	}
	if _, err := svc.CreateCustomer(ctx, k.a.biz, customersapi.CustomerInput{Name: "Lain", ReceivableLimit: &limit}, cashier); code(err) != "receivable_limit_forbidden" {
		t.Fatalf("cashier sets a limit: %v", err)
	}
	for _, q := range []string{"sri", "5555", "+62813"} {
		page, err := svc.ListCustomers(ctx, k.a.biz, customersapi.CustomerFilter{Query: q})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != c.ID {
			t.Fatalf("search %q: %+v %v", q, page.Items, err)
		}
	}
	// Paging: two customers, one per page.
	p1, err := svc.ListCustomers(ctx, k.a.biz, customersapi.CustomerFilter{Limit: 1})
	if err != nil || len(p1.Items) != 1 || p1.NextCursor == "" {
		t.Fatalf("page 1 %+v %v", p1, err)
	}
	p2, err := svc.ListCustomers(ctx, k.a.biz, customersapi.CustomerFilter{Limit: 1, Cursor: p1.NextCursor})
	if err != nil || len(p2.Items) != 1 || p2.Items[0].ID == p1.Items[0].ID || p2.NextCursor != "" {
		t.Fatalf("page 2 %+v %v", p2, err)
	}
	// Another business never sees it.
	if _, err := svc.GetCustomer(ctx, k.b.biz, c.ID, owner); code(err) != "customer_not_found" {
		t.Fatalf("other business: %v", err)
	}
	empty := ""
	c, err = svc.UpdateCustomer(ctx, k.a.biz, c.ID, customersapi.CustomerPatch{Phone: &empty, ClearLimit: true}, owner)
	if err != nil || c.Phone != nil || c.ReceivableLimit != nil {
		t.Fatalf("clear %+v %v", c, err)
	}

	// Kasbon from the till, then repaid and written off in the admin.
	due := time.Now().AddDate(0, 0, -3).Format(time.DateOnly) // already overdue
	s, rid := k.kasbonSale(k.customer, due)
	s.order["created_at"] = time.Now().AddDate(0, 0, -4).UTC().Format(time.RFC3339Nano)
	want(t, k.pushSale(t, k.cashier, s), syncapi.Applied, "")

	page, err := svc.ListReceivables(ctx, k.a.biz, customersapi.ReceivableFilter{Overdue: true}, owner)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != rid || page.Items[0].DaysOverdue < 2 || page.Items[0].Outstanding != 55500 {
		t.Fatalf("overdue %+v %v", page.Items, err)
	}
	if _, err := svc.Repay(ctx, k.a.biz, rid, customersapi.RepaymentInput{MethodCode: "transfer", Amount: 60000}, owner); code(err) != "repayment_exceeds_outstanding" {
		t.Fatalf("over: %v", err)
	}
	if _, err := svc.Repay(ctx, k.a.biz, rid, customersapi.RepaymentInput{MethodCode: "receivable", Amount: 1000}, owner); code(err) != "unsupported_payment" {
		t.Fatalf("kasbon by kasbon: %v", err)
	}
	pid := uuid.New()
	r, err := svc.Repay(ctx, k.a.biz, rid, customersapi.RepaymentInput{ID: &pid, MethodCode: "cash", Amount: 5500}, owner)
	if err != nil || r.Paid != 5500 || r.Outstanding != 50000 || len(r.Payments) != 1 || r.Payments[0].ShiftID != nil {
		t.Fatalf("repay %+v %v", r, err)
	}
	if r, err = svc.Repay(ctx, k.a.biz, rid, customersapi.RepaymentInput{ID: &pid, MethodCode: "cash", Amount: 5500}, owner); err != nil || r.Paid != 5500 {
		t.Fatalf("repeat repay %+v %v", r, err)
	}
	if _, err := svc.WriteOff(ctx, k.a.biz, rid, "pindah kota", cashier); code(err) != "forbidden" {
		t.Fatalf("cashier writes off: %v", err)
	}
	if _, err := svc.WriteOff(ctx, k.a.biz, rid, " ", owner); code(err) != "validation_failed" {
		t.Fatalf("no reason: %v", err)
	}
	r, err = svc.WriteOff(ctx, k.a.biz, rid, "pindah kota", owner)
	if err != nil || r.Status != "written_off" || r.WrittenOffAmount == nil || *r.WrittenOffAmount != 50000 || r.Outstanding != 0 {
		t.Fatalf("write off %+v %v", r, err)
	}
	if _, err := svc.WriteOff(ctx, k.a.biz, rid, "lagi", owner); code(err) != "receivable_closed" {
		t.Fatalf("twice: %v", err)
	}
	if _, err := svc.Repay(ctx, k.a.biz, rid, customersapi.RepaymentInput{MethodCode: "transfer", Amount: 1000}, owner); code(err) != "receivable_closed" {
		t.Fatalf("repay closed: %v", err)
	}
	// Money for a written-off kasbon that arrives from a tablet is kept and flagged, but the kasbon
	// keeps its figures: paid + written off never exceeds the kasbon.
	want(t, k.repay(t, map[string]any{"payments": []map[string]any{
		{"id": uuid.New(), "receivable_id": rid, "method_code": "transfer", "amount": 10000},
	}}), syncapi.NeedsReview, "receivable_closed")
	if r, err = svc.GetReceivable(ctx, k.a.biz, rid, owner); err != nil || r.Paid != 5500 || r.Status != "written_off" ||
		r.WrittenOffAmount == nil || *r.WrittenOffAmount != 50000 || len(r.Payments) != 2 {
		t.Fatalf("written-off kasbon after a late repayment %+v %v", r, err)
	}
	d, err := svc.GetCustomer(ctx, k.a.biz, k.customer, owner)
	if err != nil || len(d.Receivables) != 1 || len(d.Orders) != 1 || d.Outstanding != 0 {
		t.Fatalf("detail %+v %v", d, err)
	}
	if n := k.count(t, k.a.biz, `select count(*) from audit_log where action in ('receivable.repaid', 'receivable.written_off', 'customer.created')`); n != 3 {
		t.Fatalf("audit entries %d", n)
	}

	// Archive: off the tablets, still there.
	if c, err = svc.ArchiveCustomer(ctx, k.a.biz, c.ID, owner); err != nil || c.ArchivedAt == nil {
		t.Fatalf("archive %+v %v", c, err)
	}
	if page, err := svc.ListCustomers(ctx, k.a.biz, customersapi.CustomerFilter{Query: "sri"}); err != nil || len(page.Items) != 0 {
		t.Fatalf("archived listed %+v %v", page, err)
	}
}

// Review findings on kasbon in order.complete: an archived customer, a kasbon above the order total,
// and two sales racing for the same limit headroom.
func TestKasbonRefusalsAndLimitRace(t *testing.T) {
	k := newKasbonWorld(t)
	due := time.Now().AddDate(0, 0, 7).Format(time.DateOnly)

	// More kasbon than the sale (Rp55.500): refused, nothing stored.
	s, _ := k.kasbonSale(k.customer, due)
	s.payments[0]["amount"] = 60000
	s.order["paid_total"] = 60000
	want(t, k.pushSale(t, k.cashier, s), syncapi.Rejected, "receivable_over_total")

	// An archived customer cannot take kasbon; a sale without kasbon still links to them.
	archived := uuid.New()
	k.exec(t, k.a.biz, `insert into customers (id, business_id, name, created_at, archived_at) values ($1, $2, 'Lama', now(), now())`, archived, k.a.biz)
	s, _ = k.kasbonSale(archived, due)
	want(t, k.pushSale(t, k.cashier, s), syncapi.Rejected, "customer_archived")
	if n := k.count(t, k.a.biz, `select count(*) from receivables`); n != 0 {
		t.Fatalf("%d receivables after refusals", n)
	}

	// Two Rp55.500 kasbon at once against a Rp100.000 limit: the customer row is locked while the
	// limit is checked, so exactly one of them is over the limit, whatever the timing.
	var wg sync.WaitGroup
	res := make([]syncapi.Result, 2)
	for i := range res {
		s, _ := k.kasbonSale(k.customer, due)
		m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: int64(2000 + i), Type: "order.complete", CreatedAt: time.Now().Add(-time.Minute), ActorID: k.cashier, Payload: s.raw()}
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, _, err := k.svc.Push(context.Background(), k.a.dev(), []syncapi.Mutation{m})
			if err == nil && len(out) == 1 {
				res[i] = out[0]
			}
		}()
	}
	wg.Wait()
	if n := k.count(t, k.a.biz, `select count(*) from receivables`); n != 2 {
		t.Fatalf("%d receivables, want 2 (%v)", n, res)
	}
	if n := k.count(t, k.a.biz, `select count(*) from receivables where over_limit`); n != 1 {
		t.Fatalf("%d receivables over the limit, want exactly 1 (%v)", n, res)
	}
}

// bootstrapAll downloads every bootstrap page of the device.
func bootstrapAll(t *testing.T, svc interface {
	Bootstrap(context.Context, syncapi.Device, string) (syncapi.BootstrapPage, error)
}, d syncapi.Device) []syncapi.Change {
	t.Helper()
	page, err := svc.Bootstrap(context.Background(), d, "")
	out := page.Entities
	for err == nil && page.NextToken != "" {
		page, err = svc.Bootstrap(context.Background(), d, page.NextToken)
		out = append(out, page.Entities...)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Above the cap (api.MaxDeviceCustomers, 3 here) a tablet keeps every customer with an open kasbon,
// then the most recently active, up to the cap; the rest are not sent.
func TestDeviceCustomerCap(t *testing.T) {
	k := newKasbonWorld(t)
	k.svc.RegisterEntity(customersapi.EntityCustomer, customers.CustomerReaderWithCap(3))
	k.svc.RegisterEntity(customersapi.EntityReceivable, customers.ReceivableReader())
	k.svc.SetBootstrapPageSize(2) // the cap holds across pages

	// Pak Anton owes a kasbon from a sale 10 days ago and has not changed since: the oldest activity.
	due := time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
	s, _ := k.kasbonSale(k.customer, due)
	old := time.Now().AddDate(0, 0, -10).UTC().Format(time.RFC3339Nano)
	s.order["created_at"], s.order["closed_at"] = old, old
	want(t, k.pushSale(t, k.cashier, s), syncapi.Applied, "")
	k.exec(t, k.a.biz, `update customers set updated_at = now() - interval '10 days' where id = $1`, k.customer)

	// Five more customers, one hour apart; the newest two fit next to Pak Anton.
	ids := make([]uuid.UUID, 5)
	for i := range ids {
		ids[i] = uuid.New()
		k.exec(t, k.a.biz, `insert into customers (id, business_id, name, created_at, updated_at) values ($1, $2, $3, now(), now() - make_interval(hours => $4))`,
			ids[i], k.a.biz, fmt.Sprintf("Pelanggan %d", i), 5-i)
	}
	kept := map[uuid.UUID]bool{}
	for _, c := range bootstrapAll(t, k.svc, k.a.dev()) {
		if c.Entity == customersapi.EntityCustomer {
			kept[c.EntityID] = true
		}
	}
	if len(kept) != 3 || !kept[k.customer] || !kept[ids[4]] || !kept[ids[3]] {
		t.Fatalf("device customers %v, want Pak Anton, %s and %s", kept, ids[4], ids[3])
	}

	// Pull: a change of a customer outside the cap arrives as archive; the customer of a new kasbon
	// is always sent with it.
	cur, err := k.svc.Pull(context.Background(), k.a.dev(), 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	k.exec(t, k.a.biz, `insert into change_log (business_id, entity, entity_id, op) values ($1, 'customer', $2, 'upsert')`, k.a.biz, ids[0])
	pg, err := k.svc.Pull(context.Background(), k.a.dev(), cur.Cursor, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.Changes) != 1 || pg.Changes[0].EntityID != ids[0] || pg.Changes[0].Op != "archive" {
		t.Fatalf("pull of a customer outside the cap %+v", pg.Changes)
	}
	s2, _ := k.kasbonSale(ids[1], due)
	want(t, k.pushSale(t, k.cashier, s2), syncapi.Applied, "")
	pg, err = k.svc.Pull(context.Background(), k.a.dev(), pg.Cursor, 500)
	if err != nil {
		t.Fatal(err)
	}
	var sent bool
	for _, c := range pg.Changes {
		if c.Entity == customersapi.EntityCustomer && c.EntityID == ids[1] && c.Op == "upsert" {
			sent = true
		}
	}
	if !sent {
		t.Fatalf("customer of a new kasbon not sent: %+v", pg.Changes)
	}
}

// The shift detail reports kasbon repayments apart from the payments of sales, and each side
// reconciles with the cash breakdown: cash of payments = cash_sales, cash of repayments =
// receivable_cash (docs/specs/cash.md "Baca shift untuk pemilik").
func TestShiftDetailSeparatesKasbonRepayments(t *testing.T) {
	k := newKasbonWorld(t)
	due := time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
	s, rid := k.kasbonSale(k.customer, due)
	want(t, k.pushSale(t, k.cashier, s), syncapi.Applied, "")
	cashSale := k.a.sale()
	cashSale.order["shift_id"] = k.shift
	cashSale.payments[0]["shift_id"] = k.shift
	want(t, k.pushSale(t, k.cashier, cashSale), syncapi.Applied, "")
	want(t, k.repay(t, map[string]any{"customer_id": k.customer, "shift_id": k.shift, "payments": []map[string]any{
		{"id": uuid.New(), "receivable_id": rid, "method_code": "cash", "amount": 20000, "tendered": 20000, "change_due": 0},
	}}), syncapi.Applied, "")

	d, err := reports.New(tenant.New(k.d.App), platformcore.Business{}).GetShift(context.Background(), k.a.biz, k.shift)
	if err != nil {
		t.Fatal(err)
	}
	byMethod := func(ms []reportsapi.MethodTotal) map[string]int64 {
		out := map[string]int64{}
		for _, m := range ms {
			out[m.Method] = m.Amount
		}
		return out
	}
	pays, reps := byMethod(d.Payments), byMethod(d.ReceivableRepayments)
	if pays["cash"] != 55500 || pays["receivable"] != 55500 || len(pays) != 2 {
		t.Fatalf("payments of sales %v", pays)
	}
	if reps["cash"] != 20000 || len(reps) != 1 {
		t.Fatalf("kasbon repayments %v", reps)
	}
	if pays["cash"] != d.Breakdown.CashSales || reps["cash"] != d.Breakdown.ReceivableCash {
		t.Fatalf("does not reconcile: payments %v repayments %v breakdown %+v", pays, reps, d.Breakdown)
	}
	if d.ExpectedCash == nil || *d.ExpectedCash != 100000+55500+20000 {
		t.Fatalf("expected cash %v", d.ExpectedCash)
	}
}
