//go:build integration

package main

// The quick-setup progress over HTTP (CORE-37): the real auth guard, the owner-only permission, RLS between two
// businesses, optimistic versions, refused secrets, an idempotent completion and the module prerequisites.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// clearSetup removes the row the world seeds in every table, so the tests start from "never opened".
func clearSetup(t *testing.T, w *authWorld, businesses ...uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	for _, b := range businesses {
		tx, err := w.d.Owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", b.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "delete from business_setup where business_id = $1", b); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOnboardingOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	cashier := w.newBrowser(t)
	w.member(t, w.biz, cashier.signUp("082222222222", "rahasia-kasir"), "cashier")
	other := w.newBrowser(t)
	w.member(t, w.other, other.signUp("083333333333", "rahasia-luar"), "owner")
	biz, otherBiz := w.biz.String(), w.other.String()
	clearSetup(t, w, w.biz, w.other)

	do := func(b *browser, biz, method, path, body string) (int, map[string]any) {
		r, o := b.send(method, path, body, "X-Business-Id", biz, "X-CSRF-Token", b.csrf)
		return r.StatusCode, o
	}
	rows := func() int { return w.countRows(t, `select count(*) from business_setup`) }
	before := rows() // the world seeds a row per table

	t.Run("no row reads as not_started and writes nothing", func(t *testing.T) {
		code, o := do(owner, biz, "GET", "/v1/onboarding", "")
		if code != 200 || o["status"] != "not_started" || o["version"] != float64(0) || o["step"] != nil || o["subtype"] != nil ||
			o["started_at"] != nil || o["completed_at"] != nil || o["updated_at"] != nil {
			t.Fatalf("%d %v", code, o)
		}
		if a, ok := o["answers"].(map[string]any); !ok || len(a) != 0 {
			t.Fatalf("answers: %v", o["answers"])
		}
		if rows() != before {
			t.Fatal("a read wrote a row")
		}
	})

	t.Run("only settings.manage may use it", func(t *testing.T) {
		for _, c := range [][3]string{
			{"GET", "/v1/onboarding", ""},
			{"PUT", "/v1/onboarding", `{"version":0,"answers":{}}`},
			{"POST", "/v1/onboarding/complete", ""},
			{"POST", "/v1/onboarding/events", `{"name":"setup_dismissed","data":{"at_step":"team"}}`},
		} {
			if code, o := do(cashier, biz, c[0], c[1], c[2]); code != 403 {
				t.Fatalf("cashier %s %s: %d %v", c[0], c[1], code, o)
			}
		}
		if code, _ := do(other, biz, "GET", "/v1/onboarding", ""); code != 403 { // not a member of this business
			t.Fatalf("a stranger read the progress: %d", code)
		}
		if rows() != before {
			t.Fatal("a refused call wrote a row")
		}
	})

	t.Run("save, resume and a second round", func(t *testing.T) {
		code, o := do(owner, biz, "PUT", "/v1/onboarding",
			`{"version":0,"step":"selling","subtype":"kafe","answers":{"subtype":"kafe","selling":["dine_in","takeaway"],"multi_outlet":false,"modules":{"fnb.tables":"yes"},"inline":{"fnb.tables":{"count":10}}}}`)
		if code != 200 || o["status"] != "in_progress" || o["version"] != float64(1) || o["step"] != "selling" || o["subtype"] != "kafe" || o["started_at"] == nil {
			t.Fatalf("first save: %d %v", code, o)
		}
		code, o = do(owner, biz, "PUT", "/v1/onboarding", `{"version":1,"step":"payments","answers":{"selling":["dine_in"]}}`)
		if code != 200 || o["version"] != float64(2) || o["step"] != "payments" || o["subtype"] != "kafe" { // subtype kept
			t.Fatalf("second save: %d %v", code, o)
		}
		code, o = do(owner, biz, "GET", "/v1/onboarding", "")
		sel, _ := o["answers"].(map[string]any)["selling"].([]any)
		if code != 200 || o["version"] != float64(2) || len(sel) != 1 { // answers replaced, not merged
			t.Fatalf("resume: %d %v", code, o)
		}
	})

	t.Run("a stale version loses and learns the newest answers", func(t *testing.T) {
		code, o := do(owner, biz, "PUT", "/v1/onboarding", `{"version":1,"step":"team","answers":{"team":"solo"}}`)
		cur, _ := o["current"].(map[string]any)
		if code != 409 || o["code"] != "version_conflict" || cur == nil || cur["version"] != float64(2) || cur["step"] != "payments" {
			t.Fatalf("%d %v", code, o)
		}
		if code, o := do(owner, biz, "PUT", "/v1/onboarding", `{"version":0,"answers":{}}`); code != 409 || o["code"] != "version_conflict" {
			t.Fatalf("version 0 over a row: %d %v", code, o)
		}
		if _, o := do(owner, biz, "GET", "/v1/onboarding", ""); o["version"] != float64(2) {
			t.Fatalf("a lost save changed the row: %v", o)
		}
	})

	t.Run("secrets and unknown answers are refused", func(t *testing.T) {
		for name, body := range map[string]string{
			"pin":           `{"version":2,"answers":{"pin":"1234"}}`,
			"nested pin":    `{"version":2,"answers":{"staff":{"kasir_1":{"name":"Sari","pin":"1234"}}}}`,
			"staff_pin":     `{"version":2,"answers":{"staff":{"staff_pin":"1234"}}}`,
			"password":      `{"version":2,"answers":{"password":"x"}}`,
			"Password case": `{"version":2,"answers":{"tax":{"Password":"x"}}}`,
			"pinCode":       `{"version":2,"answers":{"staff":{"pinCode":"1234"}}}`,
			"ownerPin":      `{"version":2,"answers":{"staff":{"ownerPin":"1234"}}}`,
			"nomorRekening": `{"version":2,"answers":{"payments":{"nomorRekening":"123"}}}`,
			"in an array":   `{"version":2,"answers":{"staff":{"created":[{"name":"Sari","staffPassword":"x"}]}}}`,
		} {
			if code, o := do(owner, biz, "PUT", "/v1/onboarding", body); code != 422 || o["code"] != "setup_answer_forbidden" {
				t.Fatalf("%s: %d %v", name, code, o)
			}
		}
		for name, body := range map[string]string{
			"unknown key":  `{"version":2,"answers":{"favorite_color":"red"}}`,
			"long text":    `{"version":2,"answers":{"tax":{"name":"` + strings.Repeat("x", 81) + `"}}}`,
			"too large":    `{"version":2,"answers":{"categories":["` + strings.Repeat("a", 70) + `"` + strings.Repeat(`,"`+strings.Repeat("b", 70)+`"`, 62) + `],"excluded":["` + strings.Repeat("a", 70) + `"` + strings.Repeat(`,"`+strings.Repeat("b", 70)+`"`, 62) + `],"skipped":["` + strings.Repeat("a", 70) + `"` + strings.Repeat(`,"`+strings.Repeat("b", 70)+`"`, 62) + `]}}`,
			"deep nesting": `{"version":2,"answers":{"tax":{"a":{"b":{"c":{"d":1}}}}}}`,
			"bad subtype":  `{"version":2,"subtype":"apotek","answers":{}}`,
			"bad status":   `{"version":2,"status":"done","answers":{}}`,
			"bad step":     `{"version":2,"step":"Langkah 1","answers":{}}`,
		} {
			if code, o := do(owner, biz, "PUT", "/v1/onboarding", body); code != 422 && code != 400 {
				t.Fatalf("%s: %d %v", name, code, o)
			}
		}
		if _, o := do(owner, biz, "GET", "/v1/onboarding", ""); o["version"] != float64(2) {
			t.Fatalf("a refused save changed the row: %v", o)
		}
		if n := w.countRows(t, `select count(*) from business_setup where answers::text ilike '%1234%'`); n != 0 {
			t.Fatal("a PIN reached the table")
		}
	})

	t.Run("business B cannot read or touch the progress of A", func(t *testing.T) {
		code, o := do(other, otherBiz, "GET", "/v1/onboarding", "")
		if code != 200 || o["status"] != "not_started" || o["subtype"] != nil {
			t.Fatalf("B sees: %d %v", code, o)
		}
		// B saves its own round from version 0 although A is at 2.
		if code, o := do(other, otherBiz, "PUT", "/v1/onboarding", `{"version":0,"subtype":"kelontong","answers":{"subtype":"kelontong"}}`); code != 200 || o["version"] != float64(1) {
			t.Fatalf("B save: %d %v", code, o)
		}
		if _, o := do(owner, biz, "GET", "/v1/onboarding", ""); o["subtype"] != "kafe" || o["version"] != float64(2) {
			t.Fatalf("B changed A: %v", o)
		}
	})

	t.Run("complete is idempotent and audits counts only", func(t *testing.T) {
		for i := 0; i < 2; i++ {
			code, o := do(owner, biz, "POST", "/v1/onboarding/complete", `{"items_ok":7,"items_failed":1,"modules_enabled":2}`)
			if code != 200 || o["status"] != "done" || o["completed_at"] == nil {
				t.Fatalf("complete #%d: %d %v", i+1, code, o)
			}
		}
		if n := w.countRows(t, `select count(*) from audit_log where action = 'business.setup_applied' and business_id = '`+biz+`'`); n != 1 {
			t.Fatalf("audit rows: %d", n)
		}
		if n := w.countRows(t, `select count(*) from audit_log where action = 'business.setup_applied' and business_id = '`+biz+`'
			and data = '{"items_ok": 7, "items_failed": 1, "modules_enabled": 2}'::jsonb and actor_membership_id is not null`); n != 1 {
			t.Fatal("the audit entry is not counts only, or does not name the owner")
		}
		// Nothing of the answers is in the audit entry.
		if n := w.countRows(t, `select count(*) from audit_log where action = 'business.setup_applied' and data::text like '%kafe%'`); n != 0 {
			t.Fatal("answers leaked into the audit")
		}
		// An empty body is fine for a business that never saved anything (B finishes without a body).
		if code, o := do(other, otherBiz, "POST", "/v1/onboarding/complete", ""); code != 200 || o["status"] != "done" {
			t.Fatalf("complete without body: %d %v", code, o)
		}
	})

	t.Run("opening a finished setup again starts a new round", func(t *testing.T) {
		code, o := do(owner, biz, "PUT", "/v1/onboarding", `{"version":3,"step":"subtype","answers":{}}`)
		if code != 200 || o["status"] != "in_progress" || o["completed_at"] != nil || o["version"] != float64(4) {
			t.Fatalf("%d %v", code, o)
		}
		code, o = do(owner, biz, "PUT", "/v1/onboarding", `{"version":4,"status":"dismissed","answers":{}}`)
		if code != 200 || o["status"] != "dismissed" {
			t.Fatalf("dismiss: %d %v", code, o)
		}
	})

	t.Run("complete from dismissed is allowed and clamps counts to the plan size", func(t *testing.T) {
		code, o := do(owner, biz, "POST", "/v1/onboarding/complete", `{"items_ok":90,"items_failed":50,"modules_enabled":70,"items_total":10}`)
		if code != 200 || o["status"] != "done" || o["completed_at"] == nil {
			t.Fatalf("complete from dismissed: %d %v", code, o)
		}
		if n := w.countRows(t, `select count(*) from audit_log where action = 'business.setup_applied' and business_id = '`+biz+`'
			and data = '{"items_ok": 10, "items_failed": 0, "modules_enabled": 10}'::jsonb`); n != 1 {
			t.Fatal("counts were not clamped to items_total")
		}
		// A repeat is idempotent: still done, no second audit entry for this round.
		if code, o := do(owner, biz, "POST", "/v1/onboarding/complete", `{"items_ok":1}`); code != 200 || o["status"] != "done" {
			t.Fatalf("repeat: %d %v", code, o)
		}
		if n := w.countRows(t, `select count(*) from audit_log where action = 'business.setup_applied' and business_id = '`+biz+`'`); n != 2 {
			t.Fatalf("audit rows: %d", n)
		}
		// And from in_progress and not_started (rerun) it works too: re-open, then finish.
		if code, _ := do(owner, biz, "PUT", "/v1/onboarding", fmt.Sprintf(`{"version":%v,"answers":{}}`, o["version"])); code != 200 {
			t.Fatal("reopen failed")
		}
	})

	t.Run("events are logged by name and shape only", func(t *testing.T) {
		for _, body := range []string{
			`{"name":"setup_opened","data":{"source":"register","resumed":false}}`,
			`{"name":"setup_step_viewed","data":{"step":"selling","index":2}}`,
			`{"name":"setup_module_answered","data":{"module_key":"fnb.tables","answer":"yes","preselected":true,"source":"main"}}`,
			`{"name":"setup_completed"}`,
		} {
			if code, o := do(owner, biz, "POST", "/v1/onboarding/events", body); code != 204 {
				t.Fatalf("%s: %d %v", body, code, o)
			}
		}
		for name, body := range map[string]string{
			"unknown name":  `{"name":"setup_exploded"}`,
			"free text":     `{"name":"setup_opened","data":{"source":"register","business_name":"Warung Bu Sari"}}`,
			"bad enum":      `{"name":"setup_opened","data":{"source":"facebook"}}`,
			"text as count": `{"name":"setup_step_viewed","data":{"step":"a","index":"dua"}}`,
			"tax number":    `{"name":"setup_applied","data":{"tax_rate_bp":1100}}`,
			"spaces":        `{"name":"setup_item_failed","data":{"item":"Pajak 11 persen"}}`,
		} {
			if code, o := do(owner, biz, "POST", "/v1/onboarding/events", body); code != 422 || o["code"] != "setup_event_invalid" {
				t.Fatalf("%s: %d %v", name, code, o)
			}
		}
	})

	t.Run("events are rate limited per business", func(t *testing.T) {
		limited := false
		for i := 0; i < 130 && !limited; i++ {
			code, _ := do(owner, biz, "POST", "/v1/onboarding/events", `{"name":"setup_completed"}`)
			limited = code == 429
		}
		if !limited {
			t.Fatal("130 events in a row were never limited")
		}
	})

	t.Run("modules list their prerequisites", func(t *testing.T) {
		_, o := do(owner, biz, "GET", "/v1/modules", "")
		items, _ := o["items"].([]any)
		found := map[string]any{}
		for _, it := range items {
			m := it.(map[string]any)
			dep, ok := m["depends_on"].([]any)
			if !ok {
				t.Fatalf("%v has no depends_on array", m["key"])
			}
			found[m["key"].(string)] = dep
		}
		if dep, _ := found["fnb.qr_order"].([]any); len(dep) != 1 || dep[0] != "fnb.tables" {
			t.Fatalf("fnb.qr_order depends on %v", found["fnb.qr_order"])
		}
		if dep, ok := found["fnb.tables"].([]any); !ok || len(dep) != 0 {
			t.Fatalf("fnb.tables depends on %v", found["fnb.tables"])
		}
	})

	t.Run("the size limit never turns into a 500", func(t *testing.T) {
		// jsonb prints a space after each ':' and ',', so its text is longer than the compact JSON the
		// domain measures; the DB check must leave room for that.
		mk := func(total int) string { // compact answers of exactly total bytes
			head, tail, final := `{"inline":{"d":{`, `}}}`, `"z":""`
			var body strings.Builder
			for i := 0; ; i++ {
				rest := total - len(head) - body.Len() - len(tail) - len(final)
				if rest <= 80 { // the last string takes what is left (at most 80 characters)
					return head + body.String() + `"z":"` + strings.Repeat("y", rest) + `"` + tail
				}
				v := 80
				if rest < 171 { // leave 40..79 for the last string
					v = min(80, rest-11-40)
				}
				fmt.Fprintf(&body, `"k%03d":"%s",`, i, strings.Repeat("v", v))
			}
		}
		_, cur := do(owner, biz, "GET", "/v1/onboarding", "")
		ver := int(cur["version"].(float64))
		under := mk(6144)
		if len(under) != 6144 {
			t.Fatalf("test helper: %d", len(under))
		}
		if code, o := do(owner, biz, "PUT", "/v1/onboarding", fmt.Sprintf(`{"version":%d,"answers":%s}`, ver, under)); code != 200 {
			t.Fatalf("just under the limit: %d %v", code, o)
		}
		if code, o := do(owner, biz, "PUT", "/v1/onboarding", fmt.Sprintf(`{"version":%d,"answers":%s}`, ver+1, mk(6145))); code != 422 {
			t.Fatalf("just over the limit: %d %v", code, o)
		}
	})
}
