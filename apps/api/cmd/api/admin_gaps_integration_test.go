//go:build integration

package main

// Gaps closed for the admin web, below HTTP: the atomic phone move between customers (CORE-30),
// the transactions of one customer (GET /orders?customer_id=), and the stock levels' category and
// the movement search (CORE-28).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/customers"
	customersapi "pos/api/internal/core/customers/api"
	platformcore "pos/api/internal/core/platform"
	reports "pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func codeOf(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code()
	}
	return ""
}

func TestPhoneMovesBetweenCustomersInOneTransaction(t *testing.T) {
	k := newKasbonWorld(t)
	ctx := context.Background()
	svc := customers.New(tenant.New(k.d.App))
	owner := customersapi.Actor{MembershipID: k.owner, Perms: auth.Effective(auth.RoleOwner, nil, nil), Scope: auth.ScopeAll()}

	phone := "0813 1111 2222"
	holder, err := svc.CreateCustomer(ctx, k.a.biz, customersapi.CustomerInput{Name: "Bu Sri lama", Phone: &phone}, owner)
	if err != nil {
		t.Fatal(err)
	}
	taker, err := svc.CreateCustomer(ctx, k.a.biz, customersapi.CustomerInput{Name: "Bu Sri"}, owner)
	if err != nil {
		t.Fatal(err)
	}
	// The tablet sent the number for the new card: it waits in phone_conflict.
	k.exec(t, k.a.biz, `update customers set phone_conflict = '081311112222' where business_id = $1 and id = $2`, k.a.biz, taker.ID)
	changesBefore := k.count(t, k.a.biz, `select count(*) from change_log where business_id = $1 and entity = 'customer'`, k.a.biz)

	if _, err := svc.TakePhone(ctx, k.a.biz, taker.ID, taker.ID, owner); codeOf(err) != "validation_failed" {
		t.Fatalf("from itself: %v", err)
	}
	if _, err := svc.TakePhone(ctx, k.b.biz, taker.ID, holder.ID, owner); codeOf(err) != "customer_not_found" {
		t.Fatalf("another business: %v", err)
	}
	got, err := svc.TakePhone(ctx, k.a.biz, taker.ID, holder.ID, owner)
	if err != nil || got.Phone == nil || *got.Phone != "081311112222" || got.PhoneConflict != nil {
		t.Fatalf("take %+v %v", got, err)
	}
	old, err := svc.GetCustomer(ctx, k.a.biz, holder.ID, owner)
	if err != nil || old.Phone != nil {
		t.Fatalf("holder keeps the number: %+v %v", old.Customer, err)
	}
	if n := k.count(t, k.a.biz, `select count(*) from change_log where business_id = $1 and entity = 'customer'`, k.a.biz); n != changesBefore+2 {
		t.Fatalf("change_log %d, want %d (both cards reach the tablets)", n, changesBefore+2)
	}
	if n := k.count(t, k.a.biz, `select count(*) from audit_log where business_id = $1 and action in ('customer.phone_taken', 'customer.phone_given')
		and data::text not like '%0813%'`, k.a.biz); n != 2 {
		t.Fatalf("%d audit entries without the number, want 2", n)
	}
	// Again: the source has no number any more.
	if _, err := svc.TakePhone(ctx, k.a.biz, taker.ID, holder.ID, owner); codeOf(err) != "customer_phone_missing" {
		t.Fatalf("second take: %v", err)
	}
	// The target waits for another number than the source holds: refused, nothing moves.
	other := "0819 9999 0000"
	third, err := svc.CreateCustomer(ctx, k.a.biz, customersapi.CustomerInput{Name: "Pak Joko", Phone: &other}, owner)
	if err != nil {
		t.Fatal(err)
	}
	k.exec(t, k.a.biz, `update customers set phone_conflict = '081200000000' where business_id = $1 and id = $2`, k.a.biz, holder.ID)
	if _, err := svc.TakePhone(ctx, k.a.biz, holder.ID, third.ID, owner); codeOf(err) != "customer_phone_conflict_changed" {
		t.Fatalf("changed conflict: %v", err)
	}
	if c, _ := svc.GetCustomer(ctx, k.a.biz, third.ID, owner); c.Phone == nil {
		t.Fatal("a refused move cleared the source")
	}
}

