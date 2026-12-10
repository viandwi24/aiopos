//go:build integration

package main

// Sign-up to a working business over HTTP (issue #19, CORE-01..03): real auth, real tenancy and
// devices, real Postgres. Sign-up through OTP, creating the business, its first outlet, the preset,
// the owner's tablet as K1, and the checks that one account's businesses never mix.

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/platform"
	"pos/api/internal/core/tenancy"
	tenancyapi "pos/api/internal/core/tenancy/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
)

// biz is a request for a new business, with the ids the client picks.
type newBiz struct {
	id, outlet uuid.UUID
	code, kind string
}

func (n newBiz) body(extra string) string {
	return fmt.Sprintf(`{"id":%q,"name":"Kopi Senja","business_type":%q,%s"outlet":{"id":%q,"name":"Senja Pusat","code":%q}}`,
		n.id, n.kind, extra, n.outlet, n.code)
}

func freshBiz(kind string) newBiz {
	return newBiz{id: uuid.New(), outlet: uuid.New(), code: "SNJ", kind: kind}
}

// create posts a business with the account session only: no business is chosen yet.
func (b *browser) create(n newBiz, key string, extra string) (*http.Response, map[string]any) {
	return b.send("POST", "/v1/businesses", n.body(extra), "X-CSRF-Token", b.csrf, "Idempotency-Key", key)
}

func (b *browser) asOwner(biz uuid.UUID, method, path, body string, extra ...string) (*http.Response, map[string]any) {
	h := append([]string{"X-Business-Id", biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString()}, extra...)
	return b.send(method, path, body, h...)
}

