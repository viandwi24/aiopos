//go:build integration

package http_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	apihttp "pos/api/internal/http"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/dbtest"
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
}

func newAuthWorld(t *testing.T) *authWorld {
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
	w.srv = httptest.NewServer(apihttp.New(apihttp.Deps{
		Log:                slog.New(slog.NewTextHandler(io.Discard, nil)),
		API:                gen.Unimplemented{}, // an operation that gets past the guard answers 501
		Auth:               svc,
		CORSAllowedOrigins: []string{"https://admin.test"},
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
	user := out["user"].(map[string]any)
	id, err := uuid.Parse(user["id"].(string))
	if err != nil {
		b.t.Fatal(err)
	}
	return id
}

func (w *authWorld) member(t *testing.T, biz, user uuid.UUID, role string, remove ...string) {
	t.Helper()
	if remove == nil {
		remove = []string{}
	}
	_, err := w.d.Owner.Exec(context.Background(), `insert into memberships (id, business_id, user_id, display_name, role, permissions_remove)
		values (gen_random_uuid(), $1, $2, 'x', $3, $4)`, biz, user, role, remove)
	if err != nil {
		t.Fatal(err)
	}
}

func (b *browser) cookie(name string) *http.Cookie {
	u, _ := url.Parse(b.w.srv.URL)
	for _, c := range b.c.Jar.Cookies(u) {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestAuthOverHTTP(t *testing.T) {
	w := newAuthWorld(t)
	owner := w.newBrowser(t)
	ownerID := owner.signUp("081111111111", "rahasia-owner")
	w.member(t, w.biz, ownerID, "owner")

	if c := owner.cookie("session"); c == nil {
		t.Fatal("no session cookie")
	}

	t.Run("no credential is 401, public needs none", func(t *testing.T) {
		anon := w.newBrowser(t)
		r, o := anon.send("GET", "/v1/products", "", "X-Business-Id", w.biz.String())
		anon.want(r, o, 401, "")
		r, o = anon.send("GET", "/v1/auth/session", "")
		anon.want(r, o, 401, "")
		r, _ = anon.send("POST", "/v1/auth/login", `{"login":"081111111111","password":"salah-salah"}`)
		if r.StatusCode != 401 {
			t.Fatalf("wrong password: %d", r.StatusCode)
		}
	})

	t.Run("a cookie session must send the CSRF token to change data", func(t *testing.T) {
		r, o := owner.send("POST", "/v1/products", `{}`, "X-Business-Id", w.biz.String(), "Idempotency-Key", uuid.NewString())
		owner.want(r, o, 403, "csrf_invalid")
		r, o = owner.send("POST", "/v1/products", `{}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", "bogus", "Idempotency-Key", uuid.NewString())
		owner.want(r, o, 403, "csrf_invalid")
		// Reading needs no token.
		r, o = owner.send("GET", "/v1/products", "", "X-Business-Id", w.biz.String())
		if r.StatusCode != 501 {
			t.Fatalf("owner read: %d %v", r.StatusCode, o)
		}
	})

	t.Run("the business comes from a membership, never from the caller's say-so", func(t *testing.T) {
		r, o := owner.send("GET", "/v1/products", "")
		owner.want(r, o, 400, "")
		r, o = owner.send("GET", "/v1/products", "", "X-Business-Id", w.other.String())
		owner.want(r, o, 403, "not_a_member")
		r, o = owner.send("GET", "/v1/products", "", "X-Business-Id", uuid.NewString())
		owner.want(r, o, 403, "not_a_member")
	})

	t.Run("permissions decide", func(t *testing.T) {
		cashier := w.newBrowser(t)
		id := cashier.signUp("082222222222", "rahasia-kasir")
		w.member(t, w.biz, id, "cashier")
		hdr := []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", cashier.csrf, "Idempotency-Key", uuid.NewString()}
		r, o := cashier.send("POST", "/v1/products", `{}`, hdr...)
		cashier.want(r, o, 403, "forbidden")
		r, o = cashier.send("GET", "/v1/staff", "", hdr...)
		cashier.want(r, o, 403, "forbidden")
		r, o = cashier.send("GET", "/v1/products", "", hdr...) // membership is enough to read
		if r.StatusCode != 501 {
			t.Fatalf("cashier read: %d %v", r.StatusCode, o)
		}
		// A permission removed from the membership is gone even if the role has it.
		mgr := w.newBrowser(t)
		mid := mgr.signUp("083333333333", "rahasia-manager")
		w.member(t, w.biz, mid, "manager", "catalog.manage")
		r, o = mgr.send("POST", "/v1/products", `{}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", mgr.csrf, "Idempotency-Key", uuid.NewString())
		mgr.want(r, o, 403, "forbidden")
		r, o = mgr.send("GET", "/v1/reports/sales-summary", "", "X-Business-Id", w.biz.String())
		if r.StatusCode == 403 || r.StatusCode == 401 {
			t.Fatalf("manager report: %d %v", r.StatusCode, o)
		}
	})

	t.Run("owner passes the guard", func(t *testing.T) {
		r, o := owner.send("POST", "/v1/products", `{}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", uuid.NewString())
		if r.StatusCode == 401 || r.StatusCode == 403 {
			t.Fatalf("owner refused: %d %v", r.StatusCode, o)
		}
	})

	t.Run("device tokens and sessions are not interchangeable", func(t *testing.T) {
		d := w.newBrowser(t)
		bearer := []string{"Authorization", "Bearer " + w.deviceToken, "X-Business-Id", w.biz.String(), "Idempotency-Key", uuid.NewString()}
		r, o := d.send("POST", "/v1/products", `{}`, bearer...)
		d.want(r, o, 403, "wrong_credential_kind")
		r, o = d.send("GET", "/v1/products", "", bearer...)
		if r.StatusCode != 501 {
			t.Fatalf("device read: %d %v", r.StatusCode, o)
		}
		r, o = d.send("POST", "/v1/sync/push", `{}`, bearer...)
		if r.StatusCode == 401 || r.StatusCode == 403 {
			t.Fatalf("device push refused: %d %v", r.StatusCode, o)
		}
		r, o = d.send("GET", "/v1/products", "", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", w.other.String())
		d.want(r, o, 403, "not_a_member")
		r, o = d.send("GET", "/v1/products", "", "Authorization", "Bearer pdv_nope", "X-Business-Id", w.biz.String())
		d.want(r, o, 401, "device_token_invalid")
		// A signed-in browser cannot call device operations.
		r, o = owner.send("POST", "/v1/sync/push", `{}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", uuid.NewString())
		owner.want(r, o, 403, "wrong_credential_kind")
	})

	t.Run("a revoked device stops at once", func(t *testing.T) {
		if _, err := w.d.Owner.Exec(context.Background(), `update devices set revoked_at = now() where business_id = $1`, w.biz); err != nil {
			t.Fatal(err)
		}
		r, o := w.newBrowser(t).send("GET", "/v1/products", "", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", w.biz.String())
		if r.StatusCode != 401 {
			t.Fatalf("revoked device: %d %v", r.StatusCode, o)
		}
	})

	t.Run("sensitive operations need a recent password", func(t *testing.T) {
		hdr := []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", uuid.NewString()}
		r, o := owner.send("POST", "/v1/staff", `{}`, hdr...)
		if r.StatusCode == 401 || r.StatusCode == 403 {
			t.Fatalf("fresh session: %d %v", r.StatusCode, o)
		}
		w.clk.t = w.clk.t.Add(20 * time.Minute)
		r, o = owner.send("POST", "/v1/staff", `{}`, hdr...)
		owner.want(r, o, 403, "reauth_required")
		r, o = owner.send("POST", "/v1/auth/reauth", `{"password":"salah-salah"}`, "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 401, "invalid_credentials")
		r, o = owner.send("POST", "/v1/auth/reauth", `{"password":"rahasia-owner"}`, "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		r, o = owner.send("POST", "/v1/staff", `{}`, hdr...)
		if r.StatusCode == 401 || r.StatusCode == 403 {
			t.Fatalf("after reauth: %d %v", r.StatusCode, o)
		}
	})

	t.Run("changing settings needs a recent password", func(t *testing.T) {
		hdr := []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", uuid.NewString()}
		body := `{"tax_rate_bp":1100}`
		r, o := owner.send("PATCH", "/v1/settings", body, hdr...)
		if r.StatusCode == 401 || r.StatusCode == 403 {
			t.Fatalf("fresh password: %d %v", r.StatusCode, o)
		}
		w.clk.t = w.clk.t.Add(20 * time.Minute)
		r, o = owner.send("PATCH", "/v1/settings", body, hdr...)
		owner.want(r, o, 403, "reauth_required")
		r, o = owner.send("POST", "/v1/auth/reauth", `{"password":"rahasia-owner"}`, "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		r, o = owner.send("PATCH", "/v1/settings", body, hdr...)
		if r.StatusCode == 401 || r.StatusCode == 403 {
			t.Fatalf("after reauth: %d %v", r.StatusCode, o)
		}
	})

	t.Run("session info lists the businesses", func(t *testing.T) {
		r, o := owner.send("GET", "/v1/auth/session", "")
		owner.want(r, o, 200, "")
		bs, _ := o["businesses"].([]any)
		if len(bs) != 1 {
			t.Fatalf("businesses = %v", o["businesses"])
		}
		if r.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("session info must not be cached")
		}
	})

	t.Run("cookies are hardened and logout ends the session", func(t *testing.T) {
		r, _ := owner.send("POST", "/v1/auth/login", `{"login":"081111111111","password":"rahasia-owner"}`)
		if r.StatusCode != 204 {
			t.Fatalf("login: %d", r.StatusCode)
		}
		var sess *http.Cookie
		for _, c := range r.Cookies() {
			if c.Name == "session" {
				sess = c
			}
			if c.Name == "csrf_token" && c.HttpOnly {
				t.Errorf("csrf cookie must be readable by the web app")
			}
		}
		if sess == nil || !sess.HttpOnly || sess.SameSite != http.SameSiteLaxMode || sess.MaxAge <= 0 {
			t.Fatalf("session cookie: %+v", sess)
		}
		_, o := owner.send("GET", "/v1/auth/session", "")
		owner.csrf, _ = o["csrf_token"].(string)
		r, o = owner.send("POST", "/v1/auth/logout", "", "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		r, o = owner.send("GET", "/v1/auth/session", "")
		owner.want(r, o, 401, "")
	})
}

// A preflight carries no cookie and no token, so it must be answered before the route policy and
// the session check, for a public route and for a protected one.
func TestPreflightPassesBeforeAuth(t *testing.T) {
	w := newAuthWorld(t)
	for _, path := range []string{"/v1/auth/login", "/v1/sync/pull", "/v1/categories"} {
		req, err := http.NewRequest(http.MethodOptions, w.srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", "https://admin.test")
		req.Header.Set("Access-Control-Request-Method", "POST")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "https://admin.test" {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, resp.Header)
		}
	}
}
