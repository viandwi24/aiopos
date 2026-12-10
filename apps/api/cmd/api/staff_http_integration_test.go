//go:build integration

package main

// Staff over HTTP: real auth guard, real staff domain, real Postgres (CORE-05). It lives in cmd/api
// because only the composition root may import both http and a domain implementation.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestStaffOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	ownerUser := owner.signUp("081111111111", "rahasia-owner")
	w.member(t, w.biz, ownerUser, "owner")
	h := func(b *browser, extra ...string) []string {
		return append([]string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString()}, extra...)
	}
	create := func(b *browser, id uuid.UUID, name, role, pin string) (*httpResp, map[string]any) {
		r, o := b.send("POST", "/v1/staff", `{"id":"`+id.String()+`","display_name":"`+name+`","role":"`+role+`","pin":"`+pin+`"}`, h(b)...)
		return &httpResp{r.StatusCode}, o
	}

	t.Run("a cashier needs only a name and a PIN, and the PIN never comes back", func(t *testing.T) {
		id := uuid.New()
		r, o := create(owner, id, "Sari", "cashier", "4821")
		if r.status != 201 {
			t.Fatalf("create: %d %v", r.status, o)
		}
		if o["has_pin"] != true || o["has_login"] != false || o["status"] != "active" || o["role"] != "cashier" {
			t.Fatalf("staff = %v", o)
		}
		for k := range o {
			if strings.Contains(k, "pin") && k != "has_pin" {
				t.Fatalf("response carries %q", k)
			}
		}
		var hash string
		var length int
		if err := w.d.Owner.QueryRow(ctx, `select pin_hash, pin_length from memberships where id = $1`, id).Scan(&hash, &length); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, "4821") || length != 4 {
			t.Fatalf("stored pin: %q %d", hash, length)
		}
		var logged int
		if err := w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where business_id = $1 and data::text like '%4821%'`, w.biz).Scan(&logged); err != nil || logged != 0 {
			t.Fatalf("PIN in audit log: %d %v", logged, err)
		}
		_, list := owner.send("GET", "/v1/staff", "", "X-Business-Id", w.biz.String())
		if strings.Contains(toJSON(list), "pin_hash") {
			t.Fatalf("list leaks a hash: %v", list)
		}
	})

	t.Run("PIN rules: 6 digits above cashier, a shared PIN is allowed", func(t *testing.T) {
		// Nothing identifies a person by PIN (sign-in and approvals pick the name first), so a PIN another
		// person has is not refused: a 409 here would tell any staff manager which PINs are in use (M1).
		r, o := create(owner, uuid.New(), "Budi", "cashier", "4821")
		if r.status != 201 {
			t.Fatalf("same pin as another person: %d %v", r.status, o)
		}
		r, o = create(owner, uuid.New(), "Rina", "supervisor", "4821")
		if r.status != 422 || o["code"] != "pin_length" {
			t.Fatalf("short supervisor pin: %d %v", r.status, o)
		}
		r, o = create(owner, uuid.New(), "Rina", "cashier", "48a1")
		if r.status != 422 {
			t.Fatalf("letters: %d %v", r.status, o)
		}
		r, o = create(owner, uuid.New(), "Rina", "supervisor", "482100")
		if r.status != 201 {
			t.Fatalf("6 digits: %d %v", r.status, o)
		}
		if r, o = create(owner, uuid.New(), "Owner?", "owner", "123456"); r.status != 422 {
			t.Fatalf("owner by API: %d %v", r.status, o)
		}
	})

	t.Run("a manager cannot touch the owner or hand out rights it lacks", func(t *testing.T) {
		mgr := w.newBrowser(t)
		w.member(t, w.biz, mgr.signUp("083333333333", "rahasia-manajer"), "manager")
		_, list := mgr.send("GET", "/v1/staff", "", "X-Business-Id", w.biz.String())
		var ownerID string
		for _, it := range list["items"].([]any) {
			if m := it.(map[string]any); m["role"] == "owner" {
				ownerID = m["id"].(string)
			}
		}
		if ownerID == "" {
			t.Fatalf("no owner in %v", list)
		}
		r, o := mgr.send("PATCH", "/v1/staff/"+ownerID, `{"display_name":"Hacked"}`, h(mgr)...)
		mgr.want(r, o, 403, "forbidden")
		r, o = mgr.send("POST", "/v1/staff", `{"id":"`+uuid.NewString()+`","display_name":"Dewi","role":"cashier","pin":"5150","permissions_add":["settings.manage"]}`, h(mgr)...)
		mgr.want(r, o, 403, "cannot_grant")
		r, o = mgr.send("POST", "/v1/staff", `{"id":"`+uuid.NewString()+`","display_name":"Dewi","role":"cashier","pin":"5150","permissions_add":["cash.pay_out"]}`, h(mgr)...)
		mgr.want(r, o, 201, "")
		r, o = mgr.send("POST", "/v1/staff", `{"id":"`+uuid.NewString()+`","display_name":"Dewi","role":"cashier","pin":"5151","permissions_add":["no.such.right"]}`, h(mgr)...)
		mgr.want(r, o, 422, "validation_failed")
	})

	t.Run("a manager cannot win back a right the owner took away", func(t *testing.T) {
		mgr := w.newBrowser(t)
		mgrUser := mgr.signUp("089999999999", "rahasia-manajer-2")
		w.member(t, w.biz, mgrUser, "manager")
		var mgrID uuid.UUID
		if err := w.d.Owner.QueryRow(ctx, `select id from memberships where business_id = $1 and user_id = $2`, w.biz, mgrUser).Scan(&mgrID); err != nil {
			t.Fatal(err)
		}
		// the owner takes the refund right from this manager
		r, o := owner.send("PATCH", "/v1/staff/"+mgrID.String(), `{"pin":"246810","permissions_remove":["order.refund"]}`, h(owner)...)
		owner.want(r, o, 200, "")
		// (a) the manager empties its own list
		r, o = mgr.send("PATCH", "/v1/staff/"+mgrID.String(), `{"permissions_remove":[]}`, h(mgr)...)
		mgr.want(r, o, 403, "cannot_grant")
		// (b) the manager makes a stand-in manager whose PIN it knows
		r, o = mgr.send("POST", "/v1/staff", `{"id":"`+uuid.NewString()+`","display_name":"Stand-in","role":"manager","pin":"135790"}`, h(mgr)...)
		mgr.want(r, o, 403, "cannot_grant")
		// (c) the manager may still make a supervisor without the right
		r, o = mgr.send("POST", "/v1/staff", `{"id":"`+uuid.NewString()+`","display_name":"Penyelia","role":"supervisor","pin":"246801","permissions_remove":["order.refund"]}`, h(mgr)...)
		mgr.want(r, o, 201, "")
		// (d) a supervisor who keeps the right is a gain for this manager
		r, o = mgr.send("POST", "/v1/staff", `{"id":"`+uuid.NewString()+`","display_name":"Penyelia 2","role":"supervisor","pin":"246802"}`, h(mgr)...)
		mgr.want(r, o, 403, "cannot_grant")
		// the owner can still give it back
		r, o = owner.send("PATCH", "/v1/staff/"+mgrID.String(), `{"permissions_remove":[]}`, h(owner)...)
		owner.want(r, o, 200, "")
	})

	t.Run("discount limit per person: a manager gives no more than its own", func(t *testing.T) {
		mgr := w.newBrowser(t)
		mgrUser := mgr.signUp("087777777777", "rahasia-manajer-3")
		w.member(t, w.biz, mgrUser, "manager")
		if _, err := w.d.Owner.Exec(ctx, `update memberships set discount_limit_bp = 5000 where business_id = $1 and user_id = $2`, w.biz, mgrUser); err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		if r, o := create(owner, id, "Lina", "cashier", "7171"); r.status != 201 || o["discount_limit_bp"] != 0.0 {
			t.Fatalf("%d %v", r.status, o)
		}
		r, o := mgr.send("PATCH", "/v1/staff/"+id.String(), `{"discount_limit_bp":6000}`, h(mgr)...)
		mgr.want(r, o, 403, "cannot_grant")
		r, o = mgr.send("PATCH", "/v1/staff/"+id.String(), `{"discount_limit_bp":3000}`, h(mgr)...)
		mgr.want(r, o, 200, "")
		if o["discount_limit_bp"] != 3000.0 {
			t.Fatalf("limit %v", o["discount_limit_bp"])
		}
		r, o = owner.send("PATCH", "/v1/staff/"+id.String(), `{"discount_limit_bp":8000}`, h(owner)...)
		owner.want(r, o, 200, "")
		r, o = owner.send("PATCH", "/v1/staff/"+id.String(), `{"discount_limit_bp":10001}`, h(owner)...)
		owner.want(r, o, 422, "validation_failed")
		var n int
		if err := w.d.Owner.QueryRow(ctx, `select count(*) from membership_rights_history where membership_id = $1 and discount_limit_bp = 8000`, id).Scan(&n); err != nil || n != 1 {
			t.Fatalf("rights history of the limit: %d %v", n, err)
		}
	})

	t.Run("a cashier account cannot manage staff", func(t *testing.T) {
		c := w.newBrowser(t)
		w.member(t, w.biz, c.signUp("084444444444", "rahasia-kasir"), "cashier")
		r, o := c.send("GET", "/v1/staff", "", "X-Business-Id", w.biz.String())
		c.want(r, o, 403, "forbidden")
	})

	t.Run("reset PIN, disable (the PIN goes), bring back", func(t *testing.T) {
		id := uuid.New()
		if r, o := create(owner, id, "Tono", "cashier", "9090"); r.status != 201 {
			t.Fatalf("%d %v", r.status, o)
		}
		r, o := owner.send("PATCH", "/v1/staff/"+id.String(), `{"pin":"9091"}`, h(owner)...)
		owner.want(r, o, 200, "")
		r, o = owner.send("PATCH", "/v1/staff/"+id.String(), `{"status":"disabled"}`, h(owner)...)
		owner.want(r, o, 200, "")
		if o["status"] != "disabled" || o["has_pin"] != false {
			t.Fatalf("disabled: %v", o)
		}
		// The freed PIN can be used again by someone else.
		if r, o := create(owner, uuid.New(), "Pengganti", "cashier", "9091"); r.status != 201 {
			t.Fatalf("reuse of a freed pin: %d %v", r.status, o)
		}
		r, o = owner.send("PATCH", "/v1/staff/"+id.String(), `{"status":"active"}`, h(owner)...)
		owner.want(r, o, 422, "pin_required")
		r, o = owner.send("PATCH", "/v1/staff/"+id.String(), `{"status":"active","pin":"9091"}`, h(owner)...)
		owner.want(r, o, 200, "")
		r, o = owner.send("PATCH", "/v1/staff/"+id.String(), `{"status":"active","pin":"9092"}`, h(owner)...)
		owner.want(r, o, 200, "")
		if o["status"] != "active" || o["has_pin"] != true {
			t.Fatalf("back: %v", o)
		}
		r, o = owner.send("PATCH", "/v1/staff/"+id.String(), `{"role":"supervisor"}`, h(owner)...)
		owner.want(r, o, 422, "pin_required") // a supervisor PIN has 6 digits
	})

	t.Run("the last owner stays; another business is out of reach", func(t *testing.T) {
		_, list := owner.send("GET", "/v1/staff", "", "X-Business-Id", w.biz.String())
		var ownerID string
		for _, it := range list["items"].([]any) {
			if m := it.(map[string]any); m["role"] == "owner" && m["has_login"] == true {
				ownerID = m["id"].(string)
			}
		}
		r, o := owner.send("PATCH", "/v1/staff/"+ownerID, `{"status":"disabled"}`, h(owner)...)
		owner.want(r, o, 422, "cannot_disable_self")
		if _, err := w.d.Owner.Exec(ctx, `update memberships set status = 'disabled' where business_id = $1 and role = 'owner' and id <> $2`, w.biz, ownerID); err != nil {
			t.Fatal(err)
		}
		r, o = owner.send("PATCH", "/v1/staff/"+ownerID, `{"status":"disabled"}`, h(owner)...)
		owner.want(r, o, 422, "last_owner")
		var otherMember uuid.UUID
		if err := w.d.Owner.QueryRow(ctx, `select id from memberships where business_id = $1 limit 1`, w.other).Scan(&otherMember); err != nil {
			t.Fatal(err)
		}
		r, o = owner.send("PATCH", "/v1/staff/"+otherMember.String(), `{"display_name":"x"}`, h(owner)...)
		owner.want(r, o, 404, "not_found")
	})
}

type httpResp struct{ status int }

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
