//go:build integration

package main

// API keys, webhooks and the public API over HTTP: the real auth guard, the route policy of a key, scopes, the
// business that comes from the key and never from the request, and the owner-only admin (docs/specs/public-api.md).

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog"
	"pos/api/internal/core/customers"
	"pos/api/internal/core/devices"
	"pos/api/internal/core/integrations"
	"pos/api/internal/core/payments"
	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/staff"
	"pos/api/internal/core/stock"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/core/tenancy"
	tenancyapi "pos/api/internal/core/tenancy/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/db"
	"pos/api/internal/platform/tenant"
)

// keyWorld is the catalog world with a server that also serves the integrations and the public API.
func newKeyWorld(t *testing.T) *authWorld {
	t.Helper()
	w := newCatalogWorld(t)
	run := tenant.New(w.d.App)
	ctx := context.Background()
	svc, err := auth.New(run, w.sender, nil, auth.Config{Secret: []byte(strings.Repeat("s", 32)), Argon: auth.TestArgon, Now: w.clk.Now})
	if err != nil {
		t.Fatal(err)
	}
	integ, err := integrations.New(run, integrations.Options{SecretKey: []byte(strings.Repeat("s", 32)), Now: w.clk.Now})
	if err != nil {
		t.Fatal(err)
	}
	syncSvc := coresync.New(run, nil)
	registerSyncEntities(syncSvc)
	devSvc := devices.New(run, svc, syncSvc)
	w.srv.Close()
	w.srv = httptest.NewServer(apihttp.New(apihttp.Deps{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Roles: devSvc, Stream: w.hub, Auth: svc, Catalog: catalog.New(run), Sync: syncSvc,
		Staff: staff.New(run).WithArgon(auth.TestArgon), Settings: platform.NewSettings(run), Audit: platform.NewAudit(run),
		SignIns: platform.NewSignIns(run), PaymentMethods: payments.New(run), Devices: devSvc, Outlets: devSvc,
		Tenancy: tenancy.New(run, tenancyapi.DefaultLimits()), Modules: w.found.Modules,
		Exports: platform.NewExports(ctx, run, platform.ExportOptions{Now: w.clk.Now}),
		Reports: reports.New(run, platform.Business{}), Customers: customers.New(run), Stock: stock.New(run), Integrations: integ,
		ClientIPHeader: "CF-Connecting-IP", ProxyHops: 1, Idempotency: &db.IdempotencyStore{Pool: w.d.App},
	}))
	t.Cleanup(w.srv.Close)
	return w
}

// call sends a request with an API key (or none) and returns status, headers and the decoded body.
func (w *authWorld) call(t *testing.T, method, path, bearer string, hdr ...string) (int, http.Header, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, w.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, resp.Header, out
}