func TestOrdersOfOneCustomer(t *testing.T) {
	k := newKasbonWorld(t)
	ctx := context.Background()
	s, _ := k.kasbonSale(k.customer, time.Now().AddDate(0, 0, 7).Format(time.DateOnly))
	want(t, k.pushSale(t, k.cashier, s), syncapi.Applied, "")
	plain := k.a.sale()
	plain.order["shift_id"] = k.shift
	want(t, k.push(t, k.a, k.a.cashier, plain), syncapi.Applied, "")

	svc := reports.New(tenant.New(k.d.App), platformcore.Business{})
	page, err := svc.ListOrders(ctx, k.a.biz, reportsapi.OrderQuery{CustomerID: &k.customer})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != s.id() {
		t.Fatalf("customer orders %+v %v", page.Items, err)
	}
	stranger := uuid.New()
	if page, err = svc.ListOrders(ctx, k.a.biz, reportsapi.OrderQuery{CustomerID: &stranger}); err != nil || len(page.Items) != 0 {
		t.Fatalf("unknown customer %+v %v", page.Items, err)
	}
	if page, err = svc.ListOrders(ctx, k.b.biz, reportsapi.OrderQuery{CustomerID: &k.customer}); err != nil || len(page.Items) != 0 {
		t.Fatalf("other business %+v %v", page.Items, err)
	}
}

func TestStockLevelsCategoryAndMovementSearch(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	cat := uuid.New()
	w.exec(t, w.a.biz, `insert into categories (id, business_id, name) values ($1, $2, 'Minuman')`, cat, w.a.biz)
	w.exec(t, w.a.biz, `update products set category_id = $1 where business_id = $2`, cat, w.a.biz)
	for _, v := range []uuid.UUID{w.a.coffee, w.a.tea} {
		in := stockapi.Adjustment{ID: uuid.New(), OutletID: w.a.outlet, VariantID: v, QtyDelta: "3", Reason: stockapi.AdjustReceived}
		if _, err := w.svc.Adjust(ctx, w.a.biz, in, ownerActor(w.owner)); err != nil {
			t.Fatal(err)
		}
	}
	levels, _, err := w.svc.Levels(ctx, w.a.biz, stockapi.LevelQuery{Outlets: []uuid.UUID{w.a.outlet}, CategoryID: &cat})
	if err != nil || len(levels) != 2 || levels[0].CategoryID == nil || *levels[0].CategoryID != cat {
		t.Fatalf("by category %+v %v", levels, err)
	}
	none := uuid.New()
	if levels, _, err = w.svc.Levels(ctx, w.a.biz, stockapi.LevelQuery{CategoryID: &none}); err != nil || len(levels) != 0 {
		t.Fatalf("other category %+v %v", levels, err)
	}
	moves, _, err := w.svc.Movements(ctx, w.a.biz, stockapi.MovementQuery{Search: "s" + w.a.coffee.String()[:8]})
	if err != nil || len(moves) != 1 || moves[0].VariantID != w.a.coffee {
		t.Fatalf("search by SKU %+v %v", moves, err)
	}
	if moves, _, err = w.svc.Movements(ctx, w.a.biz, stockapi.MovementQuery{Search: "kopi"}); err != nil || len(moves) != 2 {
		t.Fatalf("search by name %+v %v", moves, err)
	}
	if moves, _, err = w.svc.Movements(ctx, w.a.biz, stockapi.MovementQuery{Search: "teh hijau"}); err != nil || len(moves) != 0 {
		t.Fatalf("no match %+v %v", moves, err)
	}
}
