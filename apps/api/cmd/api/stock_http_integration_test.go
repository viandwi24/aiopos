//go:build integration

package main

// The stock admin over HTTP (CORE-28, CORE-29): permissions, shapes and the opname round trip.

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestStockAdminOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081377777777", "rahasia-owner"), "owner")
	cashier := w.newBrowser(t)
	w.member(t, w.biz, cashier.signUp("081388888888", "rahasia-kasir"), "cashier")
	outlet := w.outlet(t, w.biz)
	var variant uuid.UUID
	if err := w.d.Owner.QueryRow(ctx, `select v.id from product_variants v join products p on p.id = v.product_id
		where v.business_id = $1 and p.track_stock and v.archived_at is null and p.archived_at is null limit 1`, w.biz).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	call := func(b *browser, method, path, body string) (int, map[string]any) {
		t.Helper()
		r, o := b.send(method, path, body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString())
		return r.StatusCode, o
	}
	levelOf := func(path string) map[string]any {
		t.Helper()
		st, o := call(owner, "GET", path, "")
		if st != 200 {
			t.Fatalf("%s: %d %v", path, st, o)
		}
		for _, it := range o["items"].([]any) {
			l := it.(map[string]any)
			if l["variant_id"] == variant.String() && l["outlet_id"] == outlet.String() {
				return l
			}
		}
		return nil
	}

	// A cashier has neither stock.adjust nor report.view.
	if st, o := call(cashier, "GET", "/v1/stock/levels", ""); st != 403 {
		t.Fatalf("cashier levels: %d %v", st, o)
	}
	if st, o := call(cashier, "POST", "/v1/stock/adjustments", fmt.Sprintf(`{"id":"%s","outlet_id":"%s","variant_id":"%s","qty_delta":"4","reason":"received"}`,
		uuid.New(), outlet, variant)); st != 403 {
		t.Fatalf("cashier adjust: %d %v", st, o)
	}

	before := "0"
	if l := levelOf("/v1/stock/levels?variant_id=" + variant.String()); l != nil {
		before = l["on_hand"].(string)
	}
	st, o := call(owner, "POST", "/v1/stock/adjustments", fmt.Sprintf(`{"id":"%s","outlet_id":"%s","variant_id":"%s","qty_delta":"4","reason":"received","note":"Kiriman"}`,
		uuid.New(), outlet, variant))
	if st != 201 || o["reason"] != "adjustment_in" || o["adjust_reason"] != "received" || o["qty_delta"] != "4" {
		t.Fatalf("adjust: %d %v", st, o)
	}
	if st, o := call(owner, "POST", "/v1/stock/adjustments", fmt.Sprintf(`{"id":"%s","outlet_id":"%s","variant_id":"%s","qty_delta":"1.2345","reason":"received"}`,
		uuid.New(), outlet, variant)); st != 422 || o["code"] != "validation_failed" {
		t.Fatalf("four decimals: %d %v", st, o)
	}
	l := levelOf("/v1/stock/levels?variant_id=" + variant.String())
	if l == nil || l["on_hand"] == before {
		t.Fatalf("level after adjustment %v (before %s)", l, before)
	}
	onHand := l["on_hand"].(string)

	if st, o := call(owner, "PUT", "/v1/stock/variants/"+variant.String()+"/min-stock", `{"min_stock":"100000"}`); st != 200 || o["min_stock"] != "100000" {
		t.Fatalf("min stock: %d %v", st, o)
	}
	if l := levelOf("/v1/stock/levels?alerts_only=true&outlet_id=" + outlet.String()); l == nil || l["low"] != true {
		t.Fatalf("not listed as low: %v", l)
	}
	st, o = call(owner, "GET", "/v1/stock/movements?reason=adjustment_in&variant_id="+variant.String(), "")
	if st != 200 || len(o["items"].([]any)) != 1 || o["next_cursor"] != nil {
		t.Fatalf("movements: %d %v", st, o)
	}

	// Opname: the difference to what the ledger said at the start is booked.
	// The generated seed leaves a draft count in the outlet; a real outlet has at most one.
	w.execIn(t, w.biz, `update stock_counts set status = 'cancelled' where business_id = $1 and status = 'draft'`, w.biz)
	count := uuid.New()
	if st, o := call(owner, "POST", "/v1/stock/counts", fmt.Sprintf(`{"id":"%s","outlet_id":"%s"}`, count, outlet)); st != 201 || o["status"] != "draft" {
		t.Fatalf("start count: %d %v", st, o)
	}
	if st, o := call(owner, "POST", "/v1/stock/counts", fmt.Sprintf(`{"id":"%s","outlet_id":"%s"}`, uuid.New(), outlet)); st != 409 || o["code"] != "count_in_progress" {
		t.Fatalf("second count: %d %v", st, o)
	}
	st, o = call(owner, "PUT", "/v1/stock/counts/"+count.String()+"/lines", fmt.Sprintf(`{"lines":[{"variant_id":"%s","counted_qty":"1000.5"}]}`, variant))
	if st != 200 || len(o["lines"].([]any)) != 1 || o["lines"].([]any)[0].(map[string]any)["counted_qty"] != "1000.5" {
		t.Fatalf("count lines: %d %v", st, o)
	}
	// The balance moves by the difference (counted minus the ledger at the start).
	diff, _ := new(big.Rat).SetString(o["lines"].([]any)[0].(map[string]any)["difference"].(string))
	expect, _ := new(big.Rat).SetString(onHand)
	expect.Add(expect, diff)
	if st, o := call(owner, "POST", "/v1/stock/counts/"+count.String()+"/finish", ""); st != 200 || o["status"] != "completed" {
		t.Fatalf("finish: %d %v", st, o)
	}
	if l := levelOf("/v1/stock/levels?variant_id=" + variant.String()); l == nil || l["on_hand"] != strings.TrimSuffix(strings.TrimRight(expect.FloatString(3), "0"), ".") {
		t.Fatalf("level after opname %v", l)
	}
	if st, o := call(owner, "POST", "/v1/stock/counts/"+count.String()+"/cancel", ""); st != 409 || o["code"] != "count_closed" {
		t.Fatalf("cancel a finished count: %d %v", st, o)
	}
	st, o = call(owner, "GET", "/v1/stock/counts?status=completed", "")
	if st != 200 || len(o["items"].([]any)) != 1 {
		t.Fatalf("counts: %d %v", st, o)
	}
	if st, o := call(owner, "GET", "/v1/stock/counts/"+uuid.NewString(), ""); st != 404 {
		t.Fatalf("unknown count: %d %v", st, o)
	}
}
