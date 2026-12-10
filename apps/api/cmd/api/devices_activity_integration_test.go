//go:build integration

package main

// Issue #128: the server records when a device last pushed and pulled, marks a device that went
// quiet, and shows an admin that a tablet was probably installed again. Real Postgres, over HTTP.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDeviceActivityOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("085555555555", "rahasia-owner"), "owner")
	outlet := w.outlet(t, w.biz)
	ctx := context.Background()
	bearer := func(token string) []string {
		return []string{"Authorization", "Bearer " + token, "X-Business-Id", w.biz.String()}
	}
	ip := 0
	pairNamed := func(name string) (id, token string) {
		t.Helper()
		r, o := owner.newCode(w.biz, outlet)
		owner.want(r, o, 201, "")
		ip++
		r, o = w.newBrowser(t).send("POST", "/v1/devices/pair",
			`{"code":"`+o["code"].(string)+`","platform":"web","name":"`+name+`"}`, "X-Forwarded-For", "192.0.2."+string(rune('0'+ip/100%10))+string(rune('0'+ip/10%10))+string(rune('0'+ip%10)))
		owner.want(r, o, 201, "")
		return o["device_id"].(string), o["device_token"].(string)
	}
	list := func() (map[string]map[string]any, float64) {
		t.Helper()
		r, o := owner.send("GET", "/v1/devices", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		out := map[string]map[string]any{}
		for _, it := range o["items"].([]any) {
			m := it.(map[string]any)
			out[m["id"].(string)] = m
		}
		return out, o["idle_after_days"].(float64)
	}
	push := func(token string) {
		t.Helper()
		body := `{"mutations":[{"mutation_id":"` + uuid.NewString() + `","device_seq":1,"type":"device.heartbeat","created_at":"` +
			time.Now().Add(-time.Minute).UTC().Format(time.RFC3339) + `","actor_id":"` + uuid.NewString() + `","payload":{"pending_mutations":0}}]}`
		r, o := w.newBrowser(t).send("POST", "/v1/sync/push", body, bearer(token)...)
		owner.want(r, o, 200, "")
	}
	get := func(token, path string, want int) {
		t.Helper()
		r, o := w.newBrowser(t).send("GET", path, "", bearer(token)...)
		if r.StatusCode != want {
			t.Fatalf("%s = %d, want %d: %v", path, r.StatusCode, want, o)
		}
	}
	// ago sets a column of a device to the given time before the clock of the server.
	ago := func(id, col string, d time.Duration) {
		t.Helper()
		if _, err := w.d.Owner.Exec(ctx, `update devices set `+col+` = $2 where id = $1`, id, w.clk.t.Add(-d)); err != nil {
			t.Fatal(err)
		}
	}
	stamp := func(id, col string) *time.Time {
		t.Helper()
		var ts *time.Time
		if err := w.d.Owner.QueryRow(ctx, `select `+col+` from devices where id = $1`, id).Scan(&ts); err != nil {
			t.Fatal(err)
		}
		return ts
	}

	t.Run("push and pull are recorded, once a minute", func(t *testing.T) {
		id, token := pairNamed("Tablet catat")
		if stamp(id, "last_push_at") != nil || stamp(id, "last_pull_at") != nil {
			t.Fatal("a fresh device has not synced yet")
		}
		push(token)
		if stamp(id, "last_push_at") == nil || stamp(id, "last_pull_at") != nil {
			t.Fatalf("a push sets last_push_at only: %v / %v", stamp(id, "last_push_at"), stamp(id, "last_pull_at"))
		}
		get(token, "/v1/sync/pull?cursor=0", 200)
		if stamp(id, "last_pull_at") == nil {
			t.Fatal("a pull sets last_pull_at")
		}
		first := *stamp(id, "last_pull_at")
		if _, err := w.d.Owner.Exec(ctx, `update devices set last_pull_at = null where id = $1`, id); err != nil {
			t.Fatal(err)
		}
		get(token, "/v1/sync/bootstrap", 200)
		if stamp(id, "last_pull_at") == nil {
			t.Fatal("a bootstrap counts as a pull")
		}
		// Within a minute the column is not written again.
		get(token, "/v1/sync/pull?cursor=0", 200)
		if got := *stamp(id, "last_pull_at"); got.Before(first.Add(-time.Second)) {
			t.Fatalf("last_pull_at went back: %v", got)
		}
		old := time.Now().Add(-time.Hour).UTC()
		if _, err := w.d.Owner.Exec(ctx, `update devices set last_pull_at = $2 where id = $1`, id, old); err != nil {
			t.Fatal(err)
		}
		get(token, "/v1/sync/pull?cursor=0", 200)
		if got := *stamp(id, "last_pull_at"); !got.After(old.Add(time.Minute)) {
			t.Fatalf("an old last_pull_at must move up: %v", got)
		}
		m := func() map[string]any { l, _ := list(); return l[id] }()
		if m["last_push_at"] == nil || m["last_pull_at"] == nil {
			t.Fatalf("the list shows the times: %v", m)
		}
	})

	t.Run("a revoked device records nothing and is never idle", func(t *testing.T) {
		id, token := pairNamed("Tablet cabut")
		r, o := owner.send("POST", "/v1/devices/"+id+"/revoke", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		push(token) // a revoked device may push, for review
		get(token, "/v1/sync/pull?cursor=0", 401)
		if stamp(id, "last_push_at") != nil || stamp(id, "last_pull_at") != nil {
			t.Fatal("a revoked device must not look alive")
		}
		ago(id, "paired_at", 30*24*time.Hour) // a month old, never synced
		if l, _ := list(); l[id]["idle"] != false {
			t.Fatalf("a revoked device is not idle: %v", l[id])
		}
	})

	t.Run("a device that went quiet is idle, a recent sync clears it", func(t *testing.T) {
		quiet, quietToken := pairNamed("Tablet sepi")
		fresh, freshToken := pairNamed("Tablet aktif")
		if l, days := list(); days != 3 || l[quiet]["idle"] != false {
			t.Fatalf("just paired: idle_after_days=%v %v", days, l[quiet])
		}
		_, _ = quietToken, freshToken
		// The server clock of the list is w.clk; an owner session would not survive days of idle time,
		// so the times of the devices move back instead of the clock forward.
		ago(quiet, "last_push_at", 3*24*time.Hour-time.Minute)
		ago(fresh, "last_pull_at", 3*24*time.Hour-time.Minute)
		if l, _ := list(); l[quiet]["idle"] != false || l[fresh]["idle"] != false {
			t.Fatal("under the limit is not idle")
		}
		ago(quiet, "last_push_at", 3*24*time.Hour+time.Hour)
		ago(fresh, "last_pull_at", 3*24*time.Hour+time.Hour)
		ago(quiet, "paired_at", 5*24*time.Hour)
		ago(fresh, "paired_at", 5*24*time.Hour)
		l, _ := list()
		if l[quiet]["idle"] != true || l[fresh]["idle"] != true {
			t.Fatalf("both are quiet by now: %v %v", l[quiet]["idle"], l[fresh]["idle"])
		}
		// The later of push and pull counts: a pull an hour ago clears it, whatever the push says.
		ago(fresh, "last_pull_at", time.Hour)
		l, _ = list()
		if l[fresh]["idle"] != false || l[quiet]["idle"] != true {
			t.Fatalf("idle after a recent pull: fresh=%v quiet=%v", l[fresh]["idle"], l[quiet]["idle"])
		}
		// Never synced at all: counted from the day it was paired.
		never, _ := pairNamed("Tablet baru")
		if l, _ := list(); l[never]["idle"] != false {
			t.Fatal("a device paired just now is not idle")
		}
		ago(never, "paired_at", 4*24*time.Hour)
		if l, _ := list(); l[never]["idle"] != true {
			t.Fatal("a device paired four days ago and never synced is idle")
		}
	})

	t.Run("a tablet paired again is flagged on the old one", func(t *testing.T) {
		oldID, _ := pairNamed("Kasir Depan")
		otherID, _ := pairNamed("Kasir Belakang")
		if l, _ := list(); l[oldID]["replaced_by_device_id"] != nil {
			t.Fatalf("nothing replaced it yet: %v", l[oldID]["replaced_by_device_id"])
		}
		w.clk.t = w.clk.t.Add(time.Minute) // the new one is later than the old one
		newID, _ := pairNamed("  kasir depan ")
		l, _ := list()
		if l[oldID]["replaced_by_device_id"] != newID {
			t.Fatalf("the old tablet should point at the new one %s: %v", newID, l[oldID]["replaced_by_device_id"])
		}
		if l[newID]["replaced_by_device_id"] != nil || l[otherID]["replaced_by_device_id"] != nil {
			t.Fatal("only the old tablet of that name is flagged")
		}
		var n int
		if err := w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where action = 'device.reinstall_suspected' and target_id = $1
			and data::text like '%' || $2 || '%'`, newID, oldID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("one audit entry naming the old device, got %d (%v)", n, err)
		}
		if err := w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where action = 'device.reinstall_suspected' and target_id = $1`, otherID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("a first tablet of its name suspects nothing, got %d", n)
		}
		// Revoking the old tablet ends the notice.
		r, o := owner.send("POST", "/v1/devices/"+oldID+"/revoke", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		if l, _ := list(); l[oldID]["replaced_by_device_id"] != nil {
			t.Fatal("a revoked device is not flagged")
		}
	})

	t.Run("a revoked newer tablet does not replace anything", func(t *testing.T) {
		oldID, _ := pairNamed("Kasir Gudang")
		w.clk.t = w.clk.t.Add(time.Minute)
		newID, _ := pairNamed("Kasir Gudang")
		r, o := owner.send("POST", "/v1/devices/"+newID+"/revoke", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		if l, _ := list(); l[oldID]["replaced_by_device_id"] != nil {
			t.Fatalf("the newer tablet was revoked: %v", l[oldID]["replaced_by_device_id"])
		}
	})
}
