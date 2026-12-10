//go:build integration

package main

// Gaps closed for the admin web: effective permissions in the session, payment method names for
// report readers, a discount limit when adding staff, the per-day series and the reason of a hidden
// gross profit in the sales summary, and sign-in/sign-out in the audit log (CORE-35 rule 1).

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAdminGapsOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	ownerUser := owner.signUp("081111111111", "rahasia-owner")
	w.member(t, w.biz, ownerUser, "owner")
	mgr := w.newBrowser(t)
	mgrUser := mgr.signUp("087777777777", "rahasia-manajer")
	w.member(t, w.biz, mgrUser, "manager")
	if _, err := w.d.Owner.Exec(ctx, `update memberships set discount_limit_bp = 5000 where business_id = $1 and user_id = $2`, w.biz, mgrUser); err != nil {
		t.Fatal(err)
	}
	h := func(b *browser) []string {
		return []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString()}
	}
	perms := func(b *browser) []string {
		t.Helper()
		r, o := b.send("GET", "/v1/auth/session", "")
		b.want(r, o, 200, "")
		for _, raw := range o["businesses"].([]any) {
			biz := raw.(map[string]any)
			if biz["id"] == w.biz.String() {
				var out []string
				for _, p := range biz["permissions"].([]any) {
					out = append(out, p.(string))
				}
				return out
			}
		}
		t.Fatal("business not in the session")
		return nil
	}
	has := func(list []string, p string) bool {
		for _, x := range list {
			if x == p {
				return true
			}
		}
		return false
	}

	t.Run("the session lists the effective permissions", func(t *testing.T) {
		if p := perms(owner); !has(p, "settings.manage") || !has(p, "data.export") {
			t.Fatalf("owner %v", p)
		}
		if p := perms(mgr); has(p, "settings.manage") || !has(p, "staff.manage") || !has(p, "report.view") {
			t.Fatalf("manager %v", p)
		}
	})

	t.Run("report readers get payment method names, not the settings", func(t *testing.T) {
		r, o := mgr.send("GET", "/v1/payment-methods", "", "X-Business-Id", w.biz.String())
		mgr.want(r, o, 403, "forbidden")
		r, o = mgr.send("GET", "/v1/payment-methods/names", "", "X-Business-Id", w.biz.String())
		mgr.want(r, o, 200, "")
		for _, raw := range o["items"].([]any) {
			m := raw.(map[string]any)
			if _, leaks := m["sort"]; leaks || m["code"] == "" || m["name"] == "" {
				t.Fatalf("name item %v", m)
			}
		}
	})

	t.Run("a new staff member gets a discount limit, never above the giver's own", func(t *testing.T) {
		id := uuid.New()
		body := func(limit int) string {
			return `{"id":"` + id.String() + `","display_name":"Lina","role":"cashier","pin":"7171","discount_limit_bp":` + strconv.Itoa(limit) + `}`
		}
		r, o := mgr.send("POST", "/v1/staff", body(6000), h(mgr)...)
		mgr.want(r, o, 403, "cannot_grant")
		r, o = mgr.send("POST", "/v1/staff", body(3000), h(mgr)...)
		mgr.want(r, o, 201, "")
		if o["discount_limit_bp"] != 3000.0 {
			t.Fatalf("limit %v", o["discount_limit_bp"])
		}
		other := uuid.New()
		r, o = owner.send("POST", "/v1/staff", `{"id":"`+other.String()+`","display_name":"Rudi","role":"cashier","pin":"7272"}`, h(owner)...)
		owner.want(r, o, 201, "")
		if o["discount_limit_bp"] != 0.0 { // the cashier's default
			t.Fatalf("default limit %v", o["discount_limit_bp"])
		}
	})

	t.Run("sales summary: a day series and why the profit is hidden", func(t *testing.T) {
		today := time.Now().UTC()
		from := today.AddDate(0, 0, -2).Format(time.DateOnly)
		to := today.Format(time.DateOnly)
		path := "/v1/reports/sales-summary?from=" + from + "&to=" + to
		r, o := owner.send("GET", path, "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		series, _ := o["series"].([]any)
		if len(series) != 3 || series[0].(map[string]any)["date"] != from || series[2].(map[string]any)["date"] != to {
			t.Fatalf("series %v", o["series"])
		}
		if o["gross_profit"] != nil || o["gross_profit_hidden_reason"] != "missing_cost" {
			t.Fatalf("owner without costs: %v %v", o["gross_profit"], o["gross_profit_hidden_reason"])
		}
		if _, err := w.d.Owner.Exec(ctx, `update memberships set permissions_remove = '{report.view_profit}' where business_id = $1 and user_id = $2`, w.biz, mgrUser); err != nil {
			t.Fatal(err)
		}
		if p := perms(mgr); has(p, "report.view_profit") {
			t.Fatalf("removed permission still listed: %v", p)
		}
		r, o = mgr.send("GET", path, "", "X-Business-Id", w.biz.String())
		mgr.want(r, o, 200, "")
		if o["gross_profit_hidden_reason"] != "permission" {
			t.Fatalf("reason %v", o["gross_profit_hidden_reason"])
		}
	})

	t.Run("sign-in and sign-out are audited in each business, without secrets", func(t *testing.T) {
		count := func(action string) int {
			var n int
			if err := w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where business_id = $1 and action = $2 and actor_user_id = $3`, w.biz, action, ownerUser).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		r, o := owner.send("POST", "/v1/auth/logout", "", "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		if n := count("auth.logout"); n != 1 {
			t.Fatalf("%d auth.logout entries", n)
		}
		r, o = owner.send("POST", "/v1/auth/login", `{"login":"081111111111","password":"rahasia-owner"}`)
		owner.want(r, o, 204, "")
		if n := count("auth.login"); n != 1 {
			t.Fatalf("%d auth.login entries", n)
		}
		var data string
		if err := w.d.Owner.QueryRow(ctx, `select string_agg(data::text, ' ') from audit_log where business_id = $1 and action like 'auth.%'`, w.biz).Scan(&data); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"rahasia", "0811", "+62811", "session", "token"} {
			if strings.Contains(data, secret) {
				t.Fatalf("audit data carries %q: %s", secret, data)
			}
		}
		// A wrong password writes nothing.
		r, o = owner.send("POST", "/v1/auth/login", `{"login":"081111111111","password":"salah-sekali"}`)
		if r.StatusCode == 204 {
			t.Fatal("wrong password signed in")
		}
		if n := count("auth.login"); n != 1 {
			t.Fatalf("%d auth.login entries after a failed login", n)
		}
	})
}
