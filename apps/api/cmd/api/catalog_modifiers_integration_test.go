//go:build integration

package main

// Option groups (CORE-09) and product import (CORE-10) end to end: through sync to a device, and
// over HTTP with the real auth guard.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	catalogapi "pos/api/internal/core/catalog/api"
	"pos/api/internal/http/gen"
)

func TestModifierGroupsReachTheDevice(t *testing.T) {
	w := newSyncWorld(t)
	g, err := w.cat.CreateModifierGroup(w.ctx, catalogapi.CreateModifierGroup{
		ID: uuid.New(), Name: "Topping", MinSelect: 0, MaxSelect: 2,
		Options: []catalogapi.CreateModifierOption{{ID: uuid.New(), Name: "Boba", PriceDelta: 5000}, {ID: uuid.New(), Name: "Jelly", PriceDelta: 4000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := w.cat.CreateProduct(w.ctx, catalogapi.CreateProduct{ID: uuid.New(), Name: "Teh Susu", Price: 15000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.cat.SetProductModifierGroups(w.ctx, p.ID, "", []uuid.UUID{g.ID}); err != nil {
		t.Fatal(err)
	}
	og, err := w.cat.CreateModifierGroup(w.otherCtx, catalogapi.CreateModifierGroup{ID: uuid.New(), Name: "Tetangga"})
	if err != nil {
		t.Fatal(err)
	}

	snap, _ := w.download(t, w.dev)
	gi, pi := -1, -1
	for i, c := range snap {
		if c.EntityID == g.ID && c.Entity == "modifier_group" {
			gi = i
		}
		if c.EntityID == p.ID {
			pi = i
		}
	}
	if gi < 0 || pi < 0 || gi > pi {
		t.Fatalf("group at %d, product at %d: want both, group first", gi, pi)
	}
	if find(snap, "modifier_group", og.ID) != nil {
		t.Fatal("a group of another business is in the snapshot")
	}
	var gg gen.ModifierGroup
	strict(t, snap[gi].Data, &gg)
	if gg.Name != "Topping" || gg.MaxSelect != 2 || len(gg.Options) != 2 || gg.Options[0].PriceDelta != 5000 {
		t.Fatalf("group = %+v", gg)
	}
	var gp gen.Product
	strict(t, snap[pi].Data, &gp)
	if len(gp.ModifierGroupIds) != 1 || gp.ModifierGroupIds[0] != g.ID {
		t.Fatalf("product groups = %v", gp.ModifierGroupIds)
	}

	// An archived option leaves the device's copy; an archived group is an archive change.
	page, err := w.svc.Pull(context.Background(), w.dev, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.cat.UpdateModifierOption(w.ctx, g.ID, g.Options[1].ID, catalogapi.UpdateModifierOption{Archived: catalogapi.Some(true)}); err != nil {
		t.Fatal(err)
	}
	page, err = w.svc.Pull(context.Background(), w.dev, page.Cursor, 500)
	if err != nil || len(page.Changes) != 1 {
		t.Fatalf("pull after option archive: %+v %v", page, err)
	}
	strict(t, page.Changes[0].Data, &gg)
	if len(gg.Options) != 1 || gg.Options[0].Name != "Boba" {
		t.Fatalf("device options = %+v", gg.Options)
	}
	if _, err := w.cat.UpdateModifierGroup(w.ctx, g.ID, catalogapi.UpdateModifierGroup{Archived: catalogapi.Some(true)}); err != nil {
		t.Fatal(err)
	}
	page, err = w.svc.Pull(context.Background(), w.dev, page.Cursor, 500)
	if err != nil {
		t.Fatal(err)
	}
	gc, pc := find(page.Changes, "modifier_group", g.ID), find(page.Changes, "product", p.ID)
	if gc == nil || gc.Op != "archive" || pc == nil || pc.Op != "upsert" {
		t.Fatalf("pull after group archive: %+v", page.Changes)
	}
	strict(t, pc.Data, &gp)
	if len(gp.ModifierGroupIds) != 0 {
		t.Fatalf("archived group still on the product: %v", gp.ModifierGroupIds)
	}
}

// upload sends a multipart import as the admin web does.
func (b *browser) upload(path, fileName, content string, fields map[string]string, hdr ...string) (*http.Response, map[string]any) {
	b.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", fileName)
	_, _ = io.WriteString(fw, content)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()
	req, err := http.NewRequest("POST", b.w.srv.URL+path, &buf)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func TestModifierGroupsAndImportOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	hdr := func(extra ...string) []string {
		return append([]string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf, "Idempotency-Key", uuid.NewString()}, extra...)
	}

	gid, o1, o2 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	r, o := owner.send("POST", "/v1/modifier-groups", `{"id":"`+gid+`","name":"Level gula","min_select":1,"max_select":1,
		"options":[{"id":"`+o1+`","name":"Normal"},{"id":"`+o2+`","name":"Extra","price_delta":2000}]}`, hdr()...)
	owner.want(r, o, 201, "")
	if o["min_select"] != float64(1) || len(o["options"].([]any)) != 2 {
		t.Fatalf("group: %v", o)
	}
	r, o = owner.send("PATCH", "/v1/modifier-groups/"+gid+"/options/"+o2, `{"price_delta":2500}`, hdr()...)
	owner.want(r, o, 200, "")
	r, o = owner.send("POST", "/v1/modifier-groups/"+gid+"/options", `{"id":"`+uuid.NewString()+`","name":"Tanpa"}`, hdr()...)
	owner.want(r, o, 201, "")
	r, o = owner.send("PATCH", "/v1/modifier-groups/"+gid, `{"min_select":5,"max_select":5}`, hdr()...)
	owner.want(r, o, 422, "modifier_min_exceeds_options")
	r, o = owner.send("GET", "/v1/modifier-groups", "", "X-Business-Id", w.biz.String())
	owner.want(r, o, 200, "")
	if len(o["items"].([]any)) < 1 {
		t.Fatalf("list: %v", o)
	}

	pid := uuid.NewString()
	r, o = owner.send("POST", "/v1/products", `{"id":"`+pid+`","name":"Es Kopi","price":18000}`, hdr()...)
	owner.want(r, o, 201, "")
	r, o = owner.send("PUT", "/v1/products/"+pid+"/modifier-groups", `{"group_ids":["`+gid+`"]}`, hdr("If-Match", r.Header.Get("ETag"))...)
	owner.want(r, o, 200, "")
	if ids := o["modifier_group_ids"].([]any); len(ids) != 1 || ids[0] != gid {
		t.Fatalf("links: %v", o)
	}
	r, o = owner.send("PUT", "/v1/products/"+pid+"/modifier-groups", `{}`, hdr()...)
	owner.want(r, o, 422, "validation_failed")

	t.Run("import", func(t *testing.T) {
		r, o := owner.upload("/v1/products/imports", "produk.csv", "nama;harga jual;sku\nTeh;8.000;TH-1\nRoti;x;RT-1\n",
			map[string]string{"mode": "valid_only", "dry_run": "true"}, hdr()...)
		owner.want(r, o, 200, "")
		if o["committed"] != false || o["created"] != float64(1) || len(o["errors"].([]any)) != 1 {
			t.Fatalf("dry run: %v", o)
		}
		e := o["errors"].([]any)[0].(map[string]any)
		if e["row"] != float64(3) || e["column"] != "harga jual" || e["code"] != "not_rupiah" {
			t.Fatalf("error: %v", e)
		}
		r, o = owner.upload("/v1/products/imports", "produk.csv", "nama;harga jual;sku\nTeh;8.000;TH-1\n", nil, hdr()...)
		owner.want(r, o, 200, "")
		if o["committed"] != true || o["import_id"] == nil {
			t.Fatalf("import: %v", o)
		}
		r, o = owner.upload("/v1/products/imports", "x.txt", "", nil, hdr()...)
		owner.want(r, o, 422, "import_file_invalid")
		r, o = owner.send("POST", "/v1/products/imports", `{}`, hdr()...)
		owner.want(r, o, 400, "")
		r, o = owner.upload("/v1/products/imports", "big.csv", strings.Repeat("x", 3<<20), nil, hdr()...)
		owner.want(r, o, 413, "")

		resp, err := owner.c.Do(mustReq(t, "GET", w.srv.URL+"/v1/products/imports/template?format=csv", "X-Business-Id", w.biz.String()))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.HasPrefix(string(body), "nama,varian,harga jual") || !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("template: %d %q", resp.StatusCode, body)
		}
		resp, err = owner.c.Do(mustReq(t, "GET", w.srv.URL+"/v1/products/imports/template", "X-Business-Id", w.biz.String()))
		if err != nil {
			t.Fatal(err)
		}
		body, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !bytes.HasPrefix(body, []byte("PK")) {
			t.Fatalf("xlsx template: %d", resp.StatusCode)
		}
	})

	t.Run("who may do what", func(t *testing.T) {
		cashier := w.newBrowser(t)
		w.member(t, w.biz, cashier.signUp("082222222222", "rahasia-kasir"), "cashier")
		ch := []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", cashier.csrf, "Idempotency-Key", uuid.NewString()}
		r, o := cashier.send("GET", "/v1/modifier-groups/"+gid, "", ch...)
		cashier.want(r, o, 200, "")
		r, o = cashier.send("PATCH", "/v1/modifier-groups/"+gid, `{"name":"hack"}`, ch...)
		cashier.want(r, o, 403, "forbidden")
		r, o = cashier.upload("/v1/products/imports", "p.csv", "nama,harga jual\nA,1\n", nil, ch...)
		cashier.want(r, o, 403, "forbidden")

		other := w.newBrowser(t)
		w.member(t, w.other, other.signUp("083333333333", "rahasia-lain"), "owner")
		oh := []string{"X-Business-Id", w.other.String(), "X-CSRF-Token", other.csrf, "Idempotency-Key", uuid.NewString()}
		r, o = other.send("GET", "/v1/modifier-groups/"+gid, "", oh...)
		other.want(r, o, 404, "not_found")
		r, o = other.send("PATCH", "/v1/modifier-groups/"+gid+"/options/"+o1, `{"name":"hack"}`, oh...)
		other.want(r, o, 404, "not_found")
	})
}

func mustReq(t *testing.T, method, url string, hdr ...string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return req
}
