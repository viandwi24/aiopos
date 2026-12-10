//go:build integration

package main

// Outlet scope over HTTP (issue #143): a manager limited to outlet A reads and changes nothing of
// outlet B through any admin API, while the owner still does everything. Real auth guard, real
// domains, real Postgres. Every check below fails if auth.OutletScope stops denying (see the
// "helper disabled" note in the PR).

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
)

type scopeWorld struct {
	*authWorld
	ctx          context.Context
	outA, outB   uuid.UUID
	ownerMember  uuid.UUID
	owner, mgr   *browser
	staffA       uuid.UUID // works in A only
	staffB       uuid.UUID // works in B only
	staffAB      uuid.UUID // works in A and B
	staffAll     uuid.UUID // works in every outlet
	devA, devB   uuid.UUID
	scopeHeaders func(b *browser, extra ...string) []string
}

func (s *scopeWorld) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := s.d.Owner.Exec(s.ctx, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (s *scopeWorld) newOutlet(t *testing.T, code, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	s.exec(t, `insert into outlets (id, business_id, code, name) values ($1, $2, $3, $4)`, id, s.biz, code, name)
	return id
}

func (s *scopeWorld) newDevice(t *testing.T, outlet uuid.UUID, code string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	s.exec(t, `insert into devices (id, business_id, outlet_id, code, name, platform, token_hash, paired_by)
		values ($1, $2, $3, $4, 'Tablet', 'web', $5, $6)`, id, s.biz, outlet, code, "hash-"+id.String(), s.ownerMember)
	return id
}

func (s *scopeWorld) newStaff(t *testing.T, name string, all bool, outlets ...uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	s.exec(t, `insert into memberships (id, business_id, display_name, role, all_outlets, pin_hash, pin_length) values ($1, $2, $3, 'cashier', $4, 'x', 4)`, id, s.biz, name, all)
	for _, o := range outlets {
		s.exec(t, `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, s.biz, id, o)
	}
	return id
}

func newScopeWorld(t *testing.T) *scopeWorld {
	t.Helper()
	s := &scopeWorld{authWorld: newCatalogWorld(t), ctx: context.Background()}
	s.owner = s.newBrowser(t)
	ownerUser := s.owner.signUp("081111111111", "rahasia-owner")
	s.ownerMember = uuid.New()
	s.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, permissions_remove)
		values ($1, $2, $3, 'Pemilik', 'owner', '{}')`, s.ownerMember, s.biz, ownerUser)
	s.outA, s.outB = s.newOutlet(t, "SA", "Cabang A"), s.newOutlet(t, "SB", "Cabang B")

	s.mgr = s.newBrowser(t)
	mgrUser := s.mgr.signUp("083333333333", "rahasia-manager")
	mgrMember := uuid.New()
	s.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, all_outlets, permissions_remove)
		values ($1, $2, $3, 'Manajer A', 'manager', false, '{}')`, mgrMember, s.biz, mgrUser)
	s.exec(t, `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, s.biz, mgrMember, s.outA)

	s.staffA = s.newStaff(t, "Kasir A", false, s.outA)
	s.staffB = s.newStaff(t, "Kasir B", false, s.outB)
	s.staffAB = s.newStaff(t, "Kasir AB", false, s.outA, s.outB)
	s.staffAll = s.newStaff(t, "Kasir semua", true)
	s.devA, s.devB = s.newDevice(t, s.outA, "K1"), s.newDevice(t, s.outB, "K1")
	s.scopeHeaders = func(b *browser, extra ...string) []string {
		return append([]string{"X-Business-Id", s.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString()}, extra...)
	}
	return s
}

func itemField(o map[string]any, field string) (got []string) {
	items, _ := o["items"].([]any)
	for _, it := range items {
		if v, ok := it.(map[string]any)[field].(string); ok {
			got = append(got, v)
		}
	}
	return got
}

func contains(list []string, id uuid.UUID) bool {
	for _, v := range list {
		if v == id.String() {
			return true
		}
	}
	return false
}