func TestIntegrationsAndPublicAPIOverHTTP(t *testing.T) {
	w := newKeyWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	manager := w.newBrowser(t)
	w.member(t, w.biz, manager.signUp("082222222222", "rahasia-manajer"), "manager")
	outsider := w.newBrowser(t)
	w.member(t, w.other, outsider.signUp("083333333333", "rahasia-luar"), "owner")
	biz := w.biz.String()
	admin := func(b *browser, method, path, body string) (*http.Response, map[string]any) {
		return b.send(method, path, body, "X-Business-Id", biz, "X-CSRF-Token", b.csrf)
	}
	createKey := func(name string, limit int, scopes ...string) (id, secret string) {
		body, _ := json.Marshal(map[string]any{"name": name, "scopes": scopes, "rate_limit_per_min": limit})
		r, o := admin(owner, "POST", "/v1/integrations/api-keys", string(body))
		owner.want(r, o, 201, "")
		if r.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("a secret must never be cached or kept for replay: %q", r.Header.Get("Cache-Control"))
		}
		key := o["key"].(map[string]any)
		return key["id"].(string), o["secret"].(string)
	}

	// Two businesses with sales, so a key that reads the wrong one shows up.
	w.paidOrder(t, w.biz, time.Now().UTC().Add(-time.Hour), 55000, 6050)
	w.paidOrder(t, w.biz, time.Now().UTC().Add(-2*time.Hour), 20000, 2200)
	w.paidOrder(t, w.other, time.Now().UTC().Add(-time.Hour), 99000, 10890)

	keysBefore := w.keyCount(t, `select count(*) from api_keys`) // the world seeds a row per table
	t.Run("only the owner manages integrations", func(t *testing.T) {
		for _, b := range []*browser{manager} {
			r, o := admin(b, "GET", "/v1/integrations/options", "")
			b.want(r, o, 403, "")
			r, o = admin(b, "GET", "/v1/integrations/api-keys", "")
			b.want(r, o, 403, "")
			r, o = admin(b, "POST", "/v1/integrations/api-keys", `{"name":"x","scopes":["catalog.read"]}`)
			b.want(r, o, 403, "")
		}
		r, o := outsider.send("GET", "/v1/integrations/api-keys", "", "X-Business-Id", biz) // an owner, but of another business
		outsider.want(r, o, 403, "")
		if w.keyCount(t, `select count(*) from api_keys`) != keysBefore {
			t.Fatal("a refused call created a key")
		}
		r, o = admin(owner, "GET", "/v1/integrations/options", "")
		owner.want(r, o, 200, "")
		if len(o["scopes"].([]any)) != 5 || len(o["event_types"].([]any)) < 4 {
			t.Fatalf("options: %v", o)
		}
	})

	t.Run("a key is created, listed without its secret, and reads only its own business", func(t *testing.T) {
		id, secret := createKey("Toko online", 0, "catalog.read", "orders.read", "stock.read", "reports.read")
		r, o := admin(owner, "GET", "/v1/integrations/api-keys", "")
		owner.want(r, o, 200, "")
		raw, _ := json.Marshal(o)
		if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "secret") {
			t.Fatalf("the list leaks the key: %s", raw)
		}
		found := false
		for _, it := range o["items"].([]any) {
			if m := it.(map[string]any); m["id"] == id {
				found = true
				if m["prefix"] != secret[:12] || m["rate_limit_per_min"] != float64(120) || m["revoked_at"] != nil {
					t.Fatalf("key row: %v", m)
				}
			}
		}
		if !found {
			t.Fatal("the key is not listed")
		}

		// The business is the key's, whatever header or query says otherwise.
		code, h, o := w.call(t, "GET", "/v1/public-api/orders?limit=50", secret, "X-Business-Id", w.other.String())
		if code != 200 || h.Get("X-RateLimit-Limit") != "120" || h.Get("X-RateLimit-Remaining") == "" || h.Get("Cache-Control") != "no-store" {
			t.Fatalf("orders: %d %v %v", code, h, o)
		}
		items := o["items"].([]any)
		paid := 0
		for _, it := range items {
			m := it.(map[string]any)
			if m["status"] == "paid" {
				paid++
			}
			if w.keyCount(t, `select count(*) from orders where id = $1 and business_id = $2`, m["id"], w.biz) != 1 {
				t.Fatalf("an order of another business: %v", m)
			}
			if m["customer_id"] != nil || m["customer_name"] != nil {
				t.Fatalf("customer data without customers.read: %v", m)
			}
			if _, has := m["created_by"]; has {
				t.Fatalf("staff data in a public order: %v", m)
			}
		}
		if paid != 2 {
			t.Fatalf("paid orders of the key's business: %d in %v", paid, items)
		}
		oid := ""
		for _, it := range items {
			if m := it.(map[string]any); m["status"] == "paid" {
				oid = m["id"].(string)
			}
		}
		code, _, d := w.call(t, "GET", "/v1/public-api/orders/"+oid, secret)
		if code != 200 || len(d["lines"].([]any)) != 1 || len(d["payments"].([]any)) != 1 || d["order"].(map[string]any)["id"] != oid {
			t.Fatalf("order detail: %d %v", code, d)
		}
		rawDetail, _ := json.Marshal(d)
		for _, banned := range []string{"cost", "created_by", "voided_by", "approved"} {
			if strings.Contains(string(rawDetail), banned) {
				t.Fatalf("%q leaks through the public order: %s", banned, rawDetail)
			}
		}
		// Another business's order is a 404, like a missing one.
		var foreign uuid.UUID
		_ = w.d.Owner.QueryRow(context.Background(), `select id from orders where business_id = $1 limit 1`, w.other).Scan(&foreign)
		if code, _, o := w.call(t, "GET", "/v1/public-api/orders/"+foreign.String(), secret); code != 404 {
			t.Fatalf("foreign order: %d %v", code, o)
		}
		if code, _, o := w.call(t, "GET", "/v1/public-api/orders?cursor=bukan-uuid", secret); code != 400 || o["code"] != "cursor_invalid" {
			t.Fatalf("bad cursor: %d %v", code, o)
		}
	})

	t.Run("products carry no cost, stock and daily sales answer", func(t *testing.T) {
		_, secret := createKey("Gudang", 0, "catalog.read", "stock.read", "reports.read")
		code, _, o := w.call(t, "GET", "/v1/public-api/products?limit=10", secret)
		if code != 200 {
			t.Fatalf("products: %d %v", code, o)
		}
		raw, _ := json.Marshal(o)
		if strings.Contains(string(raw), `"cost"`) || strings.Contains(string(raw), "modifier") {
			t.Fatalf("cost or admin data in the public catalog: %s", raw)
		}
		if _, ok := o["next_cursor"]; !ok {
			t.Fatal("no next_cursor field")
		}
		if code, _, o := w.call(t, "GET", "/v1/public-api/stock/levels", secret); code != 200 || o["items"] == nil {
			t.Fatalf("stock: %d %v", code, o)
		}
		from := time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")
		to := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
		code, _, o = w.call(t, "GET", "/v1/public-api/reports/daily-sales?from="+from+"&to="+to, secret)
		if code != 200 || o["order_count"] != float64(2) || len(o["days"].([]any)) != 4 {
			t.Fatalf("daily sales: %d %v", code, o)
		}
		if _, has := o["gross_profit"]; has {
			t.Fatal("gross profit in the public report")
		}
		if code, _, o := w.call(t, "GET", "/v1/public-api/reports/daily-sales?from=2026-01-01&to=2026-12-31", secret); code != 400 {
			t.Fatalf("a year: %d %v", code, o)
		}
		if code, _, o := w.call(t, "GET", "/v1/public-api/reports/daily-sales?from="+to+"&to="+from, secret); code != 400 {
			t.Fatalf("reversed range: %d %v", code, o)
		}
		if code, _, _ := w.call(t, "GET", "/v1/public-api/reports/daily-sales", secret); code != 400 {
			t.Fatalf("no range: %d", code)
		}
	})

	t.Run("scope: customers need customers.read, and orders show the customer only with it", func(t *testing.T) {
		_, noCust := createKey("Tanpa pelanggan", 0, "orders.read")
		code, _, o := w.call(t, "GET", "/v1/public-api/customers", noCust)
		if code != 403 || o["code"] != "insufficient_scope" {
			t.Fatalf("customers without scope: %d %v", code, o)
		}
		_, withCust := createKey("Dengan pelanggan", 0, "customers.read", "orders.read")
		code, _, o = w.call(t, "GET", "/v1/public-api/customers", withCust)
		if code != 200 {
			t.Fatalf("customers: %d %v", code, o)
		}
		for _, it := range o["items"].([]any) {
			if w.keyCount(t, `select count(*) from customers where id = $1 and business_id = $2`, it.(map[string]any)["id"], w.biz) != 1 {
				t.Fatalf("a customer of another business: %v", it)
			}
		}
		// Give one order a customer: only the key with customers.read sees it.
		var cust uuid.UUID
		if err := w.d.Owner.QueryRow(context.Background(), `select id from customers where business_id = $1 limit 1`, w.biz).Scan(&cust); err != nil {
			t.Fatal(err)
		}
		w.execIn(t, w.biz, `update orders set customer_id = $1 where id = (select id from orders where business_id = $2 and number like 'RPT-%' order by id limit 1)`, cust, w.biz)
		_, _, a := w.call(t, "GET", "/v1/public-api/orders", withCust)
		_, _, b := w.call(t, "GET", "/v1/public-api/orders", noCust)
		seen := 0
		for _, it := range a["items"].([]any) {
			if it.(map[string]any)["customer_id"] != nil {
				seen++
			}
		}
		for _, it := range b["items"].([]any) {
			if it.(map[string]any)["customer_id"] != nil || it.(map[string]any)["customer_name"] != nil {
				t.Fatalf("customer shown without scope: %v", it)
			}
		}
		if seen != 1 {
			t.Fatalf("the key with customers.read saw %d customers", seen)
		}
		// A key without catalog.read cannot read the catalog.
		if code, _, o := w.call(t, "GET", "/v1/public-api/products", withCust); code != 403 || o["code"] != "insufficient_scope" {
			t.Fatalf("products without scope: %d %v", code, o)
		}
		if w.keyCount(t, `select count(*) from audit_log where action = 'api_key.rejected' and business_id = $1`, w.biz) < 2 {
			t.Fatal("rejected uses are not audited")
		}
	})

	t.Run("a key is only a key: no session, no admin, no device", func(t *testing.T) {
		id, secret := createKey("Hanya baca", 0, "catalog.read")
		_ = id
		for _, path := range []string{"/v1/integrations/api-keys", "/v1/products", "/v1/settings", "/v1/staff"} {
			if code, _, o := w.call(t, "GET", path, secret, "X-Business-Id", biz); code != 403 || o["code"] != "wrong_credential_kind" {
				t.Fatalf("a key on %s: %d %v", path, code, o)
			}
		}
		if code, _, o := w.call(t, "POST", "/v1/integrations/api-keys", secret, "X-Business-Id", biz); code != 403 {
			t.Fatalf("a key created a key: %d %v", code, o)
		}
		// The public API takes nothing else.
		if code, _, o := w.call(t, "GET", "/v1/public-api/products", ""); code != 401 {
			t.Fatalf("no credential: %d %v", code, o)
		}
		if code, _, o := w.call(t, "GET", "/v1/public-api/products", w.deviceToken); code != 403 || o["code"] != "wrong_credential_kind" {
			t.Fatalf("a device token: %d %v", code, o)
		}
		if code, _, o := w.call(t, "GET", "/v1/public-api/products", "pak_"+strings.Repeat("Z", 43)); code != 401 || o["code"] != "api_key_invalid" {
			t.Fatalf("an unknown key: %d %v", code, o)
		}
		r, o := owner.send("GET", "/v1/public-api/products", "", "X-Business-Id", biz) // the owner's own session
		owner.want(r, o, 403, "wrong_credential_kind")
	})

	t.Run("revoking stops the key at once", func(t *testing.T) {
		id, secret := createKey("Sementara", 0, "catalog.read")
		if code, _, _ := w.call(t, "GET", "/v1/public-api/products", secret); code != 200 {
			t.Fatal("fresh key refused")
		}
		r, o := admin(owner, "POST", "/v1/integrations/api-keys/"+id+"/revoke", "")
		owner.want(r, o, 200, "")
		if o["revoked_at"] == nil {
			t.Fatalf("revoke: %v", o)
		}
		if code, _, o := w.call(t, "GET", "/v1/public-api/products", secret); code != 401 || o["code"] != "api_key_invalid" {
			t.Fatalf("revoked key: %d %v", code, o)
		}
		r, o = admin(owner, "POST", "/v1/integrations/api-keys/"+id+"/revoke", "")
		owner.want(r, o, 409, "already_revoked")
		r, o = admin(owner, "POST", "/v1/integrations/api-keys/"+uuid.NewString()+"/revoke", "")
		owner.want(r, o, 404, "api_key_not_found")
		r, o = outsider.send("POST", "/v1/integrations/api-keys/"+id+"/revoke", "", "X-Business-Id", w.other.String(), "X-CSRF-Token", outsider.csrf)
		outsider.want(r, o, 404, "api_key_not_found") // another business's key id is simply unknown
	})

	t.Run("each key has its own rate limit", func(t *testing.T) {
		_, slow := createKey("Dibatasi", 10, "catalog.read")
		_, free := createKey("Bebas", 0, "catalog.read")
		for i := 0; i < 10; i++ {
			if code, _, o := w.call(t, "GET", "/v1/public-api/products?limit=1", slow); code != 200 {
				t.Fatalf("request %d: %d %v", i+1, code, o)
			}
		}
		code, h, o := w.call(t, "GET", "/v1/public-api/products?limit=1", slow)
		if code != 429 || o["code"] != "rate_limited" || h.Get("Retry-After") == "" {
			t.Fatalf("11th request: %d %v %v", code, h, o)
		}
		if n, err := strconv.Atoi(h.Get("Retry-After")); err != nil || n < 1 || n > 60 {
			t.Fatalf("Retry-After %q", h.Get("Retry-After"))
		}
		if code, _, _ := w.call(t, "GET", "/v1/public-api/products?limit=1", free); code != 200 {
			t.Fatal("one key's limit hit another key")
		}
	})

	t.Run("webhooks over HTTP: secret once, bad URLs refused, log and audit", func(t *testing.T) {
		r, o := admin(owner, "POST", "/v1/integrations/webhooks", `{"url":"http://example.com/hook","event_types":["order.paid"]}`)
		owner.want(r, o, 422, "webhook_url_invalid")
		r, o = admin(owner, "POST", "/v1/integrations/webhooks", `{"url":"https://10.0.0.5/hook","event_types":["order.paid"]}`)
		owner.want(r, o, 422, "webhook_url_invalid")
		r, o = admin(owner, "POST", "/v1/integrations/webhooks", `{"url":"https://example.com/hook","event_types":["nope"]}`)
		owner.want(r, o, 422, "event_unknown")
		r, o = admin(owner, "POST", "/v1/integrations/webhooks", `{"url":"https://example.com/hook","description":"Gudang","event_types":["order.paid","stock.low"]}`)
		owner.want(r, o, 201, "")
		secret := o["secret"].(string)
		hook := o["webhook"].(map[string]any)
		if !strings.HasPrefix(secret, "whsec_") || hook["status"] != "active" || hook["secret_hint"] != secret[len(secret)-4:] || r.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("webhook: %v", o)
		}
		hid := hook["id"].(string)
		r, o = admin(owner, "GET", "/v1/integrations/webhooks", "")
		owner.want(r, o, 200, "")
		if raw, _ := json.Marshal(o); strings.Contains(string(raw), secret) {
			t.Fatal("the list leaks the secret")
		}
		r, o = admin(owner, "PATCH", "/v1/integrations/webhooks/"+hid, `{"status":"disabled"}`)
		owner.want(r, o, 200, "")
		if o["status"] != "disabled" || o["disabled_reason"] != "manual" {
			t.Fatalf("patch: %v", o)
		}
		r, o = admin(owner, "PATCH", "/v1/integrations/webhooks/"+hid, `{"status":"maybe"}`)
		if r.StatusCode != 400 && r.StatusCode != 422 {
			t.Fatalf("bad status: %d %v", r.StatusCode, o)
		}
		r, o = admin(owner, "POST", "/v1/integrations/webhooks/"+hid+"/rotate-secret", "")
		owner.want(r, o, 200, "")
		if o["secret"] == secret || o["secret"] == nil {
			t.Fatalf("rotate: %v", o)
		}
		r, o = admin(owner, "GET", "/v1/integrations/webhooks/"+hid+"/deliveries", "")
		owner.want(r, o, 200, "")
		if len(o["items"].([]any)) != 0 || o["next_cursor"] != nil {
			t.Fatalf("log: %v", o)
		}
		r, o = admin(owner, "GET", "/v1/integrations/webhooks/"+hid+"/deliveries?cursor=zzz", "")
		owner.want(r, o, 400, "cursor_invalid")
		r, o = outsider.send("GET", "/v1/integrations/webhooks/"+hid+"/deliveries", "", "X-Business-Id", w.other.String())
		outsider.want(r, o, 404, "webhook_not_found")
		r, o = outsider.send("POST", "/v1/integrations/webhook-deliveries/"+uuid.NewString()+"/resend", "", "X-Business-Id", w.other.String(), "X-CSRF-Token", outsider.csrf)
		outsider.want(r, o, 404, "delivery_not_found")
		if w.keyCount(t, `select count(*) from audit_log where business_id = $1 and action in ('webhook.created','webhook.updated','webhook.secret_rotated')`, w.biz) != 3 {
			t.Fatal("webhook changes are not audited")
		}
	})

	t.Run("creating a key needs a recent password", func(t *testing.T) {
		w.clk.t = w.clk.t.Add(20 * time.Minute)
		defer func() { w.clk.t = w.clk.t.Add(-20 * time.Minute) }()
		r, o := admin(owner, "POST", "/v1/integrations/api-keys", `{"name":"x","scopes":["catalog.read"]}`)
		owner.want(r, o, 403, "reauth_required")
		r, o = admin(owner, "POST", "/v1/integrations/webhooks", `{"url":"https://example.com/hook","event_types":["order.paid"]}`)
		owner.want(r, o, 403, "reauth_required")
		r, o = admin(owner, "GET", "/v1/integrations/api-keys", "") // reading and revoking stay available
		owner.want(r, o, 200, "")
	})
}

func (w *authWorld) keyCount(t *testing.T, q string, args ...any) (n int) {
	t.Helper()
	if err := w.d.Owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}