func (w *authWorld) count(t *testing.T, q string, args ...any) (n int) {
	t.Helper()
	if err := w.d.Owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSignUpToFirstDevice(t *testing.T) {
	w := newCatalogWorld(t)
	acct := w.newBrowser(t)
	uid := acct.signUp("081200000001", "rahasia-baru") // a session exists only after the OTP code
	n := freshBiz("fnb")
	key := uuid.NewString()

	r, o := acct.create(n, key, `"timezone":"Asia/Makassar",`)
	acct.want(r, o, 201, "")
	if o["id"] != n.id.String() || o["role"] != "owner" || o["plan"] != "free" || o["preset"] != "fnb" ||
		o["business_type"] != "fnb" || o["timezone"] != "Asia/Makassar" {
		t.Fatalf("business = %v", o)
	}
	if ou, _ := o["outlet"].(map[string]any); ou["id"] != n.outlet.String() || ou["code"] != "SNJ" || ou["name"] != "Senja Pusat" {
		t.Fatalf("outlet = %v", o["outlet"])
	}

	t.Run("everything is written together", func(t *testing.T) {
		if got := w.count(t, `select count(*) from businesses where id = $1 and created_by = $2 and plan = 'free'`, n.id, uid); got != 1 {
			t.Errorf("businesses = %d", got)
		}
		if got := w.count(t, `select count(*) from business_settings where business_id = $1 and preset = 'fnb'`, n.id); got != 1 {
			t.Errorf("settings = %d", got)
		}
		if got := w.count(t, `select count(*) from outlets where business_id = $1 and id = $2 and code = 'SNJ'`, n.id, n.outlet); got != 1 {
			t.Errorf("outlets = %d", got)
		}
		if got := w.count(t, `select count(*) from memberships where business_id = $1 and user_id = $2 and role = 'owner' and all_outlets and status = 'active'`, n.id, uid); got != 1 {
			t.Errorf("owner memberships = %d", got)
		}
		if got := w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'business.created' and actor_user_id = $2`, n.id, uid); got != 1 {
			t.Errorf("audit rows = %d", got)
		}
		if got := w.count(t, `select count(*) from outbox_events where business_id = $1 and type = 'business.created'`, n.id); got != 1 {
			t.Errorf("events = %d", got)
		}
		if tenancy.SettingsEntity != platform.SettingsEntity {
			t.Errorf("tenancy and platform disagree on the settings entity name")
		}
	})

	t.Run("the same request again is the same answer, not a second business", func(t *testing.T) {
		r2, o2 := acct.create(n, key, `"timezone":"Asia/Makassar",`)
		acct.want(r2, o2, 201, "")
		if o2["id"] != o["id"] || o2["preset"] != "fnb" {
			t.Fatalf("resend = %v", o2)
		}
		if got := w.count(t, `select count(*) from businesses where created_by = $1`, uid); got != 1 {
			t.Fatalf("businesses after the resend = %d", got)
		}
		// Another key for an id that exists is a conflict, and it says so by code.
		r3, o3 := acct.create(n, uuid.NewString(), `"timezone":"Asia/Makassar",`)
		acct.want(r3, o3, 409, "business_exists")
		// So is another account asking for that id; nothing about the business is revealed.
		other := w.newBrowser(t)
		other.signUp("081200000002", "rahasia-baru")
		r4, o4 := other.create(n, uuid.NewString(), "")
		other.want(r4, o4, 409, "business_exists")
		if strings.Contains(fmt.Sprint(o4), "Kopi Senja") {
			t.Fatalf("the answer leaks the business: %v", o4)
		}
	})

	t.Run("it is in the list and the session", func(t *testing.T) {
		r, o := acct.send("GET", "/v1/businesses", "")
		acct.want(r, o, 200, "")
		items := o["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != n.id.String() || items[0].(map[string]any)["preset"] != "fnb" {
			t.Fatalf("list = %v", items)
		}
		r, o = acct.send("GET", "/v1/auth/session", "")
		acct.want(r, o, 200, "")
		if bs := o["businesses"].([]any); len(bs) != 1 || bs[0].(map[string]any)["id"] != n.id.String() {
			t.Fatalf("session businesses = %v", bs)
		}
	})

	t.Run("the owner's tablet becomes K1 once and starts from an empty catalog", func(t *testing.T) {
		enroll := `{"outlet_id":"` + n.outlet.String() + `","platform":"web","name":"Tablet kasir","app_version":"0.1.0"}`
		key := uuid.NewString()
		r, o := acct.send("POST", "/v1/devices/enroll", enroll, "X-Business-Id", n.id.String(), "X-CSRF-Token", acct.csrf, "Idempotency-Key", key)
		acct.want(r, o, 201, "")
		token, _ := o["device_token"].(string)
		if !strings.HasPrefix(token, "pdv_") || o["device_code"] != "K1" || o["outlet_code"] != "SNJ" || o["business_id"] != n.id.String() ||
			r.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("enroll = %v (cache %q)", o, r.Header.Get("Cache-Control"))
		}
		if got := w.count(t, `select count(*) from cash_drawers where device_id = $1`, o["device_id"]); got != 1 {
			t.Errorf("cash drawers = %d", got)
		}
		if got := w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'device.pair' and data->>'self_enrolled' = 'true'`, n.id); got != 1 {
			t.Errorf("device.pair audit = %d", got)
		}
		// The token is shown once: not in the idempotency store, not in the audit trail, not in clear.
		if got := w.count(t, `select count(*) from idempotency_keys where convert_from(response_body, 'UTF8') like '%' || $1 || '%'`, token); got != 0 {
			t.Errorf("token kept by the idempotency store (%d rows)", got)
		}
		if got := w.count(t, `select count(*) from audit_log where data::text like '%' || $1 || '%'`, token); got != 0 {
			t.Errorf("token in the audit trail (%d rows)", got)
		}
		if got := w.count(t, `select count(*) from devices where token_hash = $1`, token); got != 0 {
			t.Errorf("token stored in clear")
		}

		// A second try for the same outlet is refused, even with the same key (nothing was stored).
		r, o = acct.send("POST", "/v1/devices/enroll", enroll, "X-Business-Id", n.id.String(), "X-CSRF-Token", acct.csrf, "Idempotency-Key", key)
		acct.want(r, o, 409, "enroll_not_first")
		if got := w.count(t, `select count(*) from devices where outlet_id = $1`, n.outlet); got != 1 {
			t.Errorf("devices = %d", got)
		}

		// The tablet bootstraps: its settings carry the preset, and there is no catalog yet.
		r, o = w.newBrowser(t).send("GET", "/v1/sync/bootstrap", "", "Authorization", "Bearer "+token, "X-Business-Id", n.id.String())
		acct.want(r, o, 200, "")
		sawSettings := false
		for _, e := range o["entities"].([]any) {
			c := e.(map[string]any)
			switch c["entity"] {
			case "category", "product", "variant":
				t.Errorf("a new business has no %s yet: %v", c["entity"], c)
			case platform.SettingsEntity:
				sawSettings = true
				if d, _ := c["data"].(map[string]any); d["preset"] != "fnb" || d["timezone"] != "Asia/Makassar" {
					t.Errorf("settings = %v", d)
				}
			}
		}
		if !sawSettings {
			t.Error("the settings did not reach the tablet")
		}
	})
}

