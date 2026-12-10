//go:build integration

package main

// The owner's tablet without a code (US-013): the owner picks a PIN while pairing, through the same
// PATCH /v1/staff/{id} the admin uses, so the cashier PIN screen lists the owner right away.
// The session names the owner's own member id so the tablet does not have to guess it.

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	staffapi "pos/api/internal/core/staff/api"
)

func TestOwnerPinWhilePairing(t *testing.T) {
	w := newCatalogWorld(t)
	acct := w.newBrowser(t)
	uid := acct.signUp("081200000071", "rahasia-baru")
	n := freshBiz("fnb")
	r, o := acct.create(n, uuid.NewString(), "")
	acct.want(r, o, 201, "")

	_, sess := acct.send("GET", "/v1/auth/session", "")
	var memberID string
	for _, b := range sess["businesses"].([]any) {
		if m := b.(map[string]any); m["id"] == n.id.String() {
			memberID, _ = m["member_id"].(string)
		}
	}
	if got := w.count(t, `select count(*) from memberships where id::text = $1 and user_id = $2 and business_id = $3`, memberID, uid, n.id); got != 1 {
		t.Fatalf("session member_id %q is not this account's membership", memberID)
	}
	if got := w.count(t, `select count(*) from memberships where id::text = $1 and pin_hash is not null`, memberID); got != 0 {
		t.Fatal("a new owner starts without a PIN")
	}

	t.Run("the owner sets a 6 digit PIN and it is stored hashed", func(t *testing.T) {
		for _, bad := range []string{`"4821"`, `"48210"`, `"4821ab"`, `"4821000"`} {
			r, o := acct.asOwner(n.id, "PATCH", "/v1/staff/"+memberID, `{"pin":`+bad+`}`)
			if r.StatusCode != 422 {
				t.Fatalf("pin %s: %d %v", bad, r.StatusCode, o)
			}
		}
		r, o := acct.asOwner(n.id, "PATCH", "/v1/staff/"+memberID, `{"pin":"482913"}`)
		acct.want(r, o, 200, "")
		if o["has_pin"] != true || strings.Contains(toJSON(o), "482913") {
			t.Fatalf("staff = %v", o)
		}
		var hash string
		if err := w.d.Owner.QueryRow(t.Context(), `select pin_hash from memberships where id::text = $1`, memberID).Scan(&hash); err != nil || !strings.HasPrefix(hash, "$argon2id$") {
			t.Fatalf("hash %q %v", hash, err)
		}
		if got := w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'staff.update' and data::text like '%482913%'`, n.id); got != 0 {
			t.Fatalf("PIN in the audit log")
		}
		if got := w.count(t, `select count(*) from audit_log where business_id = $1 and action = 'staff.update' and target_id::text = $2`, n.id, memberID); got != 1 {
			t.Fatalf("staff.update audit rows = %d", got)
		}
	})

	t.Run("a retry with the same PIN is fine (pairing failed after the PIN step)", func(t *testing.T) {
		r, o := acct.asOwner(n.id, "PATCH", "/v1/staff/"+memberID, `{"pin":"482913"}`)
		acct.want(r, o, 200, "")
	})

	t.Run("another account cannot set this owner's PIN, and a cashier cannot manage staff", func(t *testing.T) {
		other := w.newBrowser(t)
		other.signUp("081200000072", "rahasia-lain")
		r, o := other.asOwner(n.id, "PATCH", "/v1/staff/"+memberID, `{"pin":"111222"}`)
		if r.StatusCode != 403 && r.StatusCode != 404 {
			t.Fatalf("outsider: %d %v", r.StatusCode, o)
		}
		c := w.newBrowser(t)
		w.member(t, n.id, c.signUp("081200000073", "rahasia-kasir"), "cashier")
		r, o = c.asOwner(n.id, "PATCH", "/v1/staff/"+memberID, `{"pin":"111222"}`)
		c.want(r, o, 403, "forbidden")
		if got := w.count(t, `select count(*) from memberships where id::text = $1 and pin_length = 6`, memberID); got != 1 {
			t.Fatal("the owner's PIN changed")
		}
	})

	t.Run("a manager learns nothing about the owner's PIN by trying PINs (M1)", func(t *testing.T) {
		mgr := w.newBrowser(t)
		mgrUser := mgr.signUp("081200000074", "rahasia-manajer")
		w.member(t, n.id, mgrUser, "manager")
		var mgrID string
		if err := w.d.Owner.QueryRow(t.Context(), `select id::text from memberships where business_id = $1 and user_id = $2`, n.id, mgrUser).Scan(&mgrID); err != nil {
			t.Fatal(err)
		}
		// the owner's real PIN and a wrong guess are answered the same way: both are accepted, never a conflict
		for _, guess := range []string{"482913", "000000"} {
			r, o := mgr.asOwner(n.id, "PATCH", "/v1/staff/"+mgrID, `{"pin":"`+guess+`"}`)
			mgr.want(r, o, 200, "")
		}
		// and the manager cannot set the owner's PIN
		r, o := mgr.asOwner(n.id, "PATCH", "/v1/staff/"+memberID, `{"pin":"999999"}`)
		mgr.want(r, o, 403, "forbidden")
		// PIN changes are limited per account: a script cannot walk through the PINs
		limited := 0
		for i := 0; i < 15; i++ {
			r, _ := mgr.asOwner(n.id, "PATCH", "/v1/staff/"+mgrID, `{"pin":"1100`+string(rune('0'+i%10))+`1"}`)
			if r.StatusCode == 429 {
				limited++
			} else if r.StatusCode != 200 {
				t.Fatalf("status %d", r.StatusCode)
			}
		}
		if limited == 0 {
			t.Fatal("no rate limit on PIN changes")
		}
		if got := w.count(t, `select count(*) from memberships where id::text = $1 and pin_length = 6`, memberID); got != 1 {
			t.Fatal("the owner's PIN changed")
		}
	})

	t.Run("the paired tablet receives the owner with the PIN hash", func(t *testing.T) {
		enroll := `{"outlet_id":"` + n.outlet.String() + `","platform":"web","name":"Tablet kasir"}`
		r, o := acct.asOwner(n.id, "POST", "/v1/devices/enroll", enroll)
		acct.want(r, o, 201, "")
		token, _ := o["device_token"].(string)
		r, o = w.newBrowser(t).send("GET", "/v1/sync/bootstrap", "", "Authorization", "Bearer "+token, "X-Business-Id", n.id.String())
		acct.want(r, o, 200, "")
		seen := false
		for _, e := range o["entities"].([]any) {
			c := e.(map[string]any)
			if c["entity"] != staffapi.EntityStaff {
				continue
			}
			if d, _ := c["data"].(map[string]any); d["role"] == "owner" && d["pin_hash"] != nil && d["pin_hash"] != "" {
				seen = true
			}
		}
		if !seen {
			t.Fatalf("the owner with a PIN hash did not reach the tablet: %v", o["entities"])
		}
	})
}
