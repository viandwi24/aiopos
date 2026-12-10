//go:build integration

package main

// End-to-end test of the catalog over HTTP: real auth guard, real catalog, real Postgres. It lives
// in cmd/api because only the composition root may import both http and a domain implementation
// (scripts/check-boundaries.ts).

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/catalog"
	"pos/api/internal/core/devices"
	"pos/api/internal/core/payments"
	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/sales"
	"pos/api/internal/core/staff"
	"pos/api/internal/core/stock"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/core/tenancy"
	tenancyapi "pos/api/internal/core/tenancy/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/modules/dailytally"
	marketplace "pos/api/internal/modules/marketplace"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/db"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

type authWorld struct {
	d           *dbtest.DB
	srv         *httptest.Server
	sender      *auth.CaptureSender
	clk         *fakeClock
	biz, other  uuid.UUID
	deviceToken string
	found       *foundation // the module registry, switches and dispatcher job, as main wires them
	devices     *devices.Service
	hub         *stream.Hub // live signals, listening on this database (device roles, PKG-02)
}

func newCatalogWorld(t *testing.T) *authWorld {
	t.Helper()
	ctx := context.Background()
	w := &authWorld{d: dbtest.New(t), sender: &auth.CaptureSender{}, clk: &fakeClock{t: time.Now().UTC().Truncate(time.Second)}, biz: uuid.New(), other: uuid.New()}
	cat, err := dbtest.LoadCatalog(ctx, w.d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	for _, b := range []uuid.UUID{w.biz, w.other} {
		if err := g.Seed(ctx, w.d.Owner, b); err != nil {
			t.Fatal(err)
		}
	}
	tok, hash := auth.NewDeviceToken()
	w.deviceToken = tok
	if _, err := w.d.Owner.Exec(ctx, `update devices set token_hash = $2 where business_id = $1`, w.biz, hash); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.New(tenant.New(w.d.App), w.sender, nil, auth.Config{
		Secret: []byte(strings.Repeat("s", 32)), Argon: auth.TestArgon, Now: w.clk.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	syncSvc := coresync.New(tenant.New(w.d.App), nil)
	registerSyncEntities(syncSvc)
	devSvc := devices.New(tenant.New(w.d.App), svc, syncSvc)
	if w.found, err = newFoundation(tenant.New(w.d.App), slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	registerQrOrderSync(syncSvc, w.found.Modules)
	registerDeviceRolesSync(syncSvc, w.found.Modules)
	hubCtx, stopHub := context.WithCancel(ctx)
	t.Cleanup(stopHub)
	w.devices = devSvc
	w.hub = stream.NewHub(nil)
	hubReady := make(chan struct{})
	go w.hub.Listen(hubCtx, func(ctx context.Context) (*pgx.Conn, error) { return pgx.Connect(ctx, w.d.URL) }, hubReady)
	<-hubReady
	w.srv = httptest.NewServer(apihttp.New(apihttp.Deps{
		Log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
		Roles:           devSvc,
		Stream:          w.hub,
		Auth:            svc,
		Catalog:         catalog.New(tenant.New(w.d.App)),
		Sync:            syncSvc,
		Staff:           staff.New(tenant.New(w.d.App)).WithArgon(auth.TestArgon),
		Settings:        platform.NewSettings(tenant.New(w.d.App)),
		Onboarding:      platform.NewOnboarding(tenant.New(w.d.App), w.clk.Now),
		Audit:           platform.NewAudit(tenant.New(w.d.App)),
		SignIns:         platform.NewSignIns(tenant.New(w.d.App)),
		Exports:         platform.NewExports(ctx, tenant.New(w.d.App), platform.ExportOptions{Now: w.clk.Now}),
		Support:         platform.NewSupport(tenant.New(w.d.App), platform.SupportOptions{Now: w.clk.Now}),
		PaymentMethods:  payments.New(tenant.New(w.d.App)),
		DiscountPresets: sales.NewPresets(tenant.New(w.d.App)),
		Devices:         devSvc,
		Outlets:         devSvc,
		Tenancy:         tenancy.New(tenant.New(w.d.App), tenancyapi.DefaultLimits()),
		Modules:         w.found.Modules,
		Tally:           dailytally.NewService(tenant.New(w.d.App), w.found.Modules, platform.Business{}, w.clk.Now),
		Reports:         reports.New(tenant.New(w.d.App), platform.Business{}),
		Stock:           stock.New(tenant.New(w.d.App)),
		Marketplace:     marketplace.NewService(tenant.New(w.d.App), w.found.Modules, platform.Business{}, stock.Marketplace{}, marketplace.Options{}),
		ClientIPHeader:  "CF-Connecting-IP", // staging: Cloudflare, then Traefik
		ProxyHops:       1,                  // the tests stand in for one proxy: the caller's address is the last X-Forwarded-For
		Idempotency:     &db.IdempotencyStore{Pool: w.d.App},
	}))
	t.Cleanup(w.srv.Close)
	return w
}

// browser is an HTTP client with a cookie jar, like the admin web app.
type browser struct {
	t    *testing.T
	w    *authWorld
	c    *http.Client
	csrf string
}

func (w *authWorld) newBrowser(t *testing.T) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, w: w, c: &http.Client{Jar: jar}}
}

func (b *browser) send(method, path, body string, hdr ...string) (*http.Response, map[string]any) {
	b.t.Helper()
	req, err := http.NewRequest(method, b.w.srv.URL+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func (b *browser) want(resp *http.Response, got map[string]any, status int, code string) {
	b.t.Helper()
	if resp.StatusCode != status {
		b.t.Fatalf("status = %d, want %d (%v)", resp.StatusCode, status, got)
	}
	if code != "" && got["code"] != code {
		b.t.Fatalf("code = %v, want %s (%v)", got["code"], code, got)
	}
}

// signUp registers an account through the API and leaves the browser signed in.
func (b *browser) signUp(phone, password string) uuid.UUID {
	b.t.Helper()
	resp, out := b.send("POST", "/v1/auth/register", `{"full_name":"Budi Santoso","phone":"`+phone+`","password":"`+password+`"}`)
	b.want(resp, out, 201, "")
	c, _ := auth.ParseLogin(phone)
	code, ok := b.w.sender.Last(c, auth.PurposeVerifyContact)
	if !ok {
		b.t.Fatal("no code sent")
	}
	resp, out = b.send("POST", "/v1/auth/otp/verify", `{"login":"`+phone+`","code":"`+code+`"}`)
	b.want(resp, out, 204, "")
	resp, out = b.send("GET", "/v1/auth/session", "")
	b.want(resp, out, 200, "")
	b.csrf, _ = out["csrf_token"].(string)
	id, err := uuid.Parse(out["user"].(map[string]any)["id"].(string))
	if err != nil {
		b.t.Fatal(err)
	}
	return id
}

func (w *authWorld) member(t *testing.T, biz, user uuid.UUID, role string) {
	t.Helper()
	_, err := w.d.Owner.Exec(context.Background(), `insert into memberships (id, business_id, user_id, display_name, role, permissions_remove)
		values (gen_random_uuid(), $1, $2, 'x', $3, '{}')`, biz, user, role)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCatalogOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	hdr := func(extra ...string) []string {
		return append([]string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", uuid.NewString()}, extra...)
	}

	catID, pid, vid := uuid.NewString(), uuid.NewString(), uuid.NewString()
	r, o := owner.send("POST", "/v1/categories", `{"id":"`+catID+`","name":"Minuman"}`, hdr()...)
	owner.want(r, o, 201, "")
	if o["name"] != "Minuman" || o["archived"] != false {
		t.Fatalf("category: %v", o)
	}

	key := uuid.NewString()
	body := `{"id":"` + pid + `","name":"Es Teh Manis","price":6000,"category_id":"` + catID + `"}`
	r, o = owner.send("POST", "/v1/products", body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", key)
	owner.want(r, o, 201, "")
	etag := r.Header.Get("ETag")
	if etag == "" || o["name"] != "Es Teh Manis" {
		t.Fatalf("create: etag %q %v", etag, o)
	}
	variants := o["variants"].([]any)
	if v := variants[0].(map[string]any); v["price"] != float64(6000) || v["is_default"] != true || v["sku"] == "" {
		t.Fatalf("variant: %v", v)
	}
	// The same Idempotency-Key replays the stored answer instead of failing with id_taken.
	r, o = owner.send("POST", "/v1/products", body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", key)
	owner.want(r, o, 201, "")

	t.Run("bad input is a 422 problem, a duplicate id a 409", func(t *testing.T) {
		r, o := owner.send("POST", "/v1/products", `{"id":"`+uuid.NewString()+`","name":"x","price":-1}`, hdr()...)
		owner.want(r, o, 422, "validation_failed")
		r, o = owner.send("POST", "/v1/products", `{"id":"`+pid+`","name":"Lagi","price":1}`, hdr()...)
		owner.want(r, o, 409, "id_taken")
		r, o = owner.send("POST", "/v1/products", `{"id":"`+uuid.NewString()+`","name":"x","price":"100"}`, hdr()...)
		owner.want(r, o, 400, "")
	})

	t.Run("PATCH honours If-Match and null versus absent", func(t *testing.T) {
		r, o := owner.send("PATCH", "/v1/products/"+pid, `{"name":"Es Teh"}`, hdr("If-Match", `"stale"`)...)
		owner.want(r, o, 412, "precondition_failed")
		r, o = owner.send("PATCH", "/v1/products/"+pid, `{"name":"Es Teh","category_id":null}`, hdr("If-Match", etag)...)
		owner.want(r, o, 200, "")
		if o["name"] != "Es Teh" || o["category_id"] != nil || r.Header.Get("ETag") == etag {
			t.Fatalf("patch: %v", o)
		}
		r, o = owner.send("PATCH", "/v1/products/"+pid, `{"archived":null}`, hdr()...)
		owner.want(r, o, 200, "")
		if o["archived"] != false {
			t.Fatalf("null archived changed the product: %v", o)
		}
	})

	t.Run("variants", func(t *testing.T) {
		r, o := owner.send("POST", "/v1/products/"+pid+"/variants", `{"id":"`+vid+`","name":"Jumbo","price":9000}`, hdr()...)
		owner.want(r, o, 201, "")
		vs := o["variants"].([]any)
		if len(vs) != 2 {
			t.Fatalf("variants: %v", vs)
		}
		defID := vs[0].(map[string]any)["id"].(string)
		r, o = owner.send("PATCH", "/v1/products/"+pid+"/variants/"+vid, `{"price":9500,"cost":null}`, hdr()...)
		owner.want(r, o, 200, "")
		r, o = owner.send("PATCH", "/v1/products/"+pid+"/variants/"+defID, `{"archived":true}`, hdr()...)
		owner.want(r, o, 200, "")
		r, o = owner.send("PATCH", "/v1/products/"+pid+"/variants/"+vid, `{"archived":true}`, hdr()...)
		owner.want(r, o, 422, "last_active_variant")
	})

	t.Run("listing and lookup", func(t *testing.T) {
		r, o := owner.send("GET", "/v1/products?q=Es+Teh&limit=1", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		items := o["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != pid {
			t.Fatalf("list: %v", o)
		}
		if _, ok := o["next_cursor"]; !ok {
			t.Error("next_cursor must be present (null on the last page)")
		}
		r, o = owner.send("GET", "/v1/products/"+pid, "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		if r.Header.Get("ETag") == "" {
			t.Error("GET must send the ETag")
		}
		r, o = owner.send("GET", "/v1/products/"+uuid.NewString(), "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 404, "not_found")
		r, o = owner.send("GET", "/v1/categories", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
	})

	t.Run("who may do what", func(t *testing.T) {
		cashier := w.newBrowser(t)
		w.member(t, w.biz, cashier.signUp("082222222222", "rahasia-kasir"), "cashier")
		ch := []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", cashier.csrf, "Idempotency-Key", uuid.NewString()}
		r, o := cashier.send("GET", "/v1/products?q=Es+Teh", "", ch...)
		cashier.want(r, o, 200, "")
		r, o = cashier.send("POST", "/v1/products", `{"id":"`+uuid.NewString()+`","name":"x","price":1}`, ch...)
		cashier.want(r, o, 403, "forbidden")
		r, o = cashier.send("PATCH", "/v1/products/"+pid, `{"name":"hack"}`, ch...)
		cashier.want(r, o, 403, "forbidden")
		r, o = cashier.send("PATCH", "/v1/categories/"+catID, `{"name":"hack"}`, ch...)
		cashier.want(r, o, 403, "forbidden")

		// A paired device reads the catalog but cannot change it.
		d := w.newBrowser(t)
		bearer := []string{"Authorization", "Bearer " + w.deviceToken, "X-Business-Id", w.biz.String()}
		r, o = d.send("GET", "/v1/products?q=Es+Teh", "", bearer...)
		d.want(r, o, 200, "")
		r, o = d.send("POST", "/v1/products", `{}`, append(bearer, "Idempotency-Key", uuid.NewString())...)
		d.want(r, o, 403, "wrong_credential_kind")
	})

	t.Run("another business sees nothing of it", func(t *testing.T) {
		other := w.newBrowser(t)
		w.member(t, w.other, other.signUp("083333333333", "rahasia-lain"), "owner")
		r, o := other.send("GET", "/v1/products/"+pid, "", "X-Business-Id", w.other.String())
		other.want(r, o, 404, "not_found")
		r, o = other.send("GET", "/v1/products?q=Es+Teh", "", "X-Business-Id", w.other.String())
		other.want(r, o, 200, "")
		if n := len(o["items"].([]any)); n != 0 {
			t.Fatalf("other business lists %d of our products", n)
		}
	})
}