func TestCreateBusinessValidationAndAtomicity(t *testing.T) {
	w := newCatalogWorld(t)
	acct := w.newBrowser(t)
	acct.signUp("081200000011", "rahasia-baru")
	ctx := context.Background()
	empty := func(id uuid.UUID) {
		t.Helper()
		for _, q := range []string{
			`select count(*) from businesses where id = $1`,
			`select count(*) from business_settings where business_id = $1`,
			`select count(*) from outlets where business_id = $1`,
			`select count(*) from memberships where business_id = $1`,
			`select count(*) from audit_log where business_id = $1`,
			`select count(*) from outbox_events where business_id = $1`,
		} {
			if got := w.count(t, q, id); got != 0 {
				t.Fatalf("%s = %d, want 0", q, got)
			}
		}
	}

	t.Run("the first outlet code is 2 to 5 capital letters", func(t *testing.T) {
		for _, code := range []string{"K", "ABCDEF", "kmg", "KM1"} { // an empty code is filled by the server (TestReducedSignUp...)
			n := freshBiz("retail")
			n.code = code
			r, o := acct.create(n, uuid.NewString(), "")
			acct.want(r, o, 422, "validation_failed")
			if !strings.Contains(fmt.Sprint(o["errors"]), "outlet.code") {
				t.Errorf("code %q: the field is not named: %v", code, o["errors"])
			}
			empty(n.id)
		}
	})

	t.Run("an unknown zone names the field", func(t *testing.T) {
		for _, tz := range []string{"Mars/Olympus", "Local", "jakarta"} {
			n := freshBiz("retail")
			r, o := acct.create(n, uuid.NewString(), `"timezone":"`+tz+`",`)
			acct.want(r, o, 422, "validation_failed")
			if !strings.Contains(fmt.Sprint(o["errors"]), "timezone") {
				t.Errorf("zone %q: the field is not named: %v", tz, o["errors"])
			}
			empty(n.id)
		}
		r, o := acct.create(freshBiz("retail"), uuid.NewString(), `"timezone":"Asia/Jayapura",`)
		acct.want(r, o, 201, "") // time/tzdata is in the binary, so a minimal image knows the zones too
	})

	t.Run("a type outside the four is refused", func(t *testing.T) {
		n := freshBiz("spaceship")
		r, o := acct.create(n, uuid.NewString(), "")
		if r.StatusCode != 422 && r.StatusCode != 400 {
			t.Fatalf("status %d %v", r.StatusCode, o)
		}
		empty(n.id)
	})

	t.Run("a failure after the business row leaves nothing behind", func(t *testing.T) {
		for _, q := range []string{
			`create function fail_audit() returns trigger language plpgsql as $$ begin raise exception 'injected'; end $$`,
			`create trigger fail_audit before insert on audit_log for each row when (new.action = 'business.created') execute function fail_audit()`,
		} {
			if _, err := w.d.Owner.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		n := freshBiz("fnb")
		key := uuid.NewString()
		r, o := acct.create(n, key, "")
		if r.StatusCode != 500 {
			t.Fatalf("status %d %v", r.StatusCode, o)
		}
		empty(n.id)
		if _, err := w.d.Owner.Exec(ctx, `drop trigger fail_audit on audit_log; drop function fail_audit()`); err != nil {
			t.Fatal(err)
		}
		// With the fault gone the same request works: the failure was not remembered as an answer.
		r, o = acct.create(n, key, "")
		acct.want(r, o, 201, "")
	})
}

func TestAccountBusinessLimit(t *testing.T) {
	w := newCatalogWorld(t)
	acct := w.newBrowser(t)
	uid := acct.signUp("081200000021", "rahasia-baru")
	limit := tenancyapi.DefaultMaxBusinessesPerAccount

	// Twice the limit at once from one account: exactly `limit` get through.
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[int]int{}
	for i := 0; i < limit+3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n := freshBiz("other")
			r, _ := acct.create(n, uuid.NewString(), "")
			mu.Lock()
			got[r.StatusCode]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if got[201] != limit || got[422] != 3 {
		t.Fatalf("answers = %v, want %d x 201 and 3 x 422", got, limit)
	}
	if n := w.count(t, `select count(*) from businesses where created_by = $1`, uid); n != limit {
		t.Fatalf("businesses = %d, want %d", n, limit)
	}
	r, o := acct.create(freshBiz("other"), uuid.NewString(), "")
	acct.want(r, o, 422, "business_limit")

	// The limit is per account: another account is not held back by this one.
	other := w.newBrowser(t)
	other.signUp("081200000022", "rahasia-baru")
	r, o = other.create(freshBiz("other"), uuid.NewString(), "")
	other.want(r, o, 201, "")
}

func TestTwoBusinessesOfOneAccountDoNotMix(t *testing.T) {
	w := newCatalogWorld(t)
	a, b := w.newBrowser(t), w.newBrowser(t)
	a.signUp("081200000031", "rahasia-baru")
	b.signUp("081200000032", "rahasia-baru")
	one, two, theirs := freshBiz("fnb"), freshBiz("retail"), freshBiz("service")
	two.code = "TKO"
	for _, c := range []struct {
		who *browser
		n   newBiz
	}{{a, one}, {a, two}, {b, theirs}} {
		r, o := c.who.create(c.n, uuid.NewString(), "")
		c.who.want(r, o, 201, "")
	}

	t.Run("the list is the account's own", func(t *testing.T) {
		r, o := a.send("GET", "/v1/businesses", "")
		a.want(r, o, 200, "")
		ids := map[string]string{}
		for _, it := range o["items"].([]any) {
			m := it.(map[string]any)
			ids[m["id"].(string)] = m["preset"].(string)
		}
		if len(ids) != 2 || ids[one.id.String()] != "fnb" || ids[two.id.String()] != "retail" || ids[theirs.id.String()] != "" {
			t.Fatalf("list = %v", ids)
		}
	})

	t.Run("a business of someone else is not reachable by its id", func(t *testing.T) {
		for _, path := range []string{"/v1/products", "/v1/outlets", "/v1/devices"} {
			r, o := a.send("GET", path, "", "X-Business-Id", theirs.id.String())
			a.want(r, o, 403, "")
		}
		r, o := a.asOwner(theirs.id, "PUT", "/v1/settings/preset", `{"preset":"other"}`)
		a.want(r, o, 403, "")
		if got := w.count(t, `select count(*) from business_settings where business_id = $1 and preset = 'service'`, theirs.id); got != 1 {
			t.Fatal("the preset of another business changed")
		}
	})

	t.Run("switching is the header, and data stays where it was made", func(t *testing.T) {
		pid := uuid.NewString()
		r, o := a.asOwner(one.id, "POST", "/v1/products", `{"id":"`+pid+`","name":"Es Teh","price":6000}`)
		a.want(r, o, 201, "")
		r, o = a.send("GET", "/v1/products", "", "X-Business-Id", one.id.String())
		a.want(r, o, 200, "")
		if len(o["items"].([]any)) != 1 {
			t.Fatalf("business one products = %v", o["items"])
		}
		r, o = a.send("GET", "/v1/products", "", "X-Business-Id", two.id.String())
		a.want(r, o, 200, "")
		if len(o["items"].([]any)) != 0 {
			t.Fatalf("business two shows the products of business one: %v", o["items"])
		}
	})

	t.Run("an id in the body does not pick the business", func(t *testing.T) {
		if _, err := w.d.Owner.Exec(context.Background(), `update businesses set plan = 'grow' where id = any($1)`, []uuid.UUID{one.id, two.id}); err != nil {
			t.Fatal(err)
		}
		oid := uuid.NewString()
		r, o := a.asOwner(one.id, "POST", "/v1/outlets", `{"id":"`+oid+`","name":"Cabang","code":"CBG","business_id":"`+two.id.String()+`"}`)
		a.want(r, o, 201, "")
		if w.count(t, `select count(*) from outlets where id = $1 and business_id = $2`, oid, one.id) != 1 ||
			w.count(t, `select count(*) from outlets where business_id = $1`, two.id) != 1 {
			t.Fatal("the outlet landed in the wrong business")
		}
	})
}

func TestPresetChangeTouchesNothingElse(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	owner.signUp("081200000041", "rahasia-baru")
	n := freshBiz("fnb")
	r, o := owner.create(n, uuid.NewString(), "")
	owner.want(r, o, 201, "")
	ctx := context.Background()

	// A tablet, a product, a tax rate and a sale-like row to prove they survive.
	r, o = owner.send("POST", "/v1/devices/enroll", `{"outlet_id":"`+n.outlet.String()+`","platform":"web","name":"Kasir"}`,
		"X-Business-Id", n.id.String(), "X-CSRF-Token", owner.csrf)
	owner.want(r, o, 201, "")
	token := o["device_token"].(string)
	r, o = owner.asOwner(n.id, "POST", "/v1/products", `{"id":"`+uuid.NewString()+`","name":"Kopi","price":15000}`)
	owner.want(r, o, 201, "")
	if _, err := w.d.Owner.Exec(ctx, `update business_settings set tax_rate_bp = 1100, receipt_footer = 'Terima kasih' where business_id = $1`, n.id); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		var s string
		if err := w.d.Owner.QueryRow(ctx, `select
			(select coalesce(string_agg(p::text, '|' order by p.id), '') from products p where p.business_id = $1)
			|| (select coalesce(string_agg(t::text, '|' order by t.id), '') from orders t where t.business_id = $1)
			|| (select tax_rate_bp::text || tax_inclusive::text || service_charge_bp::text || coalesce(receipt_footer, '')
			    from business_settings where business_id = $1)`, n.id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()

	// The tablet pulls from where its bootstrap ended.
	r, o = w.newBrowser(t).send("GET", "/v1/sync/bootstrap", "", "Authorization", "Bearer "+token, "X-Business-Id", n.id.String())
	owner.want(r, o, 200, "")
	cursor := int64(o["cursor"].(float64))

	t.Run("owner only", func(t *testing.T) {
		mgr := w.newBrowser(t)
		w.member(t, n.id, mgr.signUp("081200000042", "rahasia-baru"), "manager")
		r, o := mgr.asOwner(n.id, "PUT", "/v1/settings/preset", `{"preset":"retail"}`)
		mgr.want(r, o, 403, "")
		r, o = owner.asOwner(n.id, "PUT", "/v1/settings/preset", `{"preset":"spaceship"}`)
		owner.want(r, o, 422, "")
	})

	t.Run("change, repeat, and the tablet is told once", func(t *testing.T) {
		r, o := owner.asOwner(n.id, "PUT", "/v1/settings/preset", `{"preset":"retail"}`)
		owner.want(r, o, 200, "")
		if o["preset"] != "retail" {
			t.Fatalf("answer = %v", o)
		}
		if after := snapshot(); after != before {
			t.Fatalf("a preset change touched products, transactions or tax:\n%s\n%s", before, after)
		}
		if w.count(t, `select count(*) from business_settings where business_id = $1 and preset = 'retail'`, n.id) != 1 ||
			w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'settings.preset_changed'`, n.id) != 1 ||
			w.count(t, `select count(*) from outbox_events where business_id = $1 and type = 'settings.changed'`, n.id) != 1 {
			t.Fatal("the change is not in the settings, the audit trail and the events")
		}
		r, o = owner.asOwner(n.id, "PUT", "/v1/settings/preset", `{"preset":"retail"}`)
		owner.want(r, o, 200, "")
		if w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'settings.preset_changed'`, n.id) != 1 {
			t.Fatal("saying the same preset again wrote another audit row")
		}

		r, o = w.newBrowser(t).send("GET", fmt.Sprintf("/v1/sync/pull?cursor=%d", cursor), "", "Authorization", "Bearer "+token, "X-Business-Id", n.id.String())
		owner.want(r, o, 200, "")
		var preset any
		pulled := 0
		for _, c := range o["changes"].([]any) {
			ch := c.(map[string]any)
			if ch["entity"] == platform.SettingsEntity {
				pulled++
				preset = ch["data"].(map[string]any)["preset"]
			}
		}
		if pulled != 1 || preset != "retail" {
			t.Fatalf("the tablet got %d settings changes, preset %v", pulled, preset)
		}
	})
}

func TestExtraOutlets(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	owner.signUp("081200000051", "rahasia-baru")
	n := freshBiz("retail")
	r, o := owner.create(n, uuid.NewString(), "")
	owner.want(r, o, 201, "")
	post := func(code string, key string) (*http.Response, map[string]any) {
		return owner.send("POST", "/v1/outlets", `{"id":"`+uuid.NewString()+`","name":"Cabang","code":"`+code+`"}`,
			"X-Business-Id", n.id.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", key)
	}

	t.Run("the free plan has one outlet", func(t *testing.T) {
		r, o := post("CBG", uuid.NewString())
		owner.want(r, o, 409, "plan_outlet_limit")
		if w.count(t, `select count(*) from outlets where business_id = $1`, n.id) != 1 {
			t.Fatal("an outlet was made over the plan limit")
		}
	})

	if _, err := w.d.Owner.Exec(context.Background(), `update businesses set plan = 'grow' where id = $1`, n.id); err != nil {
		t.Fatal(err)
	}
	t.Run("codes are unique within the business and 2 to 5 capital letters", func(t *testing.T) {
		r, o := post("SNJ", uuid.NewString())
		owner.want(r, o, 409, "outlet_code_taken")
		for _, code := range []string{"X", "ABCDEF", "ab", "A1"} {
			r, o = post(code, uuid.NewString())
			owner.want(r, o, 422, "validation_failed")
		}
		key := uuid.NewString()
		r, o = post("CBG", key)
		owner.want(r, o, 201, "")
		if o["code"] != "CBG" {
			t.Fatalf("outlet = %v", o)
		}
		if w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'outlet.created'`, n.id) != 1 {
			t.Fatal("no audit row for the new outlet")
		}
	})

	t.Run("a manager cannot add outlets", func(t *testing.T) {
		mgr := w.newBrowser(t)
		w.member(t, n.id, mgr.signUp("081200000052", "rahasia-baru"), "manager")
		r, o := mgr.send("POST", "/v1/outlets", `{"id":"`+uuid.NewString()+`","name":"Cabang","code":"ZZZ"}`,
			"X-Business-Id", n.id.String(), "X-CSRF-Token", mgr.csrf, "Idempotency-Key", uuid.NewString())
		mgr.want(r, o, 403, "")
	})
}

func TestEnrollIsOnlyForAnOutletWithoutDevices(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	owner.signUp("081200000061", "rahasia-baru")
	n := freshBiz("service")
	r, o := owner.create(n, uuid.NewString(), "")
	owner.want(r, o, 201, "")
	enroll := func(who *browser, biz, outlet uuid.UUID) (*http.Response, map[string]any) {
		return who.send("POST", "/v1/devices/enroll", `{"outlet_id":"`+outlet.String()+`","platform":"android","name":"Tablet"}`,
			"X-Business-Id", biz.String(), "X-CSRF-Token", who.csrf)
	}

	t.Run("an outlet of another business is not found", func(t *testing.T) {
		other := w.newBrowser(t)
		other.signUp("081200000062", "rahasia-baru")
		n2 := freshBiz("fnb")
		n2.code = "OTH"
		r, o := other.create(n2, uuid.NewString(), "")
		other.want(r, o, 201, "")
		r, o = enroll(owner, n.id, n2.outlet)
		if r.StatusCode != 404 && r.StatusCode != 422 {
			t.Fatalf("status %d %v", r.StatusCode, o)
		}
		if w.count(t, `select count(*) from devices where outlet_id = $1`, n2.outlet) != 0 {
			t.Fatal("a device was enrolled in a business of someone else")
		}
	})

	t.Run("a cashier session cannot enroll", func(t *testing.T) {
		c := w.newBrowser(t)
		w.member(t, n.id, c.signUp("081200000063", "rahasia-baru"), "cashier")
		r, o := enroll(c, n.id, n.outlet)
		c.want(r, o, 403, "")
	})

	t.Run("a manager limited to other outlets cannot enroll here", func(t *testing.T) {
		m := w.newBrowser(t)
		w.member(t, n.id, m.signUp("081200000064", "rahasia-baru"), "manager")
		// all_outlets off and no outlet listed: the scope is empty (issue #143).
		if _, err := w.d.Owner.Exec(context.Background(), `update memberships set all_outlets = false where business_id = $1 and role = 'manager'`, n.id); err != nil {
			t.Fatal(err)
		}
		r, o := enroll(m, n.id, n.outlet)
		m.want(r, o, 403, "outlet_out_of_scope")
		if w.count(t, `select count(*) from devices where outlet_id = $1`, n.outlet) != 0 {
			t.Fatal("a device was enrolled outside the scope")
		}
	})

	t.Run("after a device exists the way in is a pairing code", func(t *testing.T) {
		r, o := enroll(owner, n.id, n.outlet)
		owner.want(r, o, 201, "")
		first := o["device_id"].(string)
		r, o = enroll(owner, n.id, n.outlet)
		owner.want(r, o, 409, "enroll_not_first")
		// The lost-answer case (docs/specs/tenancy.md): the owner revokes the unseen device, then
		// pairs the tablet with a code like any other.
		r, o = owner.asOwner(n.id, "POST", "/v1/devices/"+first+"/revoke", `{}`)
		_ = o
		if r.StatusCode != 204 {
			t.Fatalf("revoke: %d", r.StatusCode)
		}
		r, o = enroll(owner, n.id, n.outlet)
		owner.want(r, o, 201, "") // no active device left
		if o["device_code"] == "K1" {
			t.Fatalf("a revoked K1 must not be reused: %v", o["device_code"])
		}
	})
}

// A second delivery provider is a mock too: the account flow must not depend on which one is plugged
// in, and none of them may be able to make a business without the code having been entered.
type outOfBand struct {
	mu    sync.Mutex
	inbox map[string]string
}

func (o *outOfBand) Send(_ context.Context, to auth.Contact, p auth.Purpose, code string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.inbox == nil {
		o.inbox = map[string]string{}
	}
	o.inbox[to.Value+"/"+string(p)] = code
	return nil
}

func TestOTPProviderContract(t *testing.T) {
	ctx := context.Background()
	phone := "081200000071"
	contact, _ := auth.ParseLogin(phone)
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))

	providers := map[string]struct {
		sender auth.OTPSender
		fixed  string
		code   func(t *testing.T) string
	}{}
	capture := &auth.CaptureSender{}
	oob := &outOfBand{}
	providers["capture"] = struct {
		sender auth.OTPSender
		fixed  string
		code   func(t *testing.T) string
	}{capture, "", func(t *testing.T) string {
		c, ok := capture.Last(contact, auth.PurposeVerifyContact)
		if !ok {
			t.Fatal("capture provider got no code")
		}
		return c
	}}
	providers["out-of-band"] = struct {
		sender auth.OTPSender
		fixed  string
		code   func(t *testing.T) string
	}{oob, "", func(t *testing.T) string {
		oob.mu.Lock()
		defer oob.mu.Unlock()
		c, ok := oob.inbox[contact.Value+"/"+string(auth.PurposeVerifyContact)]
		if !ok {
			t.Fatal("out-of-band provider got no code")
		}
		return c
	}}
	providers["staging-fixed"] = struct {
		sender auth.OTPSender
		fixed  string
		code   func(t *testing.T) string
	}{auth.MockSender{Log: log, Quiet: true}, "654321", func(*testing.T) string { return "654321" }}

	for name, p := range providers {
		t.Run(name, func(t *testing.T) {
			d := dbtest.New(t)
			svc, err := auth.New(tenant.New(d.App), p.sender, nil, auth.Config{Secret: []byte(strings.Repeat("s", 32)), Argon: auth.TestArgon, FixedOTP: p.fixed})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Register(ctx, auth.RegisterInput{FullName: "Budi Santoso", Phone: phone, Password: "rahasia-baru"}); err != nil {
				t.Fatal(err)
			}
			// A wrong code gives no session, and no login works before the contact is verified.
			if _, err := svc.VerifyOTP(ctx, phone, "000000", "ua"); err == nil {
				t.Fatal("a wrong code opened a session")
			}
			if _, err := svc.Login(ctx, phone, "rahasia-baru", "ua"); err == nil {
				t.Fatal("login worked before the OTP was verified")
			}
			sess, err := svc.VerifyOTP(ctx, phone, p.code(t), "ua")
			if err != nil || sess.Token == "" {
				t.Fatalf("verify: %v", err)
			}
			if _, err := svc.VerifyOTP(ctx, phone, p.code(t), "ua"); err == nil {
				t.Fatal("a code worked twice")
			}
		})
	}
	if strings.Contains(logs.String(), "654321") {
		t.Fatalf("staging logs show the code: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "mock otp sent") {
		t.Fatalf("staging logs show no delivery: %s", logs.String())
	}
}

func TestNoBusinessWithoutASession(t *testing.T) {
	w := newCatalogWorld(t)
	anon := w.newBrowser(t)
	n := freshBiz("fnb")
	r, o := anon.send("POST", "/v1/businesses", n.body(""), "Idempotency-Key", uuid.NewString())
	anon.want(r, o, 401, "")
	r, o = anon.send("GET", "/v1/businesses", "")
	anon.want(r, o, 401, "")
	if w.count(t, `select count(*) from businesses where id = $1`, n.id) != 0 {
		t.Fatal("a business exists without a session")
	}
}

func TestOTPRequestDoesNotRevealRegisteredNumbers(t *testing.T) {
	w := newCatalogWorld(t)
	known := w.newBrowser(t)
	known.signUp("081200000081", "rahasia-baru")
	anon := w.newBrowser(t)
	shape := func(phone string) string {
		r, o := anon.send("POST", "/v1/auth/otp/request", `{"login":"`+phone+`"}`)
		keys := ""
		for _, k := range []string{"contact_hint", "expires_in_seconds", "code", "title"} {
			if _, ok := o[k]; ok {
				keys += k + ","
			}
		}
		return fmt.Sprintf("%d %s", r.StatusCode, keys)
	}
	a, b := shape("081200000081"), shape("081299999999")
	if a != b {
		t.Fatalf("a registered number is told apart from an unknown one: %q vs %q", a, b)
	}
}

// The reduced sign-up (name and type only) works, the first outlet is made by the server, and the type decides the
// cashier defaults (docs/specs/tenancy.md CORE-01, CORE-02).
func TestReducedSignUpAndPresetDefaults(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	owner.signUp("081200000051", "rahasia-baru")
	type defaults struct {
		orderTypes, requireShift bool
	}
	for _, c := range []struct {
		kind string
		want defaults
	}{
		{"fnb", defaults{true, true}}, {"retail", defaults{false, false}},
		{"service", defaults{false, false}}, {"other", defaults{false, false}},
	} {
		id := uuid.New()
		body := fmt.Sprintf(`{"id":%q,"name":"Warung Bu Tini","business_type":%q}`, id, c.kind)
		r, o := owner.send("POST", "/v1/businesses", body, "X-CSRF-Token", owner.csrf, "Idempotency-Key", id.String())
		owner.want(r, o, 201, "")
		out, _ := o["outlet"].(map[string]any)
		if out == nil || out["name"] != "Warung Bu Tini" || out["code"] != "WBT" || out["id"] == "" || o["timezone"] != "Asia/Jakarta" {
			t.Fatalf("%s: answer = %v", c.kind, o)
		}
		var got defaults
		if err := w.d.Owner.QueryRow(context.Background(),
			`select order_types_enabled, require_shift from business_settings where business_id = $1`, id).
			Scan(&got.orderTypes, &got.requireShift); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Fatalf("%s: settings = %+v, want %+v", c.kind, got, c.want)
		}
		if w.count(t, `select count(*) from outlets where business_id = $1`, id) != 1 {
			t.Fatalf("%s: want exactly one outlet", c.kind)
		}
		// Sending the same request again answers the same 201 and makes nothing new.
		r, o2 := owner.send("POST", "/v1/businesses", body, "X-CSRF-Token", owner.csrf, "Idempotency-Key", id.String())
		owner.want(r, o2, 201, "")
		if w.count(t, `select count(*) from outlets where business_id = $1`, id) != 1 {
			t.Fatalf("%s: a repeat made another outlet", c.kind)
		}
	}
}
