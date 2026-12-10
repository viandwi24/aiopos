//go:build integration

package main

// PAR-05 over HTTP: the product export, the edit round trip (import with update_all), bulk actions
// and the stock import.

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (b *browser) getBytes(path string) (int, []byte) {
	b.t.Helper()
	req, _ := http.NewRequest("GET", b.w.srv.URL+path, nil)
	req.Header.Set("X-Business-Id", b.w.biz.String())
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (b *browser) uploadFile(path, file string, data []byte, fields map[string]string) (int, map[string]any) {
	b.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", file)
	_, _ = fw.Write(data)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()
	req, _ := http.NewRequest("POST", b.w.srv.URL+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Business-Id", b.w.biz.String())
	req.Header.Set("X-CSRF-Token", b.csrf)
	req.Header.Set("Idempotency-Key", uuid.NewString())
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func TestProductExportEditImportBulkAndStockImport(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081399990001", "rahasia-owner"), "owner")
	cashier := w.newBrowser(t)
	w.member(t, w.biz, cashier.signUp("081399990002", "rahasia-kasir"), "cashier")
	outlet := w.outlet(t, w.biz)
	call := func(b *browser, method, path, body string) (int, map[string]any) {
		t.Helper()
		r, o := b.send(method, path, body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString())
		return r.StatusCode, o
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := w.d.Owner.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	products := func() int { return count(`select count(*) from products where business_id = $1`, w.biz) }
	variants := func() int { return count(`select count(*) from product_variants where business_id = $1`, w.biz) }

	// A catalog with variants, an archived product, a category, a cost, a barcode and a minimum stock.
	var seedCat uuid.UUID
	_ = w.d.Owner.QueryRow(ctx, `select id from categories where business_id = $1 and archived_at is null limit 1`, w.biz).Scan(&seedCat)
	prodA, prodB, prodC, prodD := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	w.execIn(t, w.biz, `insert into products (id, business_id, category_id, name, kind, track_stock, archived_at) values
		($2, $1, $6, 'Kopi Susu', 'item', true, null),
		($3, $1, null, 'Roti Bakar', 'item', true, null),
		($4, $1, null, 'Produk Lama', 'item', true, now()),
		($5, $1, null, 'Stok Satu', 'item', true, null)`, w.biz, prodA, prodB, prodC, prodD, seedCat)
	w.execIn(t, w.biz, `insert into product_variants (id, business_id, product_id, name, is_default, sku, barcode, price, cost, min_stock, sort) values
		(gen_random_uuid(), $1, $2, '', true, 'KOPI-R', '8991', 18000, 7000, 5, 0),
		(gen_random_uuid(), $1, $2, 'Large', false, 'KOPI-L', null, 22000, null, null, 1),
		(gen_random_uuid(), $1, $3, '', true, 'ROTI', null, 9000, 4000, null, 0),
		(gen_random_uuid(), $1, $4, '', true, 'LAMA', null, 5000, null, null, 0),
		(gen_random_uuid(), $1, $5, '', true, 'STK-A', null, 3000, null, null, 0)`, w.biz, prodA, prodB, prodC, prodD)

	// A cashier may not export, bulk-edit or import stock.
	if st, _ := cashier.getBytes("/v1/products/export"); st != 403 {
		t.Fatalf("cashier export: %d", st)
	}
	if st, _ := call(cashier, "POST", "/v1/products/bulk", `{"ids":["`+uuid.NewString()+`"],"action":"archive","payload":{}}`); st != 403 {
		t.Fatalf("cashier bulk: %d", st)
	}

	// Export everything (archived included) and import it back unchanged: zero changes, no duplicates.
	st, file := owner.getBytes("/v1/products/export?format=csv&include_archived=true")
	if st != 200 {
		t.Fatalf("export: %d %s", st, file)
	}
	recs, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(file, []byte("\xef\xbb\xbf")))).ReadAll()
	if err != nil || len(recs) < 2 || recs[0][0] != "id" || recs[0][len(recs[0])-1] != "status" {
		t.Fatalf("export shape: %v %d %v", err, len(recs), file)
	}
	pBefore, vBefore := products(), variants()
	if len(recs)-1 != vBefore {
		t.Fatalf("export rows %d, variants %d", len(recs)-1, vBefore)
	}
	st, res := owner.uploadFile("/v1/products/imports", "produk.csv", file, map[string]string{"on_existing": "update_all", "mode": "all_or_nothing"})
	if st != 200 || res["committed"] != false || res["updated"].(float64) != 0 || res["created"].(float64) != 0 || len(res["errors"].([]any)) != 0 {
		t.Fatalf("round trip: %d %v", st, res)
	}
	if products() != pBefore || variants() != vBefore {
		t.Fatal("the round trip made duplicates")
	}

	// Edit through the file: a price, a name, a category and a minimum stock on one active tracked row.
	idx := map[string]int{}
	for i, h := range recs[0] {
		idx[h] = i
	}
	row := -1
	for i := 1; i < len(recs); i++ {
		if recs[i][idx["status"]] == "aktif" && recs[i][idx["lacak stok"]] == "ya" {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("no active tracked row in the seed")
	}
	target := recs[row][idx["id"]]
	oldPrice := recs[row][idx["harga jual"]]
	edited := make([][]string, len(recs))
	for i := range recs {
		edited[i] = append([]string(nil), recs[i]...)
	}
	edited[row][idx["harga jual"]] = "12345"
	edited[row][idx["min stok"]] = "7"
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.WriteAll(edited)
	st, res = owner.uploadFile("/v1/products/imports", "produk.csv", buf.Bytes(), map[string]string{"on_existing": "update_all", "dry_run": "true"})
	if st != 200 || res["updated"].(float64) != 1 || res["committed"] != false {
		t.Fatalf("dry run: %d %v", st, res)
	}
	st, res = owner.uploadFile("/v1/products/imports", "produk.csv", buf.Bytes(), map[string]string{"on_existing": "update_all"})
	if st != 200 || res["committed"] != true || res["updated"].(float64) != 1 {
		t.Fatalf("edit import: %d %v", st, res)
	}
	var price int64
	var minStock string
	if err := w.d.Owner.QueryRow(ctx, `select price, coalesce(min_stock::text, '') from product_variants where id = $1`, target).Scan(&price, &minStock); err != nil || price != 12345 || minStock != "7.000" {
		t.Fatalf("variant after edit: %d %q %v", price, minStock, err)
	}
	if n := count(`select count(*) from audit_log where business_id = $1 and action = 'product.price_changed' and target_id = $2 and data->>'new' = '12345' and data->>'old' = $3`, w.biz, target, oldPrice); n != 1 {
		t.Fatalf("price audit entries: %d", n)
	}
	if n := count(`select count(*) from audit_log where business_id = $1 and action = 'product.import_applied'`, w.biz); n != 1 {
		t.Fatalf("import audit entries: %d", n)
	}
	// The same edited file again changes nothing.
	st, res = owner.uploadFile("/v1/products/imports", "produk.csv", buf.Bytes(), map[string]string{"on_existing": "update_all"})
	if st != 200 || res["updated"].(float64) != 0 || res["committed"] != false {
		t.Fatalf("second import: %d %v", st, res)
	}
	// A row that names an id outside the business is an error, never a new product.
	edited[row][idx["id"]] = uuid.NewString()
	buf.Reset()
	cw = csv.NewWriter(&buf)
	_ = cw.WriteAll(edited)
	st, res = owner.uploadFile("/v1/products/imports", "produk.csv", buf.Bytes(), map[string]string{"on_existing": "update_all", "mode": "valid_only"})
	errs := res["errors"].([]any)
	if st != 200 || len(errs) != 1 || errs[0].(map[string]any)["code"] != "not_found" || products() != pBefore {
		t.Fatalf("unknown id: %d %v", st, res)
	}

	// Bulk: 500 products in one request under five seconds, nothing deleted.
	w.execIn(t, w.biz, `insert into products (id, business_id, name, kind, track_stock)
		select gen_random_uuid(), $1, 'Massal ' || g, 'item', true from generate_series(1, 500) g`, w.biz)
	w.execIn(t, w.biz, `insert into product_variants (id, business_id, product_id, name, is_default, sku, price, sort)
		select gen_random_uuid(), $1, p.id, '', true, 'MS-' || substr(p.name, 8), 10000, 0 from products p
		where p.business_id = $1 and p.name like 'Massal %'`, w.biz)
	var ids []string
	rows, err := w.d.Owner.Query(ctx, `select id::text from products where business_id = $1 and name like 'Massal %' order by name`, w.biz)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 500 {
		t.Fatalf("seeded %d bulk products", len(ids))
	}
	idList := `"` + strings.Join(ids, `","`) + `"`
	total := products()
	start := time.Now()
	st, o := call(owner, "POST", "/v1/products/bulk", `{"ids":[`+idList+`],"action":"price_adjust","payload":{"mode":"percent","value":10}}`)
	if st != 200 || o["changed"].(float64) != 500 || o["failed"].(float64) != 0 {
		t.Fatalf("price adjust: %d %v", st, o)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("500 products took %v", d)
	}
	if n := count(`select count(*) from product_variants where business_id = $1 and sku like 'MS-%' and price = 11000`, w.biz); n != 500 {
		t.Fatalf("prices after +10%%: %d", n)
	}
	if n := count(`select count(*) from audit_log where business_id = $1 and action = 'product.price_changed' and data->>'source' = 'bulk'`, w.biz); n != 500 {
		t.Fatalf("bulk price audits: %d", n)
	}
	if n := count(`select count(*) from audit_log where business_id = $1 and action = 'product.bulk_price_adjust'`, w.biz); n != 1 {
		t.Fatalf("bulk audit: %d", n)
	}
	// Rounding half away from zero, and a price that would go negative is refused per product.
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":["`+ids[0]+`"],"action":"price_adjust","payload":{"mode":"percent","value":-5}}`)
	if st != 200 || o["changed"].(float64) != 1 { // 11000 - 550 = 10450
		t.Fatalf("percent down: %d %v", st, o)
	}
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":["`+ids[0]+`","`+ids[1]+`"],"action":"price_adjust","payload":{"mode":"amount","value":-10500}}`)
	items := o["items"].([]any)
	if st != 200 || o["changed"].(float64) != 1 || o["failed"].(float64) != 1 || items[0].(map[string]any)["code"] != "invalid_price" {
		t.Fatalf("negative: %d %v", st, o)
	}
	// Archive, restore, category, minimum stock.
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":[`+idList+`],"action":"archive","payload":{}}`)
	if st != 200 || o["changed"].(float64) != 500 || count(`select count(*) from products where business_id = $1 and name like 'Massal %' and archived_at is not null`, w.biz) != 500 {
		t.Fatalf("archive: %d %v", st, o)
	}
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":[`+idList+`],"action":"archive","payload":{}}`)
	if st != 200 || o["unchanged"].(float64) != 500 {
		t.Fatalf("archive twice: %d %v", st, o)
	}
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":[`+idList+`],"action":"restore","payload":{}}`)
	if st != 200 || o["changed"].(float64) != 500 {
		t.Fatalf("restore: %d %v", st, o)
	}
	var cat string
	_ = w.d.Owner.QueryRow(ctx, `select id::text from categories where business_id = $1 and archived_at is null limit 1`, w.biz).Scan(&cat)
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":[`+idList+`],"action":"set_category","payload":{"category_id":"`+cat+`"}}`)
	if st != 200 || o["changed"].(float64) != 500 || count(`select count(*) from products where business_id = $1 and name like 'Massal %' and category_id = $2`, w.biz, cat) != 500 {
		t.Fatalf("set category: %d %v", st, o)
	}
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":["`+ids[2]+`"],"action":"set_category","payload":{}}`)
	if st != 422 {
		t.Fatalf("set category without a value: %d %v", st, o)
	}
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":[`+idList+`],"action":"set_min_stock","payload":{"min_stock":"3"}}`)
	if st != 200 || o["changed"].(float64) != 500 || count(`select count(*) from product_variants where business_id = $1 and sku like 'MS-%' and min_stock = 3`, w.biz) != 500 {
		t.Fatalf("min stock: %d %v", st, o)
	}
	// Another business's product is not found; more than 500 ids is refused; nothing was deleted.
	var foreign string
	_ = w.d.Owner.QueryRow(ctx, `select id::text from products where business_id = $1 limit 1`, w.other).Scan(&foreign)
	st, o = call(owner, "POST", "/v1/products/bulk", `{"ids":["`+foreign+`"],"action":"archive","payload":{}}`)
	if st != 200 || o["failed"].(float64) != 1 || o["items"].([]any)[0].(map[string]any)["code"] != "not_found" {
		t.Fatalf("foreign id: %d %v", st, o)
	}
	var many []string
	for i := 0; i < 501; i++ {
		many = append(many, `"`+uuid.NewString()+`"`)
	}
	if st, o := call(owner, "POST", "/v1/products/bulk", `{"ids":[`+strings.Join(many, ",")+`],"action":"archive","payload":{}}`); st != 422 || o["code"] != "bulk_too_many" {
		t.Fatalf("501 ids: %d %v", st, o)
	}
	if products() != total {
		t.Fatalf("bulk actions changed the number of products: %d -> %d", total, products())
	}

	// Stock import: physical count and difference, one adjustment movement per differing variant.
	type sv struct{ id, sku string }
	var a, b sv
	_ = w.d.Owner.QueryRow(ctx, `select v.id::text, v.sku from product_variants v join products p on p.id = v.product_id
		where v.business_id = $1 and p.track_stock and v.archived_at is null and p.archived_at is null and v.sku not like 'MS-%' order by v.sku limit 1`, w.biz).Scan(&a.id, &a.sku)
	_ = w.d.Owner.QueryRow(ctx, `select v.id::text, v.sku from product_variants v join products p on p.id = v.product_id
		where v.business_id = $1 and p.track_stock and v.archived_at is null and p.archived_at is null and v.sku not like 'MS-%' order by v.sku desc limit 1`, w.biz).Scan(&b.id, &b.sku)
	if a.id == b.id || a.id == "" {
		t.Fatal("need two tracked variants")
	}
	onHand := func(id string) string {
		var s string
		_ = w.d.Owner.QueryRow(ctx, `select coalesce((select trim_scale(on_hand)::text from stock_balances where business_id = $1 and outlet_id = $2 and variant_id = $3), '0')`, w.biz, outlet, id).Scan(&s)
		return s
	}
	fields := map[string]string{"outlet_id": outlet.String()}
	sheet := "sku,jumlah fisik,selisih,catatan\n" + a.sku + ",42,,Hitung rak\n" + b.sku + ",,5,Barang masuk\n"
	if st, _ := cashier.uploadFile("/v1/stock/imports", "stok.csv", []byte(sheet), fields); st != 403 {
		t.Fatalf("cashier stock import: %d", st)
	}
	movementsBefore := count(`select count(*) from stock_movements where business_id = $1`, w.biz)
	bBefore := onHand(b.id)
	fields["dry_run"] = "true"
	st, res = owner.uploadFile("/v1/stock/imports", "stok.csv", []byte(sheet), fields)
	if st != 200 || res["committed"] != false || res["adjusted"].(float64) != 2 || count(`select count(*) from stock_movements where business_id = $1`, w.biz) != movementsBefore {
		t.Fatalf("stock dry run: %d %v", st, res)
	}
	delete(fields, "dry_run")
	st, res = owner.uploadFile("/v1/stock/imports", "stok.csv", []byte(sheet), fields)
	if st != 200 || res["committed"] != true || res["adjusted"].(float64) != 2 || res["import_id"] == nil {
		t.Fatalf("stock import: %d %v", st, res)
	}
	if onHand(a.id) != "42" {
		t.Fatalf("physical count: %s", onHand(a.id))
	}
	if n := count(`select count(*) from stock_movements where business_id = $1 and ref_type = 'stock_import' and ref_id = $2`, w.biz, res["import_id"]); n != 2 {
		t.Fatalf("movements of the import: %d", n)
	}
	if n := count(`select count(*) from stock_movements where business_id = $1 and ref_type = 'stock_import' and variant_id = $2 and qty_delta = 5 and reason = 'adjustment_in'`, w.biz, b.id); n != 1 {
		t.Fatalf("difference movement: %d (before %s, now %s)", n, bBefore, onHand(b.id))
	}
	// The same physical count again changes nothing; a bad row is reported and nothing is written.
	st, res = owner.uploadFile("/v1/stock/imports", "stok.csv", []byte("sku,jumlah fisik\n"+a.sku+",42\n"), map[string]string{"outlet_id": outlet.String()})
	if st != 200 || res["adjusted"].(float64) != 0 || res["skipped"].(float64) != 1 || res["committed"] != false {
		t.Fatalf("repeat: %d %v", st, res)
	}
	st, res = owner.uploadFile("/v1/stock/imports", "stok.csv", []byte("sku,jumlah fisik\n"+a.sku+",50\nTIDAK-ADA,3\n"), map[string]string{"outlet_id": outlet.String()})
	errs = res["errors"].([]any)
	if st != 200 || len(errs) != 1 || errs[0].(map[string]any)["code"] != "not_found" || res["committed"] != false || onHand(a.id) != "42" {
		t.Fatalf("bad row: %d %v", st, res)
	}
}

func TestProductEditImportNameCategoryStatus(t *testing.T) {
	w := newCatalogWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081399990011", "rahasia-owner"), "owner")
	prodA, prodB, prodC := uuid.New(), uuid.New(), uuid.New()
	w.execIn(t, w.biz, `insert into products (id, business_id, name, kind, track_stock, archived_at) values
		($2, $1, 'Kopi Susu', 'item', true, null), ($3, $1, 'Roti Bakar', 'item', true, null), ($4, $1, 'Produk Lama', 'item', true, now())`, w.biz, prodA, prodB, prodC)
	w.execIn(t, w.biz, `insert into product_variants (id, business_id, product_id, name, is_default, sku, price, sort) values
		(gen_random_uuid(), $1, $2, '', true, 'KOPI-R', 18000, 0), (gen_random_uuid(), $1, $2, 'Large', false, 'KOPI-L', 22000, 1),
		(gen_random_uuid(), $1, $3, '', true, 'ROTI', 9000, 0), (gen_random_uuid(), $1, $4, '', true, 'LAMA', 5000, 0)`, w.biz, prodA, prodB, prodC)
	_, file := owner.getBytes("/v1/products/export?format=csv&include_archived=true")
	recs, _ := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(file, []byte("\xef\xbb\xbf")))).ReadAll()
	idx := map[string]int{}
	for i, h := range recs[0] {
		idx[h] = i
	}
	set := func(sku, col, val string) {
		for _, r := range recs[1:] {
			if r[idx["sku"]] == sku {
				r[idx[col]] = val
				return
			}
		}
		t.Fatalf("no row %s", sku)
	}
	encode := func() []byte {
		var buf bytes.Buffer
		_ = csv.NewWriter(&buf).WriteAll(recs)
		return buf.Bytes()
	}
	// A product's rows must agree on its name.
	set("KOPI-R", "nama", "Kopi Susu Baru")
	st, res := owner.uploadFile("/v1/products/imports", "p.csv", encode(), map[string]string{"on_existing": "update_all", "dry_run": "true"})
	errs := res["errors"].([]any)
	if st != 200 || len(errs) != 1 || errs[0].(map[string]any)["code"] != "name_conflict" {
		t.Fatalf("name conflict: %d %v", st, res)
	}
	set("KOPI-L", "nama", "Kopi Susu Baru")
	set("ROTI", "kategori", "Roti dan Kue")
	set("ROTI", "status", "arsip")   // the only variant: the product is archived
	set("LAMA", "status", "aktif")   // an archived product comes back
	set("KOPI-L", "status", "arsip") // one variant of two: only the variant is archived
	st, res = owner.uploadFile("/v1/products/imports", "p.csv", encode(), map[string]string{"on_existing": "update_all"})
	if st != 200 || res["committed"] != true || res["updated"].(float64) != 4 || res["created"].(float64) != 0 || len(res["errors"].([]any)) != 0 {
		t.Fatalf("edit: %d %v", st, res)
	}
	var name string
	var arc bool
	_ = w.d.Owner.QueryRow(ctx, `select name, archived_at is not null from products where id = $1`, prodA).Scan(&name, &arc)
	if name != "Kopi Susu Baru" || arc {
		t.Fatalf("renamed product: %q archived=%v", name, arc)
	}
	var n int
	_ = w.d.Owner.QueryRow(ctx, `select count(*) from product_variants where product_id = $1 and archived_at is not null`, prodA).Scan(&n)
	if n != 1 {
		t.Fatalf("archived variants of Kopi: %d", n)
	}
	var cat string
	_ = w.d.Owner.QueryRow(ctx, `select c.name from products p join categories c on c.id = p.category_id where p.id = $1`, prodB).Scan(&cat)
	_ = w.d.Owner.QueryRow(ctx, `select archived_at is not null from products where id = $1`, prodB).Scan(&arc)
	if cat != "Roti dan Kue" || !arc {
		t.Fatalf("Roti: category %q archived %v", cat, arc)
	}
	_ = w.d.Owner.QueryRow(ctx, `select archived_at is not null from products where id = $1`, prodC).Scan(&arc)
	if arc {
		t.Fatal("Produk Lama was not restored")
	}
	// The devices learn about every touched product, archived ones as archive.
	_ = w.d.Owner.QueryRow(ctx, `select count(*) from change_log where business_id = $1 and entity = 'product' and entity_id = $2 and op = 'archive'`, w.biz, prodB).Scan(&n)
	if n != 1 {
		t.Fatalf("change_log archive entries for Roti: %d", n)
	}
	// Exporting the result and importing it again changes nothing.
	_, file = owner.getBytes("/v1/products/export?format=csv&include_archived=true")
	st, res = owner.uploadFile("/v1/products/imports", "p.csv", file, map[string]string{"on_existing": "update_all"})
	if st != 200 || res["updated"].(float64) != 0 || res["created"].(float64) != 0 || len(res["errors"].([]any)) != 0 {
		t.Fatalf("round trip after edit: %d %v", st, res)
	}
}
