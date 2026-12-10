//go:build integration

package main

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (w *authWorld) outlet(t *testing.T, biz uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.d.Owner.QueryRow(context.Background(), `select id from outlets where business_id = $1 order by id limit 1`, biz).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// pair sends POST /v1/devices/pair from an address (the last X-Forwarded-For entry).
func (w *authWorld) pair(t *testing.T, ip, code string) (*http.Response, map[string]any) {
	t.Helper()
	return w.newBrowser(t).send("POST", "/v1/devices/pair",
		`{"code":"`+code+`","platform":"web","name":"Tablet kasir depan","app_version":"0.1.0"}`, "X-Forwarded-For", ip)
}

func (b *browser) newCode(biz, outlet uuid.UUID) (*http.Response, map[string]any) {
	return b.send("POST", "/v1/devices/pairing-codes", `{"outlet_id":"`+outlet.String()+`"}`,
		"X-Business-Id", biz.String(), "X-CSRF-Token", b.csrf)
}

func TestDevicePairingOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	outlet := w.outlet(t, w.biz)
	six := regexp.MustCompile(`^[0-9]{6}$`)

	t.Run("pair a tablet, once", func(t *testing.T) {
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		code, _ := o["code"].(string)
		if !six.MatchString(code) {
			t.Fatalf("code %q is not six digits", code)
		}
		if r.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("a code must not be cached")
		}
		exp, err := time.Parse(time.RFC3339, o["expires_at"].(string))
		if err != nil || exp.Sub(w.clk.t) != 10*time.Minute {
			t.Errorf("expires_at %v is not 10 minutes from now (%v)", o["expires_at"], err)
		}

		r, o = w.pair(t, "203.0.113.10", code)
		owner.want(r, o, 201, "")
		token, _ := o["device_token"].(string)
		if !strings.HasPrefix(token, "pdv_") || r.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("token %q, cache %q", token, r.Header.Get("Cache-Control"))
		}
		if o["business_id"] != w.biz.String() || o["outlet_id"] != outlet.String() {
			t.Fatalf("paired to the wrong place: %v", o)
		}
		if k, _ := o["device_code"].(string); !regexp.MustCompile(`^K[0-9]+$`).MatchString(k) {
			t.Fatalf("device_code %v", o["device_code"])
		}
		// The tablet builds receipt numbers (KMG-K1-...) from the outlet code, so it must come back.
		var wantCode string
		if err := w.d.Owner.QueryRow(context.Background(), `select code from outlets where id = $1`, outlet).Scan(&wantCode); err != nil {
			t.Fatal(err)
		}
		if oc, _ := o["outlet_code"].(string); oc != wantCode || !regexp.MustCompile(`^[A-Z]{2,5}$`).MatchString(oc) {
			t.Fatalf("outlet_code %v, want %q", o["outlet_code"], wantCode)
		}
		var drawers int
		if err := w.d.Owner.QueryRow(context.Background(), `select count(*) from cash_drawers where device_id = $1`, o["device_id"]).Scan(&drawers); err != nil || drawers != 1 || o["cash_drawer_id"] == nil {
			t.Fatalf("cash drawer: %d %v %v", drawers, err, o["cash_drawer_id"])
		}

		// The new token works as a device, no owner login needed.
		r, o = w.newBrowser(t).send("GET", "/v1/products", "", "Authorization", "Bearer "+token, "X-Business-Id", w.biz.String())
		if r.StatusCode != 200 {
			t.Fatalf("new device: %d %v", r.StatusCode, o)
		}

		// Same code again: used.
		r, o = w.pair(t, "203.0.113.11", code)
		owner.want(r, o, 422, "pairing_code_used")
	})

	t.Run("the reason is named", func(t *testing.T) {
		r, o := w.pair(t, "203.0.113.20", "000000")
		owner.want(r, o, 422, "pairing_code_invalid")
		r, o = w.pair(t, "203.0.113.20", "12ab")
		owner.want(r, o, 422, "pairing_code_invalid")

		r, o = owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		code := o["code"].(string)
		w.clk.t = w.clk.t.Add(10*time.Minute + time.Second)
		r, o = w.pair(t, "203.0.113.21", code)
		owner.want(r, o, 422, "pairing_code_expired")
	})

	t.Run("bad input is refused before the code is touched", func(t *testing.T) {
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		code := o["code"].(string)
		r, o = w.newBrowser(t).send("POST", "/v1/devices/pair", `{"code":"`+code+`","platform":"toaster","name":"  "}`, "X-Forwarded-For", "203.0.113.30")
		owner.want(r, o, 422, "validation_failed")
		r, o = w.pair(t, "203.0.113.30", code) // the failed attempt did not use it up
		owner.want(r, o, 201, "")
	})

	t.Run("five wrong codes lock the address, not the others", func(t *testing.T) {
		for i := 0; i < 5; i++ {
			r, o := w.pair(t, "198.51.100.7", "999999")
			owner.want(r, o, 422, "pairing_code_invalid")
		}
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		code := o["code"].(string)
		r, o = w.pair(t, "198.51.100.7", code)
		owner.want(r, o, 429, "")
		if r.Header.Get("Retry-After") == "" {
			t.Errorf("429 without Retry-After")
		}
		// A caller cannot pick its address by forging the left side of the header.
		r, o = w.pair(t, "1.1.1.1, 198.51.100.7", code)
		owner.want(r, o, 429, "")
		// Another address is not affected, and the code was not burnt by the refusal.
		r, o = w.pair(t, "198.51.100.8", code)
		owner.want(r, o, 201, "")
	})

	t.Run("an IPv6 /64 is one caller", func(t *testing.T) {
		// A subscriber holds 2^64 addresses; changing the last bits must not buy new guesses.
		r, o := w.pair(t, "2001:db8:1:2::1", "777777")
		owner.want(r, o, 422, "pairing_code_invalid")
		for _, ip := range []string{"2001:db8:1:2::2", "2001:db8:1:2:aaaa:bbbb:cccc:dddd", "2001:db8:1:2::4", "2001:db8:1:2::5"} {
			r, o = w.pair(t, ip, "777777")
			owner.want(r, o, 422, "pairing_code_invalid")
		}
		r, o = w.pair(t, "2001:db8:1:2::ffff", "777777") // sixth try, a third address
		owner.want(r, o, 429, "")
		r, o = w.pair(t, "2001:db8:1:3::1", "777777") // the next /64 is another caller
		owner.want(r, o, 422, "pairing_code_invalid")
	})

	t.Run("behind Cloudflare each client has its own count", func(t *testing.T) {
		// Cloudflare then Traefik: X-Forwarded-For can hold only the edge address, the same for everybody.
		pairFrom := func(client, code string) (*http.Response, map[string]any) {
			return w.newBrowser(t).send("POST", "/v1/devices/pair",
				`{"code":"`+code+`","platform":"web","name":"Tablet","app_version":"0.1.0"}`,
				"X-Forwarded-For", "172.70.0.1", "CF-Connecting-IP", client)
		}
		for i := 0; i < 5; i++ {
			r, o := pairFrom("203.0.113.200", "888888")
			owner.want(r, o, 422, "pairing_code_invalid")
		}
		r, o := pairFrom("203.0.113.200", "888888")
		owner.want(r, o, 429, "")
		r, o = pairFrom("203.0.113.201", "888888") // another client behind the same edge address
		owner.want(r, o, 422, "pairing_code_invalid")
	})

	t.Run("two tablets at once: one code, one device", func(t *testing.T) {
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		code := o["code"].(string)
		var wg sync.WaitGroup
		statuses := make([]int, 6)
		for i := range statuses {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, _ := w.pair(t, "198.51.100.5"+string(rune('0'+i)), code)
				statuses[i] = r.StatusCode
			}()
		}
		wg.Wait()
		created := 0
		for _, s := range statuses {
			if s == 201 {
				created++
			} else if s != 422 {
				t.Errorf("unexpected status %d", s)
			}
		}
		if created != 1 {
			t.Fatalf("%d devices for one code (%v)", created, statuses)
		}
	})

	t.Run("short codes are unique in an outlet", func(t *testing.T) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		seen := map[string]bool{}
		for i := 0; i < 5; i++ {
			r, o := owner.newCode(w.biz, outlet)
			owner.want(r, o, 201, "")
			code := o["code"].(string)
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				r, o := w.pair(t, "192.0.2."+string(rune('1'+i)), code)
				if r.StatusCode != 201 {
					t.Errorf("pair: %d %v", r.StatusCode, o)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				k := o["device_code"].(string)
				if seen[k] {
					t.Errorf("short code %s given twice", k)
				}
				seen[k] = true
			}(i)
		}
		wg.Wait()
	})

	t.Run("who may make a code, and for which outlet", func(t *testing.T) {
		cashier := w.newBrowser(t)
		w.member(t, w.biz, cashier.signUp("082222222222", "rahasia-kasir"), "cashier")
		r, o := cashier.newCode(w.biz, outlet)
		cashier.want(r, o, 403, "forbidden")
		r, o = cashier.send("GET", "/v1/devices", "", "X-Business-Id", w.biz.String())
		cashier.want(r, o, 403, "forbidden")

		// Another business's outlet is "not found", not "forbidden": it does not confirm it exists.
		r, o = owner.newCode(w.biz, w.outlet(t, w.other))
		owner.want(r, o, 404, "")
		r, o = owner.newCode(w.biz, uuid.New())
		owner.want(r, o, 404, "")

		// A manager limited to one outlet cannot pair tablets into another.
		var second uuid.UUID
		if err := w.d.Owner.QueryRow(context.Background(), `insert into outlets (id, business_id, code, name) values (gen_random_uuid(), $1, 'ZZ', 'Cabang') returning id`, w.biz).Scan(&second); err != nil {
			t.Fatal(err)
		}
		mgr := w.newBrowser(t)
		mid := mgr.signUp("083333333333", "rahasia-manager")
		var membership uuid.UUID
		if err := w.d.Owner.QueryRow(context.Background(), `insert into memberships (id, business_id, user_id, display_name, role, all_outlets)
			values (gen_random_uuid(), $1, $2, 'Mgr', 'manager', false) returning id`, w.biz, mid).Scan(&membership); err != nil {
			t.Fatal(err)
		}
		if _, err := w.d.Owner.Exec(context.Background(), `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, w.biz, membership, second); err != nil {
			t.Fatal(err)
		}
		r, o = mgr.newCode(w.biz, outlet)
		mgr.want(r, o, 403, "outlet_out_of_scope") // an outlet that exists but is not theirs (issue #143)
		r, o = mgr.newCode(w.biz, second)
		mgr.want(r, o, 201, "")
	})

	t.Run("list, revoke, and the revoked device stops at once", func(t *testing.T) {
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		r, o = w.pair(t, "192.0.2.90", o["code"].(string))
		owner.want(r, o, 201, "")
		id, token := o["device_id"].(string), o["device_token"].(string)
		dev := w.newBrowser(t)

		r, o = owner.send("GET", "/v1/devices?outlet_id="+outlet.String(), "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		var found map[string]any
		for _, it := range o["items"].([]any) {
			m := it.(map[string]any)
			if m["id"] == id {
				found = m
			}
			if m["outlet_id"] != outlet.String() {
				t.Errorf("outlet filter let %v through", m["outlet_id"])
			}
		}
		if found == nil || found["status"] != "active" || found["name"] != "Tablet kasir depan" || found["pending_mutations"] != float64(0) {
			t.Fatalf("listed device: %v", found)
		}
		if _, leaked := found["token_hash"]; leaked || strings.Contains(r.Header.Get("Content-Type"), "xml") {
			t.Fatalf("list must not carry the token: %v", found)
		}

		r, _ = dev.send("GET", "/v1/products", "", "Authorization", "Bearer "+token, "X-Business-Id", w.biz.String())
		if r.StatusCode != 200 {
			t.Fatalf("before revoke: %d", r.StatusCode)
		}
		r, o = owner.send("POST", "/v1/devices/"+id+"/revoke", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		r, o = dev.send("GET", "/v1/products", "", "Authorization", "Bearer "+token, "X-Business-Id", w.biz.String())
		dev.want(r, o, 401, "device_revoked")

		var firstRevoke time.Time
		if err := w.d.Owner.QueryRow(context.Background(), `select revoked_at from devices where id = $1`, id).Scan(&firstRevoke); err != nil {
			t.Fatal(err)
		}
		w.clk.t = w.clk.t.Add(time.Hour)
		r, o = owner.send("POST", "/v1/devices/"+id+"/revoke", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "") // again: fine, nothing changes
		var again time.Time
		var audits int
		_ = w.d.Owner.QueryRow(context.Background(), `select revoked_at from devices where id = $1`, id).Scan(&again)
		_ = w.d.Owner.QueryRow(context.Background(), `select count(*) from audit_log where action = 'device.revoke' and target_id = $1`, id).Scan(&audits)
		if !again.Equal(firstRevoke) || audits != 1 {
			t.Errorf("a second revoke changed the record: %v -> %v, %d audit entries", firstRevoke, again, audits)
		}

		r, o = owner.send("GET", "/v1/devices", "", "X-Business-Id", w.biz.String())
		for _, it := range o["items"].([]any) {
			if m := it.(map[string]any); m["id"] == id && (m["status"] != "revoked" || m["revoked_at"] == nil) {
				t.Errorf("revoked device listed as %v", m)
			}
		}

		r, o = owner.send("POST", "/v1/devices/"+uuid.NewString()+"/revoke", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 404, "")
	})

	t.Run("another business sees and revokes nothing of ours", func(t *testing.T) {
		other := w.newBrowser(t)
		w.member(t, w.other, other.signUp("084444444444", "rahasia-lain"), "owner")
		r, o := other.send("GET", "/v1/devices", "", "X-Business-Id", w.other.String())
		other.want(r, o, 200, "")
		var mine string
		if err := w.d.Owner.QueryRow(context.Background(), `select id::text from devices where business_id = $1 and revoked_at is null limit 1`, w.biz).Scan(&mine); err != nil {
			t.Fatal(err)
		}
		for _, it := range o["items"].([]any) {
			if it.(map[string]any)["id"] == mine {
				t.Fatalf("business %s sees a device of %s", w.other, w.biz)
			}
		}
		r, o = other.send("POST", "/v1/devices/"+mine+"/revoke", "", "X-Business-Id", w.other.String(), "X-CSRF-Token", other.csrf)
		other.want(r, o, 404, "")
		var revoked bool
		_ = w.d.Owner.QueryRow(context.Background(), `select revoked_at is not null from devices where id = $1`, mine).Scan(&revoked)
		if revoked {
			t.Fatal("a foreign owner revoked our device")
		}
	})

	t.Run("no code or token is stored in clear", func(t *testing.T) {
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		code := o["code"].(string)
		r, o = w.pair(t, "192.0.2.99", code)
		owner.want(r, o, 201, "")
		token := o["device_token"].(string)
		var n int
		err := w.d.Owner.QueryRow(context.Background(), `select
			(select count(*) from device_pairing_codes where code_hash = $1)
			+ (select count(*) from devices where token_hash = $2)
			+ (select count(*) from audit_log where data::text like '%' || $1 || '%' or data::text like '%' || $2 || '%')`, code, token).Scan(&n)
		if err != nil || n != 0 {
			t.Fatalf("clear secret found in %d places (%v)", n, err)
		}
		var used int
		_ = w.d.Owner.QueryRow(context.Background(), `select count(*) from device_pairing_codes where used_by_device is not null and used_at is not null`).Scan(&used)
		if used == 0 {
			t.Error("used codes are not marked")
		}
	})
}

func TestRevokedDevicePushOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("085555555555", "rahasia-owner"), "owner")
	outlet := w.outlet(t, w.biz)
	ctx := context.Background()
	hdr := func(b *browser, token string) []string {
		return []string{"Authorization", "Bearer " + token, "X-Business-Id", w.biz.String()}
	}
	pairDevice := func(ip string) (id, token string) {
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		r, o = w.pair(t, ip, o["code"].(string))
		owner.want(r, o, 201, "")
		return o["device_id"].(string), o["device_token"].(string)
	}
	push := func(token string, seq int, id uuid.UUID, pending int) (*http.Response, map[string]any) {
		body := `{"mutations":[{"mutation_id":"` + id.String() + `","device_seq":` + strconv.Itoa(seq) +
			`,"type":"device.heartbeat","created_at":"` + w.clk.t.Add(-time.Minute).Format(time.RFC3339) +
			`","actor_id":"` + uuid.NewString() + `","payload":{"pending_mutations":` + strconv.Itoa(pending) + `}}]}`
		return w.newBrowser(t).send("POST", "/v1/sync/push", body, hdr(nil, token)...)
	}
	result := func(o map[string]any) (string, string) {
		m := o["results"].([]any)[0].(map[string]any)
		code, _ := m["code"].(string)
		return m["result"].(string), code
	}
	pending := func(id string) (n int) {
		if err := w.d.Owner.QueryRow(ctx, `select pending_mutations from devices where id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	revoke := func(id, body string) {
		r, o := owner.send("POST", "/v1/devices/"+id+"/revoke", body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
	}
	listed := func(id string) map[string]any {
		_, o := owner.send("GET", "/v1/devices", "", "X-Business-Id", w.biz.String())
		for _, it := range o["items"].([]any) {
			if m := it.(map[string]any); m["id"] == id {
				return m
			}
		}
		t.Fatalf("device %s not listed", id)
		return nil
	}

	t.Run("a revoked device may push, and nothing else", func(t *testing.T) {
		id, token := pairDevice("192.0.2.110")
		revoke(id, "")
		dev := w.newBrowser(t)
		for _, path := range []string{"/v1/products", "/v1/sync/pull?cursor=0", "/v1/sync/bootstrap"} {
			r, o := dev.send("GET", path, "", hdr(dev, token)...)
			dev.want(r, o, 401, "device_revoked")
		}
		// A revoked token is not a heartbeat either: the device does not look alive.
		var seen *time.Time
		_ = w.d.Owner.QueryRow(ctx, `select last_seen_at from devices where id = $1`, id).Scan(&seen)
		m1 := uuid.New()
		r, o := push(token, 1, m1, 9)
		dev.want(r, o, 200, "")
		if res, code := result(o); res != "needs_review" || code != "device_revoked" {
			t.Fatalf("push result = %s/%s", res, code)
		}
		if pending(id) == 9 {
			t.Fatal("a held mutation was applied")
		}
		var after *time.Time
		_ = w.d.Owner.QueryRow(ctx, `select last_seen_at from devices where id = $1`, id).Scan(&after)
		if (seen == nil) != (after == nil) || (seen != nil && !seen.Equal(*after)) {
			t.Errorf("a revoked push moved last_seen_at: %v -> %v", seen, after)
		}
		// The same mutation again: still held once.
		r, o = push(token, 1, m1, 9)
		dev.want(r, o, 200, "")
		if res, _ := result(o); res != "duplicate" {
			t.Fatalf("resend = %s", res)
		}
		if got := listed(id)["held_mutations"]; got != float64(1) {
			t.Fatalf("held_mutations = %v, want 1", got)
		}
	})

	t.Run("the owner sees what was held and accepts it once", func(t *testing.T) {
		id, token := pairDevice("192.0.2.111")
		revoke(id, "")
		m1 := uuid.New()
		push(token, 1, m1, 4)

		r, o := owner.send("GET", "/v1/devices/"+id+"/held-mutations", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		items := o["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["mutation_id"] != m1.String() || items[0].(map[string]any)["type"] != "device.heartbeat" {
			t.Fatalf("held list = %v", o)
		}
		resolve := func(decision string) map[string]any {
			r, o := owner.send("POST", "/v1/devices/"+id+"/held-mutations/resolve", `{"decision":"`+decision+`"}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
			owner.want(r, o, 200, "")
			return o
		}
		if res, _ := result(resolve("accept")); res != "applied" {
			t.Fatalf("accept = %v", res)
		}
		if pending(id) != 4 {
			t.Fatalf("accepted mutation not applied: pending=%d", pending(id))
		}
		// Repeat, and flip: nothing runs again, nothing is undone.
		if _, err := w.d.Owner.Exec(ctx, `update devices set pending_mutations = 0 where id = $1`, id); err != nil {
			t.Fatal(err)
		}
		_ = resolve("accept")
		_ = resolve("reject")
		if pending(id) != 0 {
			t.Fatalf("a repeat applied it again: %d", pending(id))
		}
		var audits int
		_ = w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where action = 'device.held.accept' and target_id = $1`, id).Scan(&audits)
		if audits != 1 {
			t.Errorf("accept audit entries = %d, want 1", audits)
		}
		if got := listed(id)["held_mutations"]; got != float64(0) {
			t.Errorf("held_mutations after accept = %v", got)
		}
	})

	t.Run("reject, and revoke with reject_held", func(t *testing.T) {
		id, token := pairDevice("192.0.2.112")
		revoke(id, "")
		m1 := uuid.New()
		push(token, 1, m1, 6)
		r, o := owner.send("POST", "/v1/devices/"+id+"/held-mutations/resolve", `{"decision":"reject","mutation_ids":["`+m1.String()+`"]}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 200, "")
		if res, code := result(o); res != "rejected" || code != "rejected_by_owner" {
			t.Fatalf("reject = %s/%s", res, code)
		}
		if _, o = push(token, 1, m1, 6); true {
			if res, code := result(o); res != "rejected" || code != "rejected_by_owner" {
				t.Fatalf("resend after reject = %s/%s", res, code)
			}
		}
		if pending(id) == 6 {
			t.Fatal("a rejected mutation was applied")
		}

		// "Cabut + tolak data": what the device sent before the revoke... and after, is refused.
		id2, token2 := pairDevice("192.0.2.113")
		revoke(id2, "")
		m2 := uuid.New()
		push(token2, 1, m2, 8)
		revoke(id2, `{"reject_held":true}`)
		if got := listed(id2)["held_mutations"]; got != float64(0) {
			t.Fatalf("held after reject_held = %v", got)
		}
		var status string
		_ = w.d.Owner.QueryRow(ctx, `select status from sync_held_mutations where mutation_id = $1`, m2).Scan(&status)
		if status != "rejected" || pending(id2) == 8 {
			t.Fatalf("status %s, pending %d", status, pending(id2))
		}
		var audits int
		_ = w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where action = 'device.held.reject' and target_id = $1`, id2).Scan(&audits)
		if audits != 1 {
			t.Errorf("reject audit entries = %d, want 1", audits)
		}
		// Revoke with a body that is not JSON is a bad request, and revoke needs no body at all.
		r, o = owner.send("POST", "/v1/devices/"+id2+"/revoke", `{oops`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 400, "")
	})

	t.Run("a long list of held mutations is decided in batches of 200", func(t *testing.T) {
		// pushMany sends n heartbeats with device_seq from..from+n-1 in one request.
		pushMany := func(token string, from, n int) {
			var ms []string
			for i := 0; i < n; i++ {
				ms = append(ms, `{"mutation_id":"`+uuid.NewString()+`","device_seq":`+strconv.Itoa(from+i)+
					`,"type":"device.heartbeat","created_at":"`+w.clk.t.Add(-time.Minute).Format(time.RFC3339)+
					`","actor_id":"`+uuid.NewString()+`","payload":{"pending_mutations":1}}`)
			}
			r, o := w.newBrowser(t).send("POST", "/v1/sync/push", `{"mutations":[`+strings.Join(ms, ",")+`]}`, hdr(nil, token)...)
			if r.StatusCode != 200 {
				t.Fatalf("push of %d: %d %v", n, r.StatusCode, o)
			}
		}
		heldDevice := func(ip string) (id string) {
			id, token := pairDevice(ip)
			revoke(id, "")
			pushMany(token, 1, 200)
			pushMany(token, 201, 5)
			if got := listed(id)["held_mutations"]; got != float64(205) {
				t.Fatalf("held = %v, want 205", got)
			}
			return id
		}
		resolve := func(id, decision string) map[string]any {
			r, o := owner.send("POST", "/v1/devices/"+id+"/held-mutations/resolve", `{"decision":"`+decision+`"}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
			owner.want(r, o, 200, "")
			return o
		}

		// "Cabut + tolak data" decides one batch; the rest stays held and visible.
		id := heldDevice("192.0.2.115")
		revoke(id, `{"reject_held":true}`)
		if got := listed(id)["held_mutations"]; got != float64(5) {
			t.Fatalf("held after reject_held = %v, want 5 left", got)
		}
		var rejected, newest int
		_ = w.d.Owner.QueryRow(ctx, `select count(*), coalesce(min(device_seq), 0) from sync_held_mutations
			where device_id = $1 and status = 'rejected'`, id).Scan(&rejected, &newest)
		if rejected != 200 || newest != 1 {
			t.Fatalf("rejected %d (from seq %d), want the oldest 200", rejected, newest)
		}
		// Resolving finishes the rest, and says nothing remains.
		o := resolve(id, "reject")
		if n := len(o["results"].([]any)); n != 5 || o["remaining"] != float64(0) {
			t.Fatalf("rest: %d results, remaining %v", n, o["remaining"])
		}

		// Resolving without ids: 200 first, with the count that is left, then the rest.
		id2 := heldDevice("192.0.2.116")
		o = resolve(id2, "reject")
		if n := len(o["results"].([]any)); n != 200 || o["remaining"] != float64(5) {
			t.Fatalf("first round: %d results, remaining %v", n, o["remaining"])
		}
		o = resolve(id2, "reject")
		if n := len(o["results"].([]any)); n != 5 || o["remaining"] != float64(0) {
			t.Fatalf("second round: %d results, remaining %v", n, o["remaining"])
		}
		o = resolve(id2, "reject")
		if n := len(o["results"].([]any)); n != 0 || o["remaining"] != float64(0) {
			t.Fatalf("third round: %d results, remaining %v", n, o["remaining"])
		}
	})

	t.Run("the held list is paged by cursor and holds only this device", func(t *testing.T) {
		id, token := pairDevice("192.0.2.120")
		_, otherToken := pairDevice("192.0.2.121")
		var want []string
		for seq := 1; seq <= 5; seq++ {
			m := uuid.New()
			want = append(want, m.String())
			if seq == 1 {
				revoke(id, "")
			}
			push(token, seq, m, seq)
		}
		stranger := uuid.New()
		push(otherToken, 1, stranger, 1) // a live device: applied, never held

		var got []string
		cursor := ""
		for page := 0; ; page++ {
			if page > 5 {
				t.Fatal("paging does not end")
			}
			path := "/v1/devices/" + id + "/held-mutations?limit=2"
			if cursor != "" {
				path += "&cursor=" + cursor
			}
			r, o := owner.send("GET", path, "", "X-Business-Id", w.biz.String())
			owner.want(r, o, 200, "")
			items := o["items"].([]any)
			for _, it := range items {
				got = append(got, it.(map[string]any)["mutation_id"].(string))
			}
			next, present := o["next_cursor"]
			if !present {
				t.Fatalf("next_cursor missing: %v", o)
			}
			if next == nil {
				if len(items) == 0 {
					t.Fatal("an empty last page")
				}
				break
			}
			if len(items) != 2 {
				t.Fatalf("a page with a next cursor holds %d, want 2", len(items))
			}
			cursor = next.(string)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("paged list = %v, want %v", got, want)
		}

		// Without limit and cursor the first page is the whole short list.
		r, o := owner.send("GET", "/v1/devices/"+id+"/held-mutations", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		if len(o["items"].([]any)) != 5 || o["next_cursor"] != nil {
			t.Fatalf("default page = %v", o)
		}

		// A cursor that is no held mutation of this device (a stranger's, or not even an id) is a 400.
		for _, c := range []string{stranger.String(), uuid.NewString(), "bukan-uuid"} {
			r, o = owner.send("GET", "/v1/devices/"+id+"/held-mutations?cursor="+c, "", "X-Business-Id", w.biz.String())
			owner.want(r, o, 400, "")
		}
	})

	t.Run("only the owner side decides, and only inside the business", func(t *testing.T) {
		id, token := pairDevice("192.0.2.114")
		revoke(id, "")
		push(token, 1, uuid.New(), 3)
		other := w.newBrowser(t)
		w.member(t, w.other, other.signUp("086666666666", "rahasia-lain"), "owner")
		r, o := other.send("GET", "/v1/devices/"+id+"/held-mutations", "", "X-Business-Id", w.other.String())
		other.want(r, o, 404, "")
		r, o = other.send("POST", "/v1/devices/"+id+"/held-mutations/resolve", `{"decision":"accept"}`, "X-Business-Id", w.other.String(), "X-CSRF-Token", other.csrf)
		other.want(r, o, 404, "")
		cashier := w.newBrowser(t)
		w.member(t, w.biz, cashier.signUp("087777777777", "rahasia-kasir"), "cashier")
		r, o = cashier.send("GET", "/v1/devices/"+id+"/held-mutations", "", "X-Business-Id", w.biz.String())
		cashier.want(r, o, 403, "forbidden")
		r, o = cashier.send("POST", "/v1/devices/"+id+"/held-mutations/resolve", `{"decision":"accept"}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", cashier.csrf)
		cashier.want(r, o, 403, "forbidden")
		if pending(id) == 3 {
			t.Fatal("a refused request applied a mutation")
		}
		r, o = owner.send("POST", "/v1/devices/"+id+"/held-mutations/resolve", `{"decision":"maybe"}`, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 422, "validation_failed")
	})

	t.Run("a device that was never revoked and an unknown token stay as before", func(t *testing.T) {
		_, token := pairDevice("192.0.2.115")
		r, o := push(token, 1, uuid.New(), 2)
		owner.want(r, o, 200, "")
		if res, _ := result(o); res != "applied" {
			t.Fatalf("live push = %s", res)
		}
		r, o = push("pdv_nonsense", 1, uuid.New(), 2)
		owner.want(r, o, 401, "device_token_invalid")
	})
}
