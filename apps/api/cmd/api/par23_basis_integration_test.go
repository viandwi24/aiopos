//go:build integration

package main

// PAR-23: the cash basis of the sales summary and the owner summary.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	platformcore "pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

func TestSalesSummaryCashBasis(t *testing.T) {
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

	svc := reports.New(tenant.New(k.d.App), platformcore.Business{})
	ctx := context.Background()
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(jkt).Format(time.DateOnly)
	q := reportsapi.SalesQuery{From: today, To: today}

	acc, err := svc.SalesSummary(ctx, k.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	if acc.Basis != reportsapi.BasisAccrual || acc.KasbonSold != 0 || acc.KasbonCollected != 0 || acc.TotalSales != 111000 {
		t.Fatalf("accrual %+v", acc)
	}
	q.Basis = reportsapi.BasisCash
	cash, err := svc.SalesSummary(ctx, k.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	if cash.Basis != reportsapi.BasisCash || cash.KasbonSold != 55500 || cash.KasbonCollected != 20000 {
		t.Fatalf("cash %+v", cash)
	}
	if cash.TotalSales != acc.TotalSales-55500+20000 || cash.NetSales != acc.NetSales-55500+20000 {
		t.Fatalf("cash totals %d/%d from accrual %d/%d", cash.TotalSales, cash.NetSales, acc.TotalSales, acc.NetSales)
	}
	var sum int64
	for _, d := range cash.Series {
		sum += d.NetSales
	}
	if sum != cash.NetSales {
		t.Fatalf("series %d != net sales %d", sum, cash.NetSales)
	}
	if cash.OrderCount != acc.OrderCount {
		t.Fatalf("basis changed the order count")
	}
	owner, err := svc.OwnerSummary(ctx, k.a.biz, reportsapi.OwnerQuery{Basis: reportsapi.BasisCash})
	if err != nil {
		t.Fatal(err)
	}
	if owner.Basis != reportsapi.BasisCash || owner.Today.NetSales != cash.NetSales {
		t.Fatalf("owner cash net %d vs %d", owner.Today.NetSales, cash.NetSales)
	}
	q.Basis = "weird"
	if _, err := svc.SalesSummary(ctx, k.a.biz, q); err == nil {
		t.Fatal("unknown basis accepted")
	}
}
