//go:build integration

package main

// Renaming a business and changing its time zone, editing, archiving and restoring outlets, the
// preset in GET /v1/settings, and devices_not_synced of the sales summary, over HTTP and real Postgres.

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/platform"
)

// pulledSettings pulls from cursor with the device token and returns the "settings" entities.
func (w *authWorld) pulledSettings(t *testing.T, biz uuid.UUID, token string, cursor int64) []map[string]any {
	t.Helper()
	r, o := w.newBrowser(t).send("GET", fmt.Sprintf("/v1/sync/pull?cursor=%d", cursor), "", "Authorization", "Bearer "+token, "X-Business-Id", biz.String())
	if r.StatusCode != 200 {
		t.Fatalf("pull: %d %v", r.StatusCode, o)
	}
	var out []map[string]any
	for _, c := range o["changes"].([]any) {
		ch := c.(map[string]any)
		if ch["entity"] == platform.SettingsEntity {
			out = append(out, ch["data"].(map[string]any))
		}
	}
	return out
}

// ownerWithTablet signs up, creates a business and enrolls the owner's tablet; it returns the
// business request, the device token and the cursor where the tablet's bootstrap ended.
func ownerWithTablet(t *testing.T, w *authWorld, phone, kind string) (*browser, newBiz, string, int64) {
	t.Helper()
	owner := w.newBrowser(t)
	owner.signUp(phone, "rahasia-baru")
	n := freshBiz(kind)
	r, o := owner.create(n, uuid.NewString(), "")
	owner.want(r, o, 201, "")
	r, o = owner.send("POST", "/v1/devices/enroll", `{"outlet_id":"`+n.outlet.String()+`","platform":"web","name":"Kasir"}`,
		"X-Business-Id", n.id.String(), "X-CSRF-Token", owner.csrf)
	owner.want(r, o, 201, "")
	token := o["device_token"].(string)
	r, o = w.newBrowser(t).send("GET", "/v1/sync/bootstrap", "", "Authorization", "Bearer "+token, "X-Business-Id", n.id.String())
	owner.want(r, o, 200, "")
	return owner, n, token, int64(o["cursor"].(float64))
}

func TestBusinessProfileOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner, n, token, cursor := ownerWithTablet(t, w, "081200000061", "fnb")
	patch := func(b *browser, body string) (int, map[string]any) {
		r, o := b.asOwner(n.id, "PATCH", "/v1/settings/business", body)
		return r.StatusCode, o
	}
	audits := func() int {
		return w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'business.updated'`, n.id)
	}

	t.Run("GET /settings carries the preset", func(t *testing.T) {
		r, o := owner.send("GET", "/v1/settings", "", "X-Business-Id", n.id.String())
		owner.want(r, o, 200, "")
		if o["preset"] != "fnb" {
			t.Fatalf("settings preset = %v", o["preset"])
		}
	})

	t.Run("bad values name the field and write nothing", func(t *testing.T) {
		for body, field := range map[string]string{
			`{"timezone":"Mars/Olympus"}`: "timezone", `{"timezone":""}`: "timezone", `{"timezone":"Local"}`: "timezone",
			`{"name":"  "}`: "name", `{"name":"Baru","timezone":"Nowhere"}`: "timezone",
		} {
			code, o := patch(owner, body)
			if code != 422 || o["code"] != "validation_failed" || !hasField(o, field) {
				t.Errorf("%s: %d %v, want 422 naming %s", body, code, o, field)
			}
		}
		if audits() != 0 || w.count(t, `select count(*) from businesses where id = $1 and name = 'Kopi Senja'`, n.id) != 1 {
			t.Fatal("a refused change wrote something")
		}
	})

	t.Run("rename and move the zone, audited and told to the tablet once", func(t *testing.T) {
		code, o := patch(owner, `{"name":"Kopi Fajar","timezone":"Asia/Makassar"}`)
		if code != 200 || o["name"] != "Kopi Fajar" || o["timezone"] != "Asia/Makassar" || o["preset"] != "fnb" ||
			o["role"] != "owner" || o["id"] != n.id.String() {
			t.Fatalf("%d %v", code, o)
		}
		if audits() != 1 || w.count(t, `select count(*) from outbox_events where business_id = $1 and type = 'settings.changed'`, n.id) != 1 {
			t.Fatal("the change is not in the audit trail and the events")
		}
		got := w.pulledSettings(t, n.id, token, cursor)
		if len(got) != 1 || got[0]["timezone"] != "Asia/Makassar" || got[0]["receipt"].(map[string]any)["business_name"] != "Kopi Fajar" {
			t.Fatalf("the tablet pulled %v", got)
		}
		// Only what is sent changes; the same values again write nothing.
		if code, o = patch(owner, `{"name":"Kopi Fajar"}`); code != 200 || o["timezone"] != "Asia/Makassar" {
			t.Fatalf("%d %v", code, o)
		}
		if code, _ = patch(owner, `{}`); code != 200 || audits() != 1 {
			t.Fatalf("an empty or unchanged patch wrote an audit row (%d)", audits())
		}
		r, o := owner.send("GET", "/v1/businesses", "")
		owner.want(r, o, 200, "")
		if b := o["items"].([]any)[0].(map[string]any); b["name"] != "Kopi Fajar" || b["timezone"] != "Asia/Makassar" {
			t.Fatalf("list = %v", b)
		}
	})

	t.Run("owner only, and a stale password is asked again", func(t *testing.T) {
		mgr := w.newBrowser(t)
		w.member(t, n.id, mgr.signUp("081200000062", "rahasia-baru"), "manager")
		if code, o := patch(mgr, `{"name":"Diambil"}`); code != 403 {
			t.Fatalf("a manager renamed the business: %d %v", code, o)
		}
		w.clk.t = w.clk.t.Add(16 * time.Minute)
		if code, o := patch(owner, `{"name":"Kopi Senja"}`); code != 403 || o["code"] != "reauth_required" {
			t.Fatalf("after 16 minutes: %d %v, want 403 reauth_required", code, o)
		}
		r, o := owner.send("POST", "/v1/auth/reauth", `{"password":"rahasia-baru"}`, "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		if code, o := patch(owner, `{"name":"Kopi Senja"}`); code != 200 {
			t.Fatalf("after reauth: %d %v", code, o)
		}
	})
}

func hasField(problem map[string]any, field string) bool {
	errs, _ := problem["errors"].([]any)
	for _, e := range errs {
		if m, _ := e.(map[string]any); m["field"] == field {
			return true
		}
	}
	return false
}

func TestOutletEditArchiveRestore(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner, n, token, cursor := ownerWithTablet(t, w, "081200000071", "retail")
	first := n.outlet.String()
	call := func(b *browser, method, path, body string) (int, map[string]any) {
		r, o := b.asOwner(n.id, method, path, body)
		return r.StatusCode, o
	}
	plan := func(p string) {
		if _, err := w.d.Owner.Exec(ctx, `update businesses set plan = $2 where id = $1`, n.id, p); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("edit name, address and phone; the code stays; the tablet's receipt header follows", func(t *testing.T) {
		code, o := call(owner, "PATCH", "/v1/outlets/"+first, `{"name":"Senja Kemang","address":"Jl. Kemang 1","phone":"021-123","code":"ZZZ"}`)
		if code != 200 || o["name"] != "Senja Kemang" || o["address"] != "Jl. Kemang 1" || o["phone"] != "021-123" || o["code"] != "SNJ" || o["archived_at"] != nil {
			t.Fatalf("%d %v", code, o)
		}
		got := w.pulledSettings(t, n.id, token, cursor)
		if len(got) != 1 {
			t.Fatalf("settings pulled %d times", len(got))
		}
		if rc := got[0]["receipt"].(map[string]any); rc["outlet_name"] != "Senja Kemang" || rc["address"] != "Jl. Kemang 1" || rc["phone"] != "021-123" {
			t.Fatalf("receipt header = %v", rc)
		}
		r, o := owner.send("GET", "/v1/outlets", "", "X-Business-Id", n.id.String())
		owner.want(r, o, 200, "")
		if it := o["items"].([]any)[0].(map[string]any); it["address"] != "Jl. Kemang 1" || it["phone"] != "021-123" {
			t.Fatalf("list = %v", it)
		}
		// An empty text clears; the same values again write nothing.
		if code, o = call(owner, "PATCH", "/v1/outlets/"+first, `{"phone":""}`); code != 200 || o["phone"] != nil || o["address"] != "Jl. Kemang 1" {
			t.Fatalf("clear phone: %d %v", code, o)
		}
		if code, _ = call(owner, "PATCH", "/v1/outlets/"+first, `{"phone":"","name":"Senja Kemang"}`); code != 200 ||
			w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'outlet.updated'`, n.id) != 2 {
			t.Fatal("an unchanged patch wrote an audit row")
		}
		if code, o = call(owner, "PATCH", "/v1/outlets/"+first, `{"name":""}`); code != 422 || !hasField(o, "name") {
			t.Fatalf("empty name: %d %v", code, o)
		}
		if code, _ = call(owner, "PATCH", "/v1/outlets/"+uuid.NewString(), `{"name":"X"}`); code != 404 {
			t.Fatalf("unknown outlet: %d", code)
		}
	})

	t.Run("the last active outlet stays", func(t *testing.T) {
		if code, o := call(owner, "POST", "/v1/outlets/"+first+"/archive", ""); code != 409 || o["code"] != "outlet_last_active" {
			t.Fatalf("%d %v", code, o)
		}
	})

	plan("grow")
	second := uuid.NewString()
	if code, o := call(owner, "POST", "/v1/outlets", `{"id":"`+second+`","name":"Cabang","code":"CBG","address":"Jl. Dua"}`); code != 201 || o["address"] != "Jl. Dua" {
		t.Fatalf("second outlet: %d %v", code, o)
	}

	t.Run("archiving revokes the outlet's devices in the same step", func(t *testing.T) {
		code, o := call(owner, "POST", "/v1/outlets/"+first+"/archive", "")
		if code != 200 || o["archived_at"] == nil || o["id"] != first {
			t.Fatalf("%d %v", code, o)
		}
		if w.count(t, `select count(*) from devices where business_id = $1 and outlet_id = $2 and revoked_at is null`, n.id, n.outlet) != 0 ||
			w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'device.revoke' and data->>'reason' = 'outlet_archived'`, n.id) != 1 ||
			w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'outlet.archived'`, n.id) != 1 {
			t.Fatal("the device is not revoked and audited with the archive")
		}
		r, o := w.newBrowser(t).send("GET", "/v1/sync/pull?cursor=0", "", "Authorization", "Bearer "+token, "X-Business-Id", n.id.String())
		owner.want(r, o, 401, "device_revoked")
		// Again: same answer, nothing new.
		if code, _ := call(owner, "POST", "/v1/outlets/"+first+"/archive", ""); code != 200 ||
			w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'outlet.archived'`, n.id) != 1 {
			t.Fatal("a second archive wrote again")
		}
		if code, o := call(owner, "PATCH", "/v1/outlets/"+first, `{"name":"X"}`); code != 409 || o["code"] != "outlet_archived" {
			t.Fatalf("edit archived: %d %v", code, o)
		}
		// No pairing code for it, it is not listed unless asked for.
		r, o = owner.newCode(n.id, n.outlet)
		if r.StatusCode == 201 {
			t.Fatalf("a pairing code for an archived outlet: %v", o)
		}
		r, o = owner.send("GET", "/v1/outlets", "", "X-Business-Id", n.id.String())
		owner.want(r, o, 200, "")
		if items := o["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != second {
			t.Fatalf("active outlets = %v", items)
		}
		r, o = owner.send("GET", "/v1/outlets?include_archived=true", "", "X-Business-Id", n.id.String())
		owner.want(r, o, 200, "")
		if items := o["items"].([]any); len(items) != 2 {
			t.Fatalf("all outlets = %v", items)
		}
	})

	t.Run("restore follows the plan limit", func(t *testing.T) {
		plan("free")
		if code, o := call(owner, "POST", "/v1/outlets/"+first+"/restore", ""); code != 409 || o["code"] != "plan_outlet_limit" {
			t.Fatalf("free plan restore: %d %v", code, o)
		}
		plan("grow")
		code, o := call(owner, "POST", "/v1/outlets/"+first+"/restore", "")
		if code != 200 || o["archived_at"] != nil {
			t.Fatalf("%d %v", code, o)
		}
		if w.count(t, `select count(*) from devices where outlet_id = $1 and revoked_at is null`, n.outlet) != 0 {
			t.Fatal("restoring brought a revoked device back")
		}
		if code, _ := call(owner, "POST", "/v1/outlets/"+first+"/restore", ""); code != 200 ||
			w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'outlet.restored'`, n.id) != 1 {
			t.Fatal("a second restore wrote again")
		}
	})

	t.Run("owner only, password asked for archive, other businesses not found", func(t *testing.T) {
		mgr := w.newBrowser(t)
		w.member(t, n.id, mgr.signUp("081200000072", "rahasia-baru"), "manager")
		for _, c := range [][3]string{{"PATCH", "/v1/outlets/" + first, `{"name":"X"}`}, {"POST", "/v1/outlets/" + first + "/archive", ""}, {"POST", "/v1/outlets/" + first + "/restore", ""}} {
			if code, o := call(mgr, c[0], c[1], c[2]); code != 403 {
				t.Errorf("manager %s %s: %d %v", c[0], c[1], code, o)
			}
		}
		stranger := w.newBrowser(t)
		stranger.signUp("081200000073", "rahasia-baru")
		theirs := freshBiz("other")
		r, o := stranger.create(theirs, uuid.NewString(), "")
		stranger.want(r, o, 201, "")
		r, o = stranger.asOwner(theirs.id, "PATCH", "/v1/outlets/"+first, `{"name":"Dicuri"}`)
		stranger.want(r, o, 404, "")
		r, o = stranger.asOwner(theirs.id, "POST", "/v1/outlets/"+second+"/archive", "")
		stranger.want(r, o, 404, "")
		w.clk.t = w.clk.t.Add(16 * time.Minute)
		if code, o := call(owner, "POST", "/v1/outlets/"+second+"/archive", ""); code != 403 || o["code"] != "reauth_required" {
			t.Fatalf("archive with a stale password: %d %v", code, o)
		}
	})
}

