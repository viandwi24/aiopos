//go:build integration

package main

// Issue #152: what the owner changes in the settings reaches the tablet through sync pull, once, and
// a change that is refused writes nothing. Real Postgres, the admin API and the device API as main.go
// wires them.

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

func TestSettingsChangedByTheOwnerReachTheTablet(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	manager := w.newBrowser(t)
	w.member(t, w.biz, manager.signUp("082222222222", "rahasia-manager"), "manager")
	tablet := w.newBrowser(t)

	admin := func(b *browser, method, body string) (int, map[string]any) {
		t.Helper()
		r, o := b.send(method, "/v1/settings", body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString())
		return r.StatusCode, o
	}
	scalar := func(q string, args ...any) (n int) {
		t.Helper()
		if err := w.d.Owner.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	logRows := func() int {
		return scalar(`select count(*) from change_log where business_id = $1 and entity = 'settings'`, w.biz)
	}
	audits := func() int {
		return scalar(`select count(*) from audit_log where business_id = $1 and action = 'settings.updated'`, w.biz)
	}
	// pull is what the tablet does: everything after a cursor.
	pull := func(cursor int64) ([]map[string]any, int64) {
		t.Helper()
		r, o := tablet.send("GET", fmt.Sprintf("/v1/sync/pull?cursor=%d", cursor), "", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", w.biz.String())
		tablet.want(r, o, 200, "")
		var changes []map[string]any
		for _, c := range o["changes"].([]any) {
			changes = append(changes, c.(map[string]any))
		}
		return changes, int64(o["cursor"].(float64))
	}
	settingsIn := func(cs []map[string]any) (found []map[string]any) {
		for _, c := range cs {
			if c["entity"] == "settings" {
				found = append(found, c)
			}
		}
		return found
	}

	var base int64
	if err := w.d.Owner.QueryRow(ctx, `select coalesce(max(seq), 0) from change_log where business_id = $1`, w.biz).Scan(&base); err != nil {
		t.Fatal(err)
	}
	var otherTax int
	if err := w.d.Owner.QueryRow(ctx, `select tax_rate_bp from business_settings where business_id = $1`, w.other).Scan(&otherTax); err != nil {
		t.Fatal(err)
	}

	t.Run("only the owner reads or changes the settings", func(t *testing.T) {
		for _, method := range []string{"GET", "PATCH"} {
			body := ""
			if method == "PATCH" {
				body = `{"tax_rate_bp":1}`
			}
			if st, o := admin(manager, method, body); st != 403 {
				t.Fatalf("manager %s: %d %v", method, st, o)
			}
		}
		if logRows() != 0 || audits() != 0 {
			t.Fatal("a refused call wrote a change")
		}
	})

	t.Run("a new tax rate is pulled once, without the server-side fields", func(t *testing.T) {
		st, cur := admin(owner, "GET", "")
		if st != 200 {
			t.Fatalf("get: %d %v", st, cur)
		}
		if _, ok := cur["cash_variance_note_threshold"]; !ok {
			t.Fatalf("the admin sees every setting: %v", cur)
		}
		rate := 1100
		if int(cur["tax_rate_bp"].(float64)) == rate {
			rate = 1200
		}
		st, o := admin(owner, "PATCH", fmt.Sprintf(`{"tax_rate_bp":%d}`, rate))
		if st != 200 || int(o["tax_rate_bp"].(float64)) != rate {
			t.Fatalf("patch: %d %v", st, o)
		}
		if o["service_charge_bp"] != cur["service_charge_bp"] || o["receipt_footer"] != cur["receipt_footer"] {
			t.Fatalf("a field that was not sent changed: %v -> %v", cur, o)
		}

		changes, next := pull(base)
		got := settingsIn(changes)
		if len(got) != 1 {
			t.Fatalf("pull carries %d settings changes, want exactly 1: %v", len(got), changes)
		}
		c := got[0]
		data, _ := c["data"].(map[string]any)
		if c["entity_id"] != w.biz.String() || c["op"] != "upsert" || data == nil || int(data["tax_rate_bp"].(float64)) != rate {
			t.Fatalf("settings change = %v", c)
		}
		for _, k := range []string{"cash_variance_note_threshold", "business_id"} {
			if _, leaked := data[k]; leaked {
				t.Fatalf("the tablet received %q: %v", k, data)
			}
		}
		// The business type is the one server-owned setting tablets do need (issue #19): a key, never a label.
		if pr, _ := data["preset"].(string); pr != "fnb" && pr != "retail" && pr != "service" && pr != "other" {
			t.Fatalf("the tablet's settings carry preset %v, want one of the four keys: %v", data["preset"], data)
		}
		if rows := scalar(`select count(*) from change_log where business_id = $1 and entity = 'settings' and entity_id = $1 and outlet_id is null and op = 'upsert'`, w.biz); rows != 1 {
			t.Fatalf("change_log rows = %d, want 1 (business id, no outlet, upsert)", rows)
		}
		var audit string
		if err := w.d.Owner.QueryRow(ctx, `select data::text from audit_log where business_id = $1 and action = 'settings.updated'`, w.biz).Scan(&audit); err != nil {
			t.Fatal(err)
		}
		var entry struct {
			Changes []struct {
				Field    string
				From, To float64
			}
		}
		if err := json.Unmarshal([]byte(audit), &entry); err != nil || len(entry.Changes) != 1 || entry.Changes[0].Field != "tax_rate_bp" {
			t.Fatalf("audit = %s (%v)", audit, err)
		}
		if c := entry.Changes[0]; c.From != cur["tax_rate_bp"].(float64) || c.To != float64(rate) {
			t.Fatalf("audit lacks the old and new rate: %s", audit)
		}
		if again, _ := pull(next); len(settingsIn(again)) != 0 {
			t.Fatalf("the same change came twice: %v", again)
		}
		base = next
	})

	t.Run("saving the same values writes nothing", func(t *testing.T) {
		_, cur := admin(owner, "GET", "")
		before, beforeAudit := logRows(), audits()
		st, o := admin(owner, "PATCH", fmt.Sprintf(`{"tax_rate_bp":%v,"receipt_footer":%q}`, cur["tax_rate_bp"], cur["receipt_footer"]))
		if st != 200 {
			t.Fatalf("patch: %d %v", st, o)
		}
		if logRows() != before || audits() != beforeAudit {
			t.Fatal("a patch that changes nothing wrote change_log or audit")
		}
	})

	t.Run("a refused value writes nothing, not even the valid fields beside it", func(t *testing.T) {
		_, cur := admin(owner, "GET", "")
		before, beforeAudit := logRows(), audits()
		for _, body := range []string{
			`{"tax_rate_bp":10001}`,
			`{"tax_rate_bp":-1}`,
			`{"tax_rate_bp":99999999999}`, // must not wrap into a valid int32
			`{"rounding_unit":50}`,
			`{"rounding_mode":"floor"}`,
			`{"service_order_types":["dine_in","drive_thru"]}`,
			`{"auto_lock_minutes":0}`,
			`{"cash_variance_note_threshold":-5}`,
			`{"service_charge_bp":300,"tax_rate_bp":10001}`,
		} {
			st, o := admin(owner, "PATCH", body)
			if st != 422 || o["code"] != "validation_failed" {
				t.Fatalf("%s: %d %v", body, st, o)
			}
		}
		if st, o := admin(owner, "PATCH", `{not json`); st != 400 {
			t.Fatalf("bad json: %d %v", st, o)
		}
		_, after := admin(owner, "GET", "")
		if fmt.Sprint(after) != fmt.Sprint(cur) {
			t.Fatalf("settings changed by a refused patch: %v -> %v", cur, after)
		}
		if logRows() != before || audits() != beforeAudit {
			t.Fatal("a refused patch wrote change_log or audit")
		}
	})

	t.Run("each saved change is one change_log row, whatever the field", func(t *testing.T) {
		before := logRows()
		for _, body := range []string{
			`{"service_charge_bp":500,"service_order_types":["dine_in","takeaway"],"rounding_mode":"down","rounding_unit":500}`,
			`{"receipt_footer":"Sampai jumpa","receipt_show_qr":false}`,
			`{"cash_variance_note_threshold":7500}`, // server-side only, but the rule is one row per write
		} {
			if st, o := admin(owner, "PATCH", body); st != 200 {
				t.Fatalf("%s: %d %v", body, st, o)
			}
		}
		if got := logRows() - before; got != 3 {
			t.Fatalf("change_log rows = %d, want 3", got)
		}
		changes, _ := pull(base)
		got := settingsIn(changes)
		if len(got) == 0 {
			t.Fatal("nothing pulled")
		}
		last, _ := got[len(got)-1]["data"].(map[string]any)
		raw, _ := json.Marshal(last)
		var dev struct {
			Tax int    `json:"tax_rate_bp"`
			Svc int    `json:"service_charge_bp"`
			Mod string `json:"rounding_mode"`
			Rec struct {
				Footer string `json:"footer"`
				QR     bool   `json:"show_qr"`
			} `json:"receipt"`
		}
		if err := json.Unmarshal(raw, &dev); err != nil || dev.Svc != 500 || dev.Mod != "down" || dev.Rec.Footer != "Sampai jumpa" {
			t.Fatalf("the tablet's state after the changes: %s", raw)
		}
	})

	t.Run("another business is untouched", func(t *testing.T) {
		var tax int
		if err := w.d.Owner.QueryRow(ctx, `select tax_rate_bp from business_settings where business_id = $1`, w.other).Scan(&tax); err != nil || tax != otherTax {
			t.Fatalf("tax of the other business: %d -> %d (%v)", otherTax, tax, err)
		}
		if n := scalar(`select count(*) from change_log where business_id = $1 and entity = 'settings'`, w.other); n != 0 {
			t.Fatalf("change_log rows of the other business: %d", n)
		}
	})
}
