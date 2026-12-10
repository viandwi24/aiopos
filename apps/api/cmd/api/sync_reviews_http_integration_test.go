//go:build integration

package main

// "Perlu ditinjau" over HTTP (US-143): the owner sees rejected and flagged mutations of every
// device, a manager limited to outlet A only those of A, and resolving is audited once.

import (
	"testing"

	"github.com/google/uuid"
)

func TestSyncReviewsOverHTTP(t *testing.T) {
	s := newScopeWorld(t)
	h := s.scopeHeaders
	receipt := func(dev uuid.UUID, seq int, result, code string) uuid.UUID {
		id := uuid.New()
		s.exec(t, `insert into sync_receipts (mutation_id, business_id, device_id, device_seq, type, result, error_code, summary)
			values ($1, $2, $3, $4, 'order.complete', $5, $6, $7)`, id, s.biz, dev, seq, result, code,
			`{"order_number":"K1-0009","total":25000,"actor_id":"`+s.staffA.String()+`"}`)
		return id
	}
	a := receipt(s.devA, 1, "rejected", "invalid_payload")
	b := receipt(s.devB, 1, "needs_review", "total_mismatch")
	receipt(s.devA, 2, "applied", "")

	t.Run("the owner sees both outlets, the restricted manager only A", func(t *testing.T) {
		r, o := s.owner.send("GET", "/v1/sync/reviews", "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		if got := itemField(o, "mutation_id"); len(got) != 2 || !contains(got, a) || !contains(got, b) || o["open_count"] != float64(2) {
			t.Fatalf("owner list = %v", o)
		}
		r, o = s.mgr.send("GET", "/v1/sync/reviews", "", h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		if got := itemField(o, "mutation_id"); len(got) != 1 || got[0] != a.String() || o["open_count"] != float64(1) {
			t.Fatalf("manager list = %v", o)
		}
		item := o["items"].([]any)[0].(map[string]any)
		if item["actor_name"] != "Kasir A" || item["device_code"] != "K1" || item["summary"].(map[string]any)["total"] != float64(25000) {
			t.Fatalf("item = %v", item)
		}
		r, o = s.mgr.send("GET", "/v1/sync/reviews?outlet_id="+s.outB.String(), "", h(s.mgr)...)
		s.mgr.want(r, o, 403, "outlet_out_of_scope")
		r, o = s.mgr.send("GET", "/v1/sync/reviews/"+b.String(), "", h(s.mgr)...)
		s.mgr.want(r, o, 404, "not_found")
		r, o = s.mgr.send("POST", "/v1/sync/reviews/"+b.String()+"/resolve", `{"note":"x"}`, h(s.mgr)...)
		s.mgr.want(r, o, 404, "not_found")
	})

	t.Run("resolving is once and audited", func(t *testing.T) {
		r, o := s.mgr.send("POST", "/v1/sync/reviews/"+a.String()+"/resolve", `{"note":"Sudah dibetulkan di kasir"}`, h(s.mgr)...)
		s.mgr.want(r, o, 200, "")
		if o["status"] != "resolved" || o["note"] != "Sudah dibetulkan di kasir" || o["resolver_name"] != "Manajer A" {
			t.Fatalf("resolved = %v", o)
		}
		r, o = s.owner.send("POST", "/v1/sync/reviews/"+a.String()+"/resolve", ``, h(s.owner)...)
		s.owner.want(r, o, 200, "")
		if o["note"] != "Sudah dibetulkan di kasir" {
			t.Fatalf("second resolve changed it: %v", o)
		}
		var n int
		if err := s.d.Owner.QueryRow(s.ctx, `select count(*) from audit_log where action = 'sync.review.resolve' and target_id = $1`, a).Scan(&n); err != nil || n != 1 {
			t.Fatalf("audit entries = %d (%v), want 1", n, err)
		}
		r, o = s.owner.send("GET", "/v1/sync/reviews?status=open", "", h(s.owner)...)
		s.owner.want(r, o, 200, "")
		if got := itemField(o, "mutation_id"); len(got) != 1 || got[0] != b.String() || o["open_count"] != float64(1) {
			t.Fatalf("open after resolve = %v", o)
		}
		r, o = s.owner.send("POST", "/v1/sync/reviews/"+b.String()+"/resolve", `{}`, h(s.owner)...)
		s.owner.want(r, o, 200, "")
	})

	t.Run("a cashier account may not read the list", func(t *testing.T) {
		cashier := s.newBrowser(t)
		user := cashier.signUp("084444444444", "rahasia-kasir")
		s.exec(t, `insert into memberships (id, business_id, user_id, display_name, role, permissions_remove)
			values (gen_random_uuid(), $1, $2, 'Kasir web', 'cashier', '{}')`, s.biz, user)
		r, o := cashier.send("GET", "/v1/sync/reviews", "", h(cashier)...)
		cashier.want(r, o, 403, "forbidden")
	})
}
