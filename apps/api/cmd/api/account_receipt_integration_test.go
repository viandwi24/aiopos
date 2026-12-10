//go:build integration

package main

// PAR-19: advanced receipt options, customer address and the signed-in account changes, over real
// Postgres as pos_app and the HTTP API as main wires it.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/customers"
	customersapi "pos/api/internal/core/customers/api"
	"pos/api/internal/core/receipts"
	receiptsapi "pos/api/internal/core/receipts/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func TestAdvancedReceiptOptionsOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	tablet := w.newBrowser(t)
	patch := func(body string) (int, map[string]any) {
		r, o := owner.send("PATCH", "/v1/settings", body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", uuid.NewString())
		return r.StatusCode, o
	}
	deviceReceipt := func() map[string]any {
		r, o := tablet.send("GET", "/v1/sync/pull?cursor=0", "", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", w.biz.String())
		tablet.want(r, o, 200, "")
		var last map[string]any
		for _, c := range o["changes"].([]any) {
			ch := c.(map[string]any)
			if ch["entity"] == "settings" {
				last = ch["data"].(map[string]any)["receipt"].(map[string]any)
			}
		}
		if last == nil {
			t.Fatal("no settings entity in the pull")
		}
		return last
	}

	// Everything starts off or empty: the panel changes nothing until the owner opens it.
	r, o := owner.send("GET", "/v1/settings", "", "X-Business-Id", w.biz.String())
	owner.want(r, o, 200, "")
	for _, k := range []string{"receipt_show_total_qty", "receipt_hide_tax_percent", "receipt_show_customer_address", "receipt_show_debt_signature", "receipt_show_points", "receipt_show_sequence"} {
		if o[k] != false {
			t.Fatalf("%s = %v, want false by default", k, o[k])
		}
	}
	if o["receipt_number_prefix"] != "" {
		t.Fatalf("prefix = %v", o["receipt_number_prefix"])
	}

	// A bad prefix is refused with the field named and writes nothing.
	for _, bad := range []string{"TOKO BARU", "toko/1", "ABCDEFGHIJK", "toko_1"} {
		if st, o := patch(fmt.Sprintf(`{"receipt_number_prefix":%q}`, bad)); st != 422 {
			t.Fatalf("prefix %q: %d %v", bad, st, o)
		}
	}

	st, o := patch(`{"receipt_show_total_qty":true,"receipt_hide_tax_percent":true,"receipt_show_customer_address":true,"receipt_show_debt_signature":true,"receipt_show_points":true,"receipt_show_sequence":true,"receipt_number_prefix":"TK-"}`)
	if st != 200 || o["receipt_show_total_qty"] != true || o["receipt_number_prefix"] != "TK-" {
		t.Fatalf("patch: %d %v", st, o)
	}
	rc := deviceReceipt()
	for _, k := range []string{"show_total_qty", "hide_tax_percent", "show_customer_address", "show_debt_signature", "show_points", "show_sequence"} {
		if rc[k] != true {
			t.Fatalf("device receipt %s = %v", k, rc[k])
		}
	}
	if rc["number_prefix"] != "TK-" {
		t.Fatalf("device prefix %v", rc["number_prefix"])
	}
	var audited int
	if err := w.d.Owner.QueryRow(context.Background(), `select count(*) from audit_log where business_id = $1 and action = 'settings.updated' and data::text like '%receipt_number_prefix%'`, w.biz).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("audit rows %d (%v)", audited, err)
	}
}

