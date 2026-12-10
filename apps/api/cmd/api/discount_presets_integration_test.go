//go:build integration

package main

// PAR-02: the owner or manager keeps ready-made discounts and the tablet receives the enabled ones through
// sync (entity discount_preset); a disabled or archived one arrives as archive. A preset is only data: a sale
// that carries its discount is judged as any discount (CORE-12). Real Postgres, the admin API and the device
// API as main.go wires them.

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/sales"
	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/platform/tenant"
)

func TestPAR02DiscountPresetsManagedByTheOwnerReachTheTablet(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081311111121", "rahasia-owner"), "owner")
	manager := w.newBrowser(t)
	w.member(t, w.biz, manager.signUp("081322222232", "rahasia-manager"), "manager")
	supervisor := w.newBrowser(t)
	w.member(t, w.biz, supervisor.signUp("081333333343", "rahasia-spv"), "supervisor")
	tablet := w.newBrowser(t)

	call := func(b *browser, method, path, body string) (int, map[string]any) {
		t.Helper()
		r, o := b.send(method, path, body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString())
		return r.StatusCode, o
	}
	pull := func(cursor int64) (map[string]map[string]any, int64) {
		t.Helper()
		r, o := tablet.send("GET", fmt.Sprintf("/v1/sync/pull?cursor=%d", cursor), "", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", w.biz.String())
		tablet.want(r, o, 200, "")
		got := map[string]map[string]any{}
		for _, c := range o["changes"].([]any) {
			ch := c.(map[string]any)
			if ch["entity"] == "discount_preset" {
				got[ch["entity_id"].(string)] = ch
			}
		}
		return got, int64(o["cursor"].(float64))
	}
	var base int64
	if err := w.d.Owner.QueryRow(ctx, `select coalesce(max(seq), 0) from change_log where business_id = $1`, w.biz).Scan(&base); err != nil {
		t.Fatal(err)
	}

	// The generated tenant seed may hold a preset of its own: count from what is there.
	st, o := call(owner, "GET", "/v1/discount-presets", "")
	if st != 200 {
		t.Fatalf("list: %d %v", st, o)
	}
	var seeded []string
	for _, it := range o["items"].([]any) {
		seeded = append(seeded, it.(map[string]any)["id"].(string))
	}
	n0 := len(seeded)
	// Nothing was written through the API yet, so a tablet receives nothing new.
	if got, _ := pull(base); len(got) != 0 {
		t.Fatalf("a business that changed nothing sent %v", got)
	}

	// Owner and manager hold discount.manage; a supervisor and a tablet do not.
	if st, o := call(supervisor, "POST", "/v1/discount-presets", `{"name":"X","kind":"percent","value":500}`); st != 403 {
		t.Fatalf("supervisor create: %d %v", st, o)
	}
	if st, o := call(supervisor, "GET", "/v1/discount-presets", ""); st != 403 {
		t.Fatalf("supervisor list: %d %v", st, o)
	}

	st, o = call(owner, "POST", "/v1/discount-presets", `{"name":"  Member 10%  ","kind":"percent","value":1000}`)
	if st != 201 || o["name"] != "Member 10%" || o["kind"] != "percent" || o["value"] != float64(1000) || o["scope"] != "both" || o["enabled"] != true {
		t.Fatalf("create percent: %d %v", st, o)
	}
	memberID := o["id"].(string)
	st, o = call(manager, "POST", "/v1/discount-presets", `{"name":"Potongan Rp5.000","kind":"amount","value":5000,"scope":"order"}`)
	if st != 201 || o["kind"] != "amount" || o["value"] != float64(5000) || o["scope"] != "order" || o["sort"].(float64) < 1 {
		t.Fatalf("create amount: %d %v", st, o)
	}
	cutID := o["id"].(string)

	// Validation: it must be a discount CORE-12 would accept.
	for name, body := range map[string]string{
		"over 100%":   `{"name":"A","kind":"percent","value":10001}`,
		"zero":        `{"name":"A","kind":"amount","value":0}`,
		"empty name":  `{"name":"  ","kind":"amount","value":100}`,
		"bad kind":    `{"name":"A","kind":"bogus","value":100}`,
		"long name":   `{"name":"` + fmt.Sprintf("%061d", 0) + `","kind":"amount","value":100}`,
		"bad scope":   `{"name":"A","kind":"amount","value":100,"scope":"x"}`,
		"percent 0":   `{"name":"A","kind":"percent","value":0}`,
		"missing val": `{"name":"A","kind":"percent"}`,
	} {
		if st, o := call(owner, "POST", "/v1/discount-presets", body); st != 422 && st != 400 {
			t.Fatalf("%s: %d %v", name, st, o)
		}
	}
	if st, o := call(owner, "POST", "/v1/discount-presets", `{"name":"member 10%","kind":"percent","value":500}`); st != 409 || o["code"] != "discount_preset_name_taken" {
		t.Fatalf("duplicate name: %d %v", st, o)
	}

	// The tablet gets both with the data of a plain discount.
	changes, cursor := pull(base)
	m, c := changes[memberID], changes[cutID]
	if m == nil || m["op"] != "upsert" || c == nil {
		t.Fatalf("pull = %v", changes)
	}
	if d := m["data"].(map[string]any); d["name"] != "Member 10%" || d["kind"] != "percent" || d["value"] != float64(1000) || d["scope"] != "both" {
		t.Fatalf("member data = %v", d)
	}

	// Switch one off: it arrives as archive; the change keeps the row.
	if st, o := call(owner, "PATCH", "/v1/discount-presets/"+cutID, `{"enabled":false}`); st != 200 || o["enabled"] != false {
		t.Fatalf("disable: %d %v", st, o)
	}
	if st, o := call(owner, "PATCH", "/v1/discount-presets/"+memberID, `{"value":1250,"name":"Member 12,5%"}`); st != 200 || o["value"] != float64(1250) {
		t.Fatalf("update: %d %v", st, o)
	}
	changes, cursor = pull(cursor)
	if changes[cutID] == nil || changes[cutID]["op"] != "archive" {
		t.Fatalf("a disabled preset must arrive as archive: %v", changes[cutID])
	}
	if changes[memberID] == nil || changes[memberID]["data"].(map[string]any)["value"] != float64(1250) {
		t.Fatalf("update not pulled: %v", changes[memberID])
	}
	// A rename into an existing name conflicts; an unknown id is 404.
	if st, o := call(owner, "PATCH", "/v1/discount-presets/"+cutID, `{"name":"member 12,5%"}`); st != 409 {
		t.Fatalf("rename to a taken name: %d %v", st, o)
	}
	if st, o := call(owner, "PATCH", "/v1/discount-presets/"+uuid.NewString(), `{"enabled":true}`); st != 404 || o["code"] != "discount_preset_not_found" {
		t.Fatalf("unknown: %d %v", st, o)
	}

	// Order: every live preset exactly once.
	if st, o := call(owner, "PUT", "/v1/discount-presets/order", `{"ids":["`+memberID+`"]}`); st != 422 || o["code"] != "discount_preset_order_mismatch" {
		t.Fatalf("partial order: %d %v", st, o)
	}
	order := `"` + cutID + `","` + memberID + `"`
	for _, id := range seeded {
		order += `,"` + id + `"`
	}
	if st, o := call(owner, "PUT", "/v1/discount-presets/order", `{"ids":[`+order+`]}`); st != 200 {
		t.Fatalf("reorder: %d %v", st, o)
	} else if items := o["items"].([]any); items[0].(map[string]any)["id"] != cutID {
		t.Fatalf("reorder result: %v", items)
	}

	// Archive: gone from the list, gone from the tablet, the row stays, the name is free again.
	if st, o := call(owner, "POST", "/v1/discount-presets/"+memberID+"/archive", ""); st != 200 {
		t.Fatalf("archive: %d %v", st, o)
	}
	if st, o := call(owner, "POST", "/v1/discount-presets/"+memberID+"/archive", ""); st != 404 {
		t.Fatalf("archive twice: %d %v", st, o)
	}
	changes, _ = pull(cursor)
	if changes[memberID] == nil || changes[memberID]["op"] != "archive" {
		t.Fatalf("an archived preset must arrive as archive: %v", changes[memberID])
	}
	var rows int
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from discount_presets where business_id = $1`, w.biz).Scan(&rows); err != nil || rows != n0+2 {
		t.Fatalf("rows %d %v (nothing is deleted)", rows, err)
	}
	if _, err := w.d.Owner.Exec(ctx, `delete from discount_presets where business_id = $1`, w.biz); err == nil {
		t.Fatal("a preset row was deleted")
	}
	if st, o := call(owner, "POST", "/v1/discount-presets", `{"name":"Member 12,5%","kind":"percent","value":1250}`); st != 201 {
		t.Fatalf("an archived name is free: %d %v", st, o)
	}
	if st, o := call(owner, "GET", "/v1/discount-presets", ""); st != 200 || len(o["items"].([]any)) != n0+2 {
		t.Fatalf("list after archive: %d %v", st, o)
	}

	// Audit: created, updated, reordered, archived.
	for _, action := range []string{"discount.preset_created", "discount.preset_updated", "discount.preset_reordered", "discount.preset_archived"} {
		var n int
		if err := w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where business_id = $1 and action = $2`, w.biz, action).Scan(&n); err != nil || n == 0 {
			t.Fatalf("no audit %s (%d, %v)", action, n, err)
		}
	}

	// Tenant isolation as pos_app: the other business sees none of it, and its own read is empty.
	svc := sales.NewPresets(tenant.New(w.d.App))
	if list, err := svc.List(ctx, w.other); err != nil {
		t.Fatalf("other business list: %v", err)
	} else {
		for _, p := range list {
			if p.ID.String() == cutID || p.ID.String() == memberID {
				t.Fatalf("the other business reads a preset of this one: %v", p)
			}
		}
	}
	if list, err := svc.List(ctx, w.biz); err != nil || len(list) != n0+2 {
		t.Fatalf("own list = %v %v", list, err)
	}
	if _, err := svc.Archive(ctx, w.other, uuid.MustParse(cutID), salesapi.PresetActor{}); err == nil {
		t.Fatal("another business archived a preset it does not own")
	}
}