// devices_not_synced lists the active devices that may still hold sales of the range (CORE-32).
func TestSalesSummaryDevicesNotSynced(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	var tz, label string
	var device uuid.UUID
	if err := w.d.Owner.QueryRow(ctx, `select b.timezone, o.code || '-' || d.code, d.id from businesses b
		join devices d on d.business_id = b.id join outlets o on o.id = d.outlet_id where b.id = $1`, w.biz).Scan(&tz, &label, &device); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(loc).Format("2006-01-02")
	device2 := func(lastPush, paired string, revoked bool) {
		t.Helper()
		q := `update devices set last_push_at = now() + $2::interval, paired_at = now() + $3::interval, revoked_at = case when $4 then now() end where id = $1`
		if _, err := w.d.Owner.Exec(ctx, q, device, lastPush, paired, revoked); err != nil {
			t.Fatal(err)
		}
	}
	listed := func(path string) []any {
		t.Helper()
		r, o := owner.send("GET", path, "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		l, ok := o["devices_not_synced"].([]any)
		if !ok {
			t.Fatalf("devices_not_synced missing or not a list: %v", o["devices_not_synced"])
		}
		return l
	}
	todayQ := "/v1/reports/sales-summary?from=" + today + "&to=" + today

	device2("-1 hour", "-3 days", false)
	if l := listed(todayQ); len(l) != 1 || l[0] != label {
		t.Fatalf("a device silent for an hour: %v, want [%s]", l, label)
	}
	if l := listed(todayQ + "&outlet_id=" + uuid.NewString()); len(l) != 0 {
		t.Fatalf("another outlet lists the device: %v", l)
	}
	device2("-5 minutes", "-3 days", false)
	if l := listed(todayQ); len(l) != 0 {
		t.Fatalf("a device that pushed 5 minutes ago: %v", l)
	}
	device2("-1 hour", "-3 days", true)
	if l := listed(todayQ); len(l) != 0 {
		t.Fatalf("a revoked device: %v", l)
	}
	// A range that ended before the last push is complete; one before pairing has nothing of it.
	device2("-1 hour", "-3 days", false)
	if l := listed("/v1/reports/sales-summary?from=2020-01-10&to=2020-01-10"); len(l) != 0 {
		t.Fatalf("an old range: %v", l)
	}
}
