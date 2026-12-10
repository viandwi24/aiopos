//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestOutletsOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	first := w.outlet(t, w.biz)

	var second, archived uuid.UUID
	if err := w.d.Owner.QueryRow(ctx, `insert into outlets (id, business_id, code, name) values (gen_random_uuid(), $1, 'ZZ', 'Cabang Zeta') returning id`, w.biz).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if err := w.d.Owner.QueryRow(ctx, `insert into outlets (id, business_id, code, name, archived_at) values (gen_random_uuid(), $1, 'AA', 'Tutup', now()) returning id`, w.biz).Scan(&archived); err != nil {
		t.Fatal(err)
	}
	var firstCode string
	_ = w.d.Owner.QueryRow(ctx, `select code from outlets where id = $1`, first).Scan(&firstCode)

	ids := func(o map[string]any) (got []string) {
		for _, it := range o["items"].([]any) {
			m := it.(map[string]any)
			if m["name"] == "" || m["code"] == "" {
				t.Errorf("outlet without name or code: %v", m)
			}
			if len(m) != 6 || m["archived_at"] != nil {
				t.Errorf("outlet has %d fields, want id, name, code, address, phone, archived_at (null): %v", len(m), m)
			}
			got = append(got, m["id"].(string))
		}
		return got
	}
	has := func(got []string, id uuid.UUID) bool {
		for _, g := range got {
			if g == id.String() {
				return true
			}
		}
		return false
	}

	t.Run("an owner sees every active outlet of the business, and only those", func(t *testing.T) {
		r, o := owner.send("GET", "/v1/outlets", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		got := ids(o)
		if !has(got, first) || !has(got, second) || has(got, archived) {
			t.Fatalf("outlets = %v (first %s, second %s, archived %s)", got, first, second, archived)
		}
		for _, other := range []uuid.UUID{w.outlet(t, w.other)} {
			if has(got, other) {
				t.Fatalf("an outlet of another business is listed")
			}
		}
		// By code.
		prev := ""
		for _, it := range o["items"].([]any) {
			c := it.(map[string]any)["code"].(string)
			if c < prev {
				t.Fatalf("not ordered by code: %q after %q", c, prev)
			}
			prev = c
		}
	})

	t.Run("a manager limited to some outlets sees only those", func(t *testing.T) {
		mgr := w.newBrowser(t)
		mid := mgr.signUp("083333333333", "rahasia-manager")
		var membership uuid.UUID
		if err := w.d.Owner.QueryRow(ctx, `insert into memberships (id, business_id, user_id, display_name, role, all_outlets)
			values (gen_random_uuid(), $1, $2, 'Mgr', 'manager', false) returning id`, w.biz, mid).Scan(&membership); err != nil {
			t.Fatal(err)
		}
		if _, err := w.d.Owner.Exec(ctx, `insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, w.biz, membership, second); err != nil {
			t.Fatal(err)
		}
		r, o := mgr.send("GET", "/v1/outlets", "", "X-Business-Id", w.biz.String())
		mgr.want(r, o, 200, "")
		if got := ids(o); len(got) != 1 || got[0] != second.String() {
			t.Fatalf("manager sees %v, want only %s", got, second)
		}
		// Whatever the list shows, a code can be made for it; for the others it cannot.
		r, o = mgr.newCode(w.biz, second)
		mgr.want(r, o, 201, "")
		r, o = mgr.newCode(w.biz, first)
		mgr.want(r, o, 403, "outlet_out_of_scope")
	})

	t.Run("a cashier is refused, a stranger is not let in, another business sees its own", func(t *testing.T) {
		cashier := w.newBrowser(t)
		w.member(t, w.biz, cashier.signUp("082222222222", "rahasia-kasir"), "cashier")
		r, o := cashier.send("GET", "/v1/outlets", "", "X-Business-Id", w.biz.String())
		cashier.want(r, o, 403, "forbidden")

		anon := w.newBrowser(t)
		r, o = anon.send("GET", "/v1/outlets", "", "X-Business-Id", w.biz.String())
		anon.want(r, o, 401, "")

		other := w.newBrowser(t)
		w.member(t, w.other, other.signUp("084444444444", "rahasia-lain"), "owner")
		r, o = other.send("GET", "/v1/outlets", "", "X-Business-Id", w.other.String())
		other.want(r, o, 200, "")
		if got := ids(o); has(got, first) || has(got, second) || len(got) == 0 {
			t.Fatalf("another business sees %v", got)
		}
		r, o = other.send("GET", "/v1/outlets", "", "X-Business-Id", w.biz.String())
		other.want(r, o, 403, "")
	})
}