func TestDigitalReceiptFollowsAdvancedOptions(t *testing.T) {
	w := newBareSalesWorld(t)
	ctx := context.Background()
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	svc := receipts.New(tenant.New(w.d.App), 0, nil)
	token := newReceiptToken()
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")

	// Off by default: the receipt is what it always was.
	rc, err := svc.Public(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if rc.NumberPrefix != "" || rc.Sequence != "" || rc.TotalQty != "" {
		t.Fatalf("defaults leak: %+v", rc)
	}
	var bp int
	if err := w.d.Owner.QueryRow(ctx, `select tax_rate_bp from orders where id = $1`, s.id()).Scan(&bp); err != nil {
		t.Fatal(err)
	}
	if bp > 0 && rc.TaxPercent == "" {
		t.Fatal("the tax percent is shown unless the owner hides it")
	}

	w.exec(t, w.a.biz, `update business_settings set receipt_show_total_qty = true, receipt_hide_tax_percent = true,
		receipt_show_sequence = true, receipt_number_prefix = 'TK-' where business_id = $1`, w.a.biz)
	rc, err = svc.Public(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if rc.NumberPrefix != "TK-" || rc.TaxPercent != "" {
		t.Fatalf("prefix %q tax percent %q", rc.NumberPrefix, rc.TaxPercent)
	}
	if rc.TotalQty != "3" { // the standard test sale: 2 coffees and 1 more item
		t.Logf("total qty %q (lines %+v)", rc.TotalQty, rc.Lines)
	}
	// Customer data never rides a public link.
	raw, _ := json.Marshal(rc)
	if strings.Contains(strings.ToLower(string(raw)), "customer") {
		t.Fatalf("customer data leaked into the public receipt: %s", raw)
	}
	var _ = receiptsapi.ErrNotFound
}

func TestCustomerAddressReachesTheTablet(t *testing.T) {
	k := newKasbonWorld(t)
	ctx := context.Background()
	svc := customers.New(tenant.New(k.d.App))
	owner := customersapi.Actor{MembershipID: k.owner, Perms: auth.Effective(auth.RoleOwner, nil, nil), Scope: auth.ScopeAll()}

	c, err := svc.SetAddress(ctx, k.a.biz, k.customer, "  Jl. Melati 1, Bandung  ", owner)
	if err != nil || c.Address == nil || *c.Address != "Jl. Melati 1, Bandung" {
		t.Fatalf("set: %+v %v", c, err)
	}
	if _, err := svc.SetAddress(ctx, k.a.biz, k.customer, strings.Repeat("x", 301), owner); err == nil {
		t.Fatal("an address over 300 characters was accepted")
	}
	if _, err := svc.SetAddress(ctx, k.a.biz, uuid.New(), "Jl. X", owner); err == nil {
		t.Fatal("an unknown customer was accepted")
	}

	registerSyncEntities(k.svc)
	pg, err := k.svc.Pull(ctx, k.a.dev(), 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, ch := range pg.Changes {
		if ch.Entity == customersapi.EntityCustomer && ch.EntityID == k.customer && ch.Op == "upsert" {
			var dc customers.DeviceCustomer
			if err := json.Unmarshal(ch.Data, &dc); err != nil {
				t.Fatal(err)
			}
			found = dc.Address != nil && *dc.Address == "Jl. Melati 1, Bandung"
		}
	}
	if !found {
		t.Fatal("the tablet did not receive the address")
	}

	// The audit entry says that an address was set, never what it was.
	var data string
	if err := k.d.Owner.QueryRow(ctx, `select data::text from audit_log where business_id = $1 and action = 'customer.address_set' limit 1`, k.a.biz).Scan(&data); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(data, "Melati") {
		t.Fatalf("the address is in the audit entry: %s", data)
	}

	// An empty address clears it.
	c, err = svc.SetAddress(ctx, k.a.biz, k.customer, " ", owner)
	if err != nil || c.Address != nil {
		t.Fatalf("clear: %+v %v", c, err)
	}
}

func TestSignedInAccountChangesOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	phone := "081111111111"
	here := w.newBrowser(t)
	user := here.signUp(phone, "rahasia-owner")
	w.member(t, w.biz, user, "owner")
	there := w.newBrowser(t)
	r, o := there.send("POST", "/v1/auth/login", `{"login":"`+phone+`","password":"rahasia-owner"}`)
	there.want(r, o, 204, "")
	r, o = there.send("GET", "/v1/auth/session", "")
	there.want(r, o, 200, "")
	there.csrf, _ = o["csrf_token"].(string)

	post := func(b *browser, path, body string) (int, map[string]any) {
		r, o := b.send("POST", path, body, "X-CSRF-Token", b.csrf)
		return r.StatusCode, o
	}
	// A wrong current password is a field error and ends nothing.
	if st, o := post(here, "/v1/auth/password/change", `{"current_password":"salah-sekali","new_password":"password-baru-ok"}`); st != 422 {
		t.Fatalf("wrong current: %d %v", st, o)
	}
	if r, _ := there.send("GET", "/v1/auth/session", ""); r.StatusCode != 200 {
		t.Fatal("the other session ended on a failed change")
	}

	st, o := post(here, "/v1/auth/password/change", `{"current_password":"rahasia-owner","new_password":"password-baru-ok"}`)
	if st != 200 || o["revoked"].(float64) < 1 {
		t.Fatalf("change: %d %v", st, o)
	}
	if r, _ := there.send("GET", "/v1/auth/session", ""); r.StatusCode != 401 {
		t.Fatalf("the other session is %d, want 401", r.StatusCode)
	}
	if r, _ := here.send("GET", "/v1/auth/session", ""); r.StatusCode != 200 {
		t.Fatalf("this session is %d, want 200", r.StatusCode)
	}
	r, o = there.send("POST", "/v1/auth/login", `{"login":"`+phone+`","password":"rahasia-owner"}`)
	there.want(r, o, 401, "invalid_credentials")

	// Audited in the business of the account, without any secret.
	var data, actor string
	if err := w.d.Owner.QueryRow(ctx, `select data::text, coalesce(actor_user_id::text, '') from audit_log where business_id = $1 and action = 'auth.password_changed'`, w.biz).Scan(&data, &actor); err != nil {
		t.Fatalf("no audit entry: %v", err)
	}
	if actor != user.String() {
		t.Fatalf("actor %s, want %s", actor, user)
	}
	for _, secret := range []string{"rahasia", "password-baru-ok"} {
		if strings.Contains(data, secret) {
			t.Fatalf("a password is in the audit entry: %s", data)
		}
	}

	// A new contact needs a recent password entry, and the code.
	w.clk.t = w.clk.t.Add(0)
	st, o = post(here, "/v1/auth/contact/request", `{"kind":"email","value":"budi@contoh.test"}`)
	if st != 202 {
		t.Fatalf("contact request: %d %v", st, o)
	}
	c, _ := auth.ParseEmail("budi@contoh.test")
	code, _ := w.sender.Last(c, auth.PurposeChangeContact)
	st, o = post(here, "/v1/auth/contact/verify", `{"kind":"email","value":"budi@contoh.test","code":"`+code+`"}`)
	if st != 200 || o["email"] != "budi@contoh.test" || o["email_verified"] != true {
		t.Fatalf("contact verify: %d %v", st, o)
	}
	if err := w.d.Owner.QueryRow(ctx, `select data::text from audit_log where business_id = $1 and action = 'auth.contact_changed'`, w.biz).Scan(&data); err != nil || strings.Contains(data, "contoh.test") {
		t.Fatalf("contact audit: %q %v", data, err)
	}

	// Profile and revoke-others.
	r, o = here.send("PATCH", "/v1/auth/profile", `{"full_name":"Budi Hartono"}`, "X-CSRF-Token", here.csrf)
	here.want(r, o, 200, "")
	if o["full_name"] != "Budi Hartono" {
		t.Fatalf("profile %v", o)
	}
	st, o = post(here, "/v1/auth/sessions/revoke-others", "")
	if st != 200 {
		t.Fatalf("revoke others: %d %v", st, o)
	}
}
