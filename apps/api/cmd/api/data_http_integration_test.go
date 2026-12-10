//go:build integration

package main

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

// CORE-35, CORE-36, US-152 over HTTP: who may call, reauth, and the shapes the admin web reads.
func TestAuditExportSupportOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	mgr := w.newBrowser(t)
	w.member(t, w.biz, mgr.signUp("082222222222", "rahasia-manager"), "manager")
	cashier := w.newBrowser(t)
	w.member(t, w.biz, cashier.signUp("083333333333", "rahasia-kasir"), "cashier")
	hdr := func(b *browser) []string {
		return []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString()}
	}

	t.Run("support access: owner grants, the grant is audited, others are refused", func(t *testing.T) {
		id := uuid.NewString()
		r, o := mgr.send("POST", "/v1/support-access", `{"id":"`+id+`","hours":24}`, hdr(mgr)...)
		mgr.want(r, o, 403, "")
		r, o = owner.send("POST", "/v1/support-access", `{"id":"`+id+`","hours":24,"note":"tiket 12"}`, hdr(owner)...)
		owner.want(r, o, 201, "")
		if o["status"] != "active" || o["access"] != "read" || o["note"] != "tiket 12" {
			t.Fatalf("grant: %v", o)
		}
		r, o = owner.send("POST", "/v1/support-access", `{"id":"`+uuid.NewString()+`","hours":2}`, hdr(owner)...)
		owner.want(r, o, 409, "support_access_active")
		r, o = owner.send("GET", "/v1/support-access", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		if items := o["items"].([]any); len(items) == 0 || items[0].(map[string]any)["id"] != id || items[0].(map[string]any)["granted_by_name"] == nil {
			t.Fatalf("list: %v", o)
		}
		r, o = owner.send("POST", "/v1/support-access/"+id+"/revoke", "", hdr(owner)...)
		owner.want(r, o, 200, "")
		if o["status"] != "revoked" {
			t.Fatalf("revoke: %v", o)
		}
	})

	t.Run("audit log: owner and manager read it, a cashier cannot", func(t *testing.T) {
		r, o := cashier.send("GET", "/v1/audit-log", "", "X-Business-Id", w.biz.String())
		cashier.want(r, o, 403, "")
		r, o = mgr.send("GET", "/v1/audit-log?action=support_access.granted", "", "X-Business-Id", w.biz.String())
		mgr.want(r, o, 200, "")
		items := o["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("audit: %v", o)
		}
		e := items[0].(map[string]any)
		if e["actor_name"] == nil || e["target_type"] != "support_access" || e["data"].(map[string]any)["hours"] != float64(24) {
			t.Fatalf("entry: %v", e)
		}
		r, o = owner.send("GET", "/v1/audit-log?limit=1", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		next, _ := o["next_cursor"].(string)
		if next == "" {
			t.Fatalf("want a next page: %v", o)
		}
		r, o = owner.send("GET", "/v1/audit-log?limit=1&cursor="+next, "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 200, "")
		r, o = owner.send("GET", "/v1/audit-log?from=2026-12-05&to=2026-12-01", "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 422, "validation_failed")
		// No way to change an entry over HTTP.
		r, o = owner.send("DELETE", "/v1/audit-log", "", hdr(owner)...)
		if r.StatusCode < 400 {
			t.Fatalf("DELETE /v1/audit-log answered %d", r.StatusCode)
		}
	})

	t.Run("export: owner only, asks for a recent password, builds a zip", func(t *testing.T) {
		r, o := mgr.send("POST", "/v1/exports", `{"id":"`+uuid.NewString()+`"}`, hdr(mgr)...)
		mgr.want(r, o, 403, "")
		r, o = mgr.send("GET", "/v1/exports", "", "X-Business-Id", w.biz.String())
		mgr.want(r, o, 403, "")

		w.clk.t = w.clk.t.Add(16 * time.Minute)
		id := uuid.NewString()
		r, o = owner.send("POST", "/v1/exports", `{"id":"`+id+`"}`, hdr(owner)...)
		owner.want(r, o, 403, "reauth_required")
		r, o = owner.send("POST", "/v1/auth/reauth", `{"password":"rahasia-owner"}`, "X-CSRF-Token", owner.csrf)
		owner.want(r, o, 204, "")
		r, o = owner.send("POST", "/v1/exports", `{"id":"`+id+`"}`, hdr(owner)...)
		owner.want(r, o, 202, "")
		if o["status"] != "pending" {
			t.Fatalf("export: %v", o)
		}
		deadline := time.Now().Add(20 * time.Second)
		for {
			r, o = owner.send("GET", "/v1/exports/"+id, "", "X-Business-Id", w.biz.String())
			owner.want(r, o, 200, "")
			if o["status"] != "pending" || time.Now().After(deadline) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if o["status"] != "ready" || o["row_counts"].(map[string]any)["produk.csv"] == nil {
			t.Fatalf("export not ready: %v", o)
		}
		req, _ := http.NewRequest("GET", w.srv.URL+"/v1/exports/"+id+"/download", nil)
		req.Header.Set("X-Business-Id", w.biz.String())
		resp, err := owner.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" || len(body) < 4 || string(body[:2]) != "PK" {
			t.Fatalf("download: %d %s %d bytes", resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
		}
		r, o = owner.send("GET", "/v1/exports/"+uuid.NewString(), "", "X-Business-Id", w.biz.String())
		owner.want(r, o, 404, "export_not_found")
	})
}