func TestOutletScopeOverHTTP(t *testing.T) {
	s := newScopeWorld(t)
	h := s.scopeHeaders

	t.Run("outlets: a restricted manager lists only their own outlet, the owner all", func(t *testing.T) {
		r, o := s.mgr.send("GET", "/v1/outlets", "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		got := itemField(o, "id")
		if len(got) != 1 || got[0] != s.outA.String() {
			t.Fatalf("manager sees outlets %v, want only %s", got, s.outA)
		}
		r, o = s.owner.send("GET", "/v1/outlets", "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		if got := itemField(o, "id"); !contains(got, s.outA) || !contains(got, s.outB) {
			t.Fatalf("owner sees %v", got)
		}
	})

	t.Run("devices list: no filter shows only the outlet in scope; B is refused", func(t *testing.T) {
		r, o := s.mgr.send("GET", "/v1/devices", "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		if got := itemField(o, "id"); !contains(got, s.devA) || contains(got, s.devB) {
			t.Fatalf("manager sees devices %v (A %s, B %s)", got, s.devA, s.devB)
		}
		for _, outlet := range itemField(o, "outlet_id") {
			if outlet != s.outA.String() {
				t.Fatalf("manager sees a device of outlet %s", outlet)
			}
		}
		r, o = s.mgr.send("GET", "/v1/devices?outlet_id="+s.outB.String(), "", h(s.mgr)...)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = s.mgr.send("GET", "/v1/devices?outlet_id="+s.outA.String(), "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		if got := itemField(o, "id"); len(got) != 1 || got[0] != s.devA.String() {
			t.Fatalf("outlet A filter gives %v", got)
		}

		r, o = s.owner.send("GET", "/v1/devices", "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		if got := itemField(o, "id"); !contains(got, s.devA) || !contains(got, s.devB) {
			t.Fatalf("owner sees devices %v", got)
		}
		r, o = s.owner.send("GET", "/v1/devices?outlet_id="+s.outB.String(), "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
	})

	t.Run("pairing codes: not for outlet B", func(t *testing.T) {
		r, o := s.mgr.newCode(s.biz, s.outB)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		var codes int
		_ = s.d.Owner.QueryRow(s.ctx, `select count(*) from device_pairing_codes where business_id = $1 and outlet_id = $2`, s.biz, s.outB).Scan(&codes)
		if codes != 0 {
			t.Fatalf("a code for outlet B was made")
		}
		r, o = s.mgr.newCode(s.biz, s.outA)
		s.mgr.want(r, o, 201, "")
		r, o = s.owner.newCode(s.biz, s.outB)
		s.owner.want(r, o, 201, "")
	})

	t.Run("revoke: not a device of outlet B", func(t *testing.T) {
		r, o := s.mgr.send("POST", "/v1/devices/"+s.devB.String()+"/revoke", "", h(s.mgr)...)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		var revoked bool
		_ = s.d.Owner.QueryRow(s.ctx, `select revoked_at is not null from devices where id = $1`, s.devB).Scan(&revoked)
		if revoked {
			t.Fatal("the manager revoked a device of outlet B")
		}
		// reject_held does not get around it.
		r, o = s.mgr.send("POST", "/v1/devices/"+s.devB.String()+"/revoke", `{"reject_held":true}`, h(s.mgr)...)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")

		devA2, devB2 := s.newDevice(t, s.outA, "K2"), s.newDevice(t, s.outB, "K2")
		r, o = s.mgr.send("POST", "/v1/devices/"+devA2.String()+"/revoke", "", h(s.mgr)...)
		s.mgr.want(r, o, 204, "")
		r, o = s.owner.send("POST", "/v1/devices/"+devB2.String()+"/revoke", "", h(s.owner)...)
		s.owner.want(r, o, 204, "")
	})

	t.Run("held mutations: not read and not decided for a device of outlet B", func(t *testing.T) {
		r, o := s.mgr.send("GET", "/v1/devices/"+s.devB.String()+"/held-mutations", "", h(s.mgr)...)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		for _, decision := range []string{"accept", "reject"} {
			r, o = s.mgr.send("POST", "/v1/devices/"+s.devB.String()+"/held-mutations/resolve", `{"decision":"`+decision+`"}`, h(s.mgr)...)
			s.mgr.want(r, o, 403, "outlet_out_of_scope")
		}
		r, o = s.mgr.send("GET", "/v1/devices/"+s.devA.String()+"/held-mutations", "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		r, o = s.owner.send("GET", "/v1/devices/"+s.devB.String()+"/held-mutations", "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		r, o = s.owner.send("POST", "/v1/devices/"+s.devB.String()+"/held-mutations/resolve", `{"decision":"reject"}`, h(s.owner)...)
		s.owner.want(r, o, 200, "")
	})

	t.Run("staff list: only people who work in outlet A or everywhere, outlets cut to the scope", func(t *testing.T) {
		r, o := s.mgr.send("GET", "/v1/staff", "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		got := itemField(o, "id")
		if !contains(got, s.staffA) || !contains(got, s.staffAB) || !contains(got, s.staffAll) {
			t.Fatalf("manager does not see staff of A: %v", got)
		}
		if contains(got, s.staffB) {
			t.Fatalf("manager sees a person who works only in outlet B")
		}
		for _, it := range o["items"].([]any) {
			m := it.(map[string]any)
			for _, id := range m["outlet_ids"].([]any) {
				if id != s.outA.String() {
					t.Fatalf("%v shows outlet %v outside the scope", m["display_name"], id)
				}
			}
		}
		r, o = s.owner.send("GET", "/v1/staff", "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		got = itemField(o, "id")
		if !contains(got, s.staffB) || !contains(got, s.staffA) {
			t.Fatalf("owner sees %v", got)
		}
		for _, it := range o["items"].([]any) {
			m := it.(map[string]any)
			if m["id"] == s.staffAB.String() && len(m["outlet_ids"].([]any)) != 2 {
				t.Fatalf("owner sees %v for a person of two outlets", m["outlet_ids"])
			}
		}
	})

	create := func(b *browser, outlets, all string) (*http.Response, map[string]any) {
		body := `{"id":"` + uuid.NewString() + `","display_name":"Baru","role":"cashier","pin":"` + pinFor() + `","all_outlets":` + all + `,"outlet_ids":` + outlets + `}`
		return b.send("POST", "/v1/staff", body, h(b)...)
	}
	t.Run("staff create: only for outlet A, never everywhere", func(t *testing.T) {
		r, o := create(s.mgr, `["`+s.outB.String()+`"]`, "false")
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = create(s.mgr, `["`+s.outA.String()+`","`+s.outB.String()+`"]`, "false")
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = create(s.mgr, `[]`, "true")
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = create(s.mgr, `["`+s.outA.String()+`"]`, "false")
		s.mgr.want(r, o, 201, "")
		r, o = create(s.owner, `["`+s.outB.String()+`"]`, "false")
		s.owner.want(r, o, 201, "")
	})

	patch := func(b *browser, id uuid.UUID, body string) (*http.Response, map[string]any) {
		return b.send("PATCH", "/v1/staff/"+id.String(), body, h(b)...)
	}
	t.Run("staff patch: only staff wholly inside outlet A, only with outlets of A", func(t *testing.T) {
		for name, id := range map[string]uuid.UUID{"only B": s.staffB, "A and B": s.staffAB, "everywhere": s.staffAll} {
			r, o := patch(s.mgr, id, `{"display_name":"Diubah"}`)
			if r.StatusCode != 403 || o["code"] != "outlet_out_of_scope" {
				t.Fatalf("%s: %d %v", name, r.StatusCode, o)
			}
			var dn string
			_ = s.d.Owner.QueryRow(s.ctx, `select display_name from memberships where id = $1`, id).Scan(&dn)
			if dn == "Diubah" {
				t.Fatalf("%s: the name changed", name)
			}
		}
		// Moving someone of A to B, or to everywhere, is out of scope too.
		r, o := patch(s.mgr, s.staffA, `{"outlet_ids":["`+s.outB.String()+`"]}`)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = patch(s.mgr, s.staffA, `{"all_outlets":true}`)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		var all bool
		_ = s.d.Owner.QueryRow(s.ctx, `select all_outlets from memberships where id = $1`, s.staffA).Scan(&all)
		if all {
			t.Fatal("staff of A was given every outlet")
		}
		r, o = patch(s.mgr, s.staffA, `{"display_name":"Kasir A baru"}`)
		s.mgr.want(r, o, 200, "")

		for _, id := range []uuid.UUID{s.staffB, s.staffAB, s.staffAll} {
			r, o = patch(s.owner, id, `{"display_name":"Oleh pemilik"}`)
			s.owner.want(r, o, 200, "")
		}
	})

	t.Run("reports: an outlet outside the scope is refused before anything runs", func(t *testing.T) {
		q := "/v1/reports/sales-summary?from=2026-12-01&to=2026-12-02&outlet_id="
		r, o := s.mgr.send("GET", q+s.outB.String(), "", h(s.mgr)...)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = s.mgr.send("GET", q+s.outA.String(), "", h(s.mgr)...)
		if r.StatusCode == 403 {
			t.Fatalf("the manager's own outlet is refused: %v", o)
		}
		r, o = s.owner.send("GET", q+s.outB.String(), "", h(s.owner)...)
		if r.StatusCode == 403 {
			t.Fatalf("the owner is refused: %v", o)
		}
	})

	t.Run("a manager of all outlets is not limited", func(t *testing.T) {
		all := s.newBrowser(t)
		u := all.signUp("085555555555", "rahasia-semua")
		s.w(t, u)
		r, o := all.send("GET", "/v1/devices", "", h(all)...)
		all.want(r, o, 200, "")
		if got := itemField(o, "id"); !contains(got, s.devA) || !contains(got, s.devB) {
			t.Fatalf("all-outlets manager sees %v", got)
		}
		r, o = all.send("GET", "/v1/devices?outlet_id="+s.outB.String(), "", h(all)...)
		all.want(r, o, 200, "")
	})

	t.Run("a member without outlets sees nothing and may touch nothing", func(t *testing.T) {
		none := s.newBrowser(t)
		u := none.signUp("086666666666", "rahasia-kosong")
		s.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, all_outlets, permissions_remove)
			values (gen_random_uuid(), $1, $2, 'Tanpa outlet', 'manager', false, '{}')`, s.biz, u)
		r, o := none.send("GET", "/v1/devices", "", h(none)...)
		none.want(r, o, 200, "")
		if got := itemField(o, "id"); len(got) != 0 {
			t.Fatalf("a member without outlets sees devices %v", got)
		}
		r, o = none.send("GET", "/v1/outlets", "", h(none)...)
		none.want(r, o, 200, "")
		if got := itemField(o, "id"); len(got) != 0 {
			t.Fatalf("a member without outlets sees outlets %v", got)
		}
		r, o = none.newCode(s.biz, s.outA)
		none.want(r, o, 403, "outlet_out_of_scope")
	})
}

func TestOutletScopeInsights(t *testing.T) {
	s := newScopeWorld(t)
	h := s.scopeHeaders
	s.exec(t, `insert into business_modules (business_id, module_key, status) values ($1, 'insights.daily_tally', 'active')
		on conflict (business_id, module_key) do update set status = 'active'`, s.biz)
	hour := s.clk.t.UTC().Truncate(time.Hour)
	s.exec(t, `insert into insights_daily_tally (business_id, outlet_id, hour_start, order_count, revenue) values
		($1, $2, $4, 2, 20000), ($1, $3, $4, 5, 50000)`, s.biz, s.outA, s.outB, hour)
	url := "/v1/insights/daily-tally?date=" + s.clk.t.UTC().Format("2006-01-02")

	t.Run("a limited manager's total is their own outlets only", func(t *testing.T) {
		r, o := s.mgr.send("GET", url, "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		if o["order_count"] != float64(2) || o["revenue"] != float64(20000) {
			t.Fatalf("manager of A sees %v orders, revenue %v; want only outlet A (2, 20000)", o["order_count"], o["revenue"])
		}
	})
	t.Run("the owner still sees the whole business", func(t *testing.T) {
		r, o := s.owner.send("GET", url, "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		if o["order_count"] != float64(7) || o["revenue"] != float64(70000) {
			t.Fatalf("owner sees %v orders, revenue %v; want 7, 70000", o["order_count"], o["revenue"])
		}
	})
	t.Run("asking for another outlet is refused, for their own it is narrowed", func(t *testing.T) {
		r, o := s.mgr.send("GET", url+"&outlet_id="+s.outB.String(), "", h(s.mgr)...)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = s.mgr.send("GET", url+"&outlet_id="+s.outA.String(), "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		if o["order_count"] != float64(2) {
			t.Fatalf("outlet A alone: %v", o["order_count"])
		}
		r, o = s.owner.send("GET", url+"&outlet_id="+s.outB.String(), "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		if o["order_count"] != float64(5) {
			t.Fatalf("owner, outlet B alone: %v", o["order_count"])
		}
	})
	t.Run("a member without outlets sees an empty day", func(t *testing.T) {
		none := s.newBrowser(t)
		u := none.signUp("085555555555", "rahasia-none")
		s.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, all_outlets, permissions_remove)
			values (gen_random_uuid(), $1, $2, 'Tanpa outlet', 'manager', false, '{}')`, s.biz, u)
		r, o := none.send("GET", url, "", h(none)...)
		none.want(r, o, 200, "")
		if o["order_count"] != float64(0) || o["revenue"] != float64(0) {
			t.Fatalf("a member without outlets sees %v orders", o["order_count"])
		}
	})
}

// w makes the account a manager of every outlet.
func (s *scopeWorld) w(t *testing.T, user uuid.UUID) {
	t.Helper()
	s.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, all_outlets, permissions_remove)
		values (gen_random_uuid(), $1, $2, 'Manajer semua', 'manager', true, '{}')`, s.biz, user)
}

var pinCounter = 482100

// pinFor gives a six-digit PIN nobody has used yet in this test (PINs are unique per business).
func pinFor() string {
	pinCounter++
	return strconv.Itoa(pinCounter)
}

// Marketplace shops sell from one outlet: a manager limited to outlet A connects, lists and manages only A's shops.
func TestOutletScopeMarketplace(t *testing.T) {
	s := newScopeWorld(t)
	h := s.scopeHeaders
	s.exec(t, `insert into business_modules (business_id, module_key, status) values ($1, 'sales.marketplace', 'active')
		on conflict (business_id, module_key) do update set status = 'active'`, s.biz)
	shopA, shopB, listB := uuid.New(), uuid.New(), uuid.New()
	body := func(id, outlet uuid.UUID, ref string) string {
		return `{"id":"` + id.String() + `","name":"Toko ` + ref + `","shop_ref":"` + ref + `","outlet_id":"` + outlet.String() + `"}`
	}
	r, o := s.owner.send("POST", "/v1/marketplace/shops", body(shopA, s.outA, "scope-a"), h(s.owner)...)
	s.owner.want(r, o, 201, "")
	r, o = s.owner.send("POST", "/v1/marketplace/shops", body(shopB, s.outB, "scope-b"), h(s.owner)...)
	s.owner.want(r, o, 201, "")
	r, o = s.owner.send("POST", "/v1/marketplace/shops/"+shopB.String()+"/listings",
		`{"id":"`+listB.String()+`","listing_ref":"L-B","title":"Barang B"}`, h(s.owner)...)
	s.owner.want(r, o, 201, "")

	r, o = s.mgr.send("GET", "/v1/marketplace/shops", "", h(s.mgr)...)
	s.mgr.want(r, o, 200, "")
	shops, _ := o["shops"].([]any)
	if len(shops) != 1 || shops[0].(map[string]any)["id"] != shopA.String() {
		t.Fatalf("manager sees shops %v, want only outlet A's", shops)
	}
	r, o = s.mgr.send("POST", "/v1/marketplace/shops", body(uuid.New(), s.outB, "scope-x"), h(s.mgr)...)
	s.mgr.want(r, o, 403, "outlet_out_of_scope")
	r, o = s.mgr.send("POST", "/v1/marketplace/shops", body(uuid.New(), s.outA, "scope-y"), h(s.mgr)...)
	s.mgr.want(r, o, 201, "")
	r, o = s.mgr.send("PATCH", "/v1/marketplace/shops/"+shopB.String(), `{"name":"Dicuri"}`, h(s.mgr)...)
	s.mgr.want(r, o, 404, "shop_not_found")
	r, o = s.mgr.send("PATCH", "/v1/marketplace/shops/"+shopA.String(), `{"outlet_id":"`+s.outB.String()+`"}`, h(s.mgr)...)
	s.mgr.want(r, o, 403, "outlet_out_of_scope")
	r, o = s.mgr.send("GET", "/v1/marketplace/shops/"+shopB.String()+"/listings", "", h(s.mgr)...)
	s.mgr.want(r, o, 404, "shop_not_found")
	r, o = s.mgr.send("POST", "/v1/marketplace/listings/"+listB.String()+"/push", "", h(s.mgr)...)
	s.mgr.want(r, o, 404, "shop_not_found")
	r, o = s.mgr.send("GET", "/v1/marketplace/shops/"+shopA.String()+"/listings", "", h(s.mgr)...)
	s.mgr.want(r, o, 200, "")
	r, o = s.owner.send("GET", "/v1/marketplace/shops", "", h(s.owner)...)
	s.owner.want(r, o, 200, "")
	if all, _ := o["shops"].([]any); len(all) < 3 {
		t.Fatalf("owner sees %d shops, want at least the 3 made here", len(all))
	}
}
