//go:build integration

package main

// CORE-18 / US-065: the owner manages the payment methods of the business, and the tablet receives
// the enabled ones through sync (entity payment_method); a disabled one arrives as archive. Real
// Postgres, the admin API and the device API as main.go wires them.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/payments"
	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

func TestPaymentMethodsManagedByTheOwnerReachTheTablet(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081311111111", "rahasia-owner"), "owner")
	manager := w.newBrowser(t)
	w.member(t, w.biz, manager.signUp("081322222222", "rahasia-manager"), "manager")
	tablet := w.newBrowser(t)

	call := func(b *browser, method, path, body string) (int, map[string]any) {
		t.Helper()
		r, o := b.send(method, path, body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString())
		return r.StatusCode, o
	}
	codes := func(o map[string]any) (out []string) {
		for _, it := range o["items"].([]any) {
			out = append(out, it.(map[string]any)["code"].(string))
		}
		return out
	}
	idOf := func(code string) (id uuid.UUID) {
		t.Helper()
		if err := w.d.Owner.QueryRow(ctx, `select id from payment_methods where business_id = $1 and code = $2`, w.biz, code).Scan(&id); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		return id
	}
	pull := func(cursor int64) (map[string]map[string]any, int64) {
		t.Helper()
		r, o := tablet.send("GET", fmt.Sprintf("/v1/sync/pull?cursor=%d", cursor), "", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", w.biz.String())
		tablet.want(r, o, 200, "")
		got := map[string]map[string]any{}
		for _, c := range o["changes"].([]any) {
			ch := c.(map[string]any)
			if ch["entity"] == "payment_method" {
				got[ch["entity_id"].(string)] = ch
			}
		}
		return got, int64(o["cursor"].(float64))
	}
	var base int64
	if err := w.d.Owner.QueryRow(ctx, `select coalesce(max(seq), 0) from change_log where business_id = $1`, w.biz).Scan(&base); err != nil {
		t.Fatal(err)
	}

	// Every business starts with cash, card and transfer (0013), in that order.
	st, o := call(owner, "GET", "/v1/payment-methods", "")
	if st != 200 {
		t.Fatalf("list: %d %v", st, o)
	}
	var start []string // the generated seed may add a method of its own; the defaults keep their order
	for _, c := range codes(o) {
		if c == "cash" || c == "card" || c == "transfer" {
			start = append(start, c)
		}
	}
	if fmt.Sprint(start) != "[cash card transfer]" {
		t.Fatalf("default methods = %v", start)
	}

	for _, c := range []struct{ method, path, body string }{
		{"GET", "/v1/payment-methods", ""},
		{"POST", "/v1/payment-methods", `{"name":"OVO"}`},
		{"PATCH", "/v1/payment-methods/card", `{"enabled":false}`},
	} {
		if st, o := call(manager, c.method, c.path, c.body); st != 403 {
			t.Fatalf("manager %s %s: %d %v", c.method, c.path, st, o)
		}
	}

	st, o = call(owner, "POST", "/v1/payment-methods", `{"name":"  OVO  "}`)
	if st != 201 || o["code"] != "ovo" || o["name"] != "OVO" || o["kind"] != "manual" || o["enabled"] != true {
		t.Fatalf("create: %d %v", st, o)
	}
	if st, o = call(owner, "POST", "/v1/payment-methods", `{"name":"ovo"}`); st != 201 || o["code"] != "ovo_2" {
		t.Fatalf("second ovo: %d %v", st, o)
	}
	if st, o = call(owner, "POST", "/v1/payment-methods", `{"name":"Cash"}`); st != 201 || o["code"] != "cash_2" || o["kind"] != "manual" {
		t.Fatalf("a manual method never takes the cash code: %d %v", st, o)
	}
	if st, o = call(owner, "POST", "/v1/payment-methods", `{"name":""}`); st != 422 {
		t.Fatalf("empty name: %d %v", st, o)
	}

	if st, o = call(owner, "PATCH", "/v1/payment-methods/card", `{"enabled":false,"name":"Kartu Debit"}`); st != 200 || o["enabled"] != false || o["name"] != "Kartu Debit" {
		t.Fatalf("disable card: %d %v", st, o)
	}
	if st, o = call(owner, "PATCH", "/v1/payment-methods/nope", `{"enabled":false}`); st != 404 || o["code"] != "payment_method_not_found" {
		t.Fatalf("unknown: %d %v", st, o)
	}

	// The tablet: ovo arrives with its data, card is gone (archive).
	changes, cursor := pull(base)
	ovo, card := changes[idOf("ovo").String()], changes[idOf("card").String()]
	if ovo == nil || ovo["op"] != "upsert" {
		t.Fatalf("ovo change = %v", ovo)
	}
	data := ovo["data"].(map[string]any)
	if data["code"] != "ovo" || data["kind"] != "manual" || data["name"] != "OVO" {
		t.Fatalf("ovo data = %v", data)
	}
	if card == nil || card["op"] != "archive" {
		t.Fatalf("card change = %v", card)
	}

	// The order: every method exactly once.
	st, o = call(owner, "GET", "/v1/payment-methods", "")
	all := codes(o)
	if st, o = call(owner, "PUT", "/v1/payment-methods/order", `{"codes":["cash"]}`); st != 422 || o["code"] != "payment_method_order_mismatch" {
		t.Fatalf("partial order: %d %v", st, o)
	}
	reversed := make([]string, len(all))
	for i, c := range all {
		reversed[len(all)-1-i] = c
	}
	body := `{"codes":[`
	for i, c := range reversed {
		if i > 0 {
			body += ","
		}
		body += `"` + c + `"`
	}
	body += `]}`
	if st, o = call(owner, "PUT", "/v1/payment-methods/order", body); st != 200 || fmt.Sprint(codes(o)) != fmt.Sprint(reversed) {
		t.Fatalf("reorder: %d %v", st, o)
	}
	if changes, _ = pull(cursor); changes[idOf("cash").String()] == nil {
		t.Fatalf("the new order of cash was not pulled: %v", changes)
	}

	// Disabling everything stops at the last enabled method.
	var last string
	for _, c := range all {
		st, o = call(owner, "PATCH", "/v1/payment-methods/"+c, `{"enabled":false}`)
		if st == 409 {
			if o["code"] != "payment_method_last_enabled" {
				t.Fatalf("last: %v", o)
			}
			last = c
			continue
		}
		if st != 200 {
			t.Fatalf("disable %s: %d %v", c, st, o)
		}
	}
	var enabled int
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from payment_methods where business_id = $1 and enabled`, w.biz).Scan(&enabled); err != nil || enabled != 1 || last == "" {
		t.Fatalf("enabled %d last %q %v", enabled, last, err)
	}

	// Every change was audited; the other business was not touched.
	var audits, others int
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where business_id = $1 and action like 'payment_method.%'`, w.biz).Scan(&audits); err != nil || audits < 6 {
		t.Fatalf("audits %d %v", audits, err)
	}
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from payment_methods where business_id = $1 and code like 'ovo%'`, w.other).Scan(&others); err != nil || others != 0 {
		t.Fatalf("other business has %d ovo %v", others, err)
	}
}

// Two owners creating a method with the same name at once: the second may not report a method that
// was never stored (InsertMethod's on conflict do nothing). Every success is a stored row with the
// id it reported; the rest answer conflict.
func TestPaymentMethodCreateConcurrentSameNameNeverReportsAPhantom(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	svc := payments.New(tenant.New(w.d.App))
	const n = 6
	var wg sync.WaitGroup
	got := make([]paymentsapi.Method, n)
	errs := make([]error, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i], errs[i] = svc.Create(ctx, w.biz, "Dana Bersama", paymentsapi.Actor{})
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for i := range n {
		if errs[i] != nil {
			var ae *apperr.Error
			if !errors.As(errs[i], &ae) || ae.Code() != "conflict" {
				t.Fatalf("create %d: %v", i, errs[i])
			}
			continue
		}
		ok++
		var code string
		if err := w.d.Owner.QueryRow(ctx, `select code from payment_methods where business_id = $1 and id = $2`, w.biz, got[i].ID).Scan(&code); err != nil || code != got[i].Code {
			t.Fatalf("create %d answered %+v but stored %q %v", i, got[i], code, err)
		}
	}
	var rows int
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from payment_methods where business_id = $1 and name = 'Dana Bersama'`, w.biz).Scan(&rows); err != nil || rows != ok || ok == 0 {
		t.Fatalf("%d successes, %d rows %v", ok, rows, err)
	}
}
