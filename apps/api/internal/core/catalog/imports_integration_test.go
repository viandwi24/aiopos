//go:build integration

package catalog_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog/api"
)

func (w *world) importCSV(body string, mod ...func(*api.ImportRequest)) api.ImportResult {
	w.t.Helper()
	res, err := w.tryImport(body, mod...)
	if err != nil {
		w.t.Fatalf("import: %v", err)
	}
	return res
}

func (w *world) tryImport(body string, mod ...func(*api.ImportRequest)) (api.ImportResult, error) {
	in := api.ImportRequest{FileName: "produk.csv", Data: []byte(body)}
	for _, m := range mod {
		m(&in)
	}
	return w.svc.ImportProducts(w.ctx, in)
}

func (w *world) productCount() int {
	w.t.Helper()
	var n int
	if err := w.d.Owner.QueryRow(context.Background(), `select count(*) from products where business_id = $1`, w.biz).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) outlet() uuid.UUID {
	w.t.Helper()
	var id uuid.UUID
	err := w.d.Owner.QueryRow(context.Background(),
		`select id from outlets where business_id = $1 and archived_at is null order by id limit 1`, w.biz).Scan(&id)
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

func validOnly(in *api.ImportRequest)  { in.Mode = api.ImportModeValidOnly }
func dryRun(in *api.ImportRequest)     { in.DryRun = true }
func updateMode(in *api.ImportRequest) { in.OnExisting = api.ImportExistingUpdate }

const badFile = `nama,varian,harga jual,harga modal,kategori,sku,barcode,stok awal,lacak stok
Es Teh,,8000,3000,Minuman,ET-1,,,
,,5000,,,,,,
Kopi,,dua ribu,,,,,,
Roti,,6000,,Makanan,ET-1,,,
Air,,4000,,,,,,mungkin
`

func TestImportReportsEveryBadRowAndWritesNothingByDefault(t *testing.T) {
	w := newWorld(t)
	before := w.productCount()
	res := w.importCSV(badFile)
	if res.Committed || res.ImportID != nil || w.productCount() != before {
		t.Fatalf("all_or_nothing with errors wrote something: %+v", res)
	}
	want := map[string]string{"3/nama": "required", "4/harga jual": "not_rupiah", "5/sku": "duplicate_in_file", "6/lacak stok": "invalid"}
	if len(res.Errors) != len(want) {
		t.Fatalf("errors: %+v", res.Errors)
	}
	for _, e := range res.Errors {
		if want[fmt.Sprintf("%d/%s", e.Row, e.Column)] != e.Code || e.Message == "" {
			t.Errorf("unexpected error %+v", e)
		}
	}
	if res.TotalRows != 5 || res.ValidRows != 1 || len(res.Rows) != 5 || res.Rows[0].Action != api.ImportCreate || res.Rows[1].Action != api.ImportError {
		t.Fatalf("report: %+v", res)
	}

	// valid_only: the good row goes in, the bad ones stay out (CORE-10 rule 3).
	res = w.importCSV(badFile, validOnly)
	if !res.Committed || res.ImportID == nil || res.Created != 1 || w.productCount() != before+1 {
		t.Fatalf("valid_only: %+v", res)
	}
	page, err := w.svc.ListProducts(w.ctx, api.ListFilter{SKU: "ET-1"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("imported product: %+v %v", page, err)
	}
	p := page.Items[0]
	v := p.Variants[0]
	if p.Name != "Es Teh" || p.CategoryID == nil || v.Price != 8000 || v.Cost == nil || *v.Cost != 3000 || !v.IsDefault || !p.TrackStock {
		t.Fatalf("product: %+v %+v", p, v)
	}
	if w.changes(api.EntityProduct, p.ID, api.OpUpsert) != 1 || w.changes(api.EntityCategory, *p.CategoryID, api.OpUpsert) != 1 {
		t.Fatal("an imported product and its new category must reach the devices")
	}
	var n int
	_ = w.d.Owner.QueryRow(context.Background(), `select count(*) from product_imports where business_id = $1 and error_count = 4 and created_count = 1`, w.biz).Scan(&n)
	if n != 1 {
		t.Fatalf("import record: %d", n)
	}
}

func TestImportTwiceCreatesNoDuplicates(t *testing.T) {
	w := newWorld(t)
	file := `nama,varian,harga jual,sku,kategori
Kaos Polos,S,50.000,KP-S,Pakaian
Kaos Polos,M,50.000,KP-M,pakaian
Kaos Polos,L,55.000,KP-L,PAKAIAN
Topi,,35000,TP-1,
`
	res := w.importCSV(file)
	if !res.Committed || res.Created != 4 {
		t.Fatalf("first import: %+v", res)
	}
	page, _ := w.svc.ListProducts(w.ctx, api.ListFilter{SKU: "KP-M"})
	kaos := page.Items[0]
	if len(kaos.Variants) != 3 || kaos.Variants[0].Name != "S" || !kaos.Variants[0].IsDefault || kaos.Variants[2].Price != 55000 {
		t.Fatalf("variants: %+v", kaos.Variants)
	}
	cats, _ := w.svc.ListCategories(w.ctx, false)
	pakaian := 0
	for _, c := range cats {
		if strings.EqualFold(c.Name, "pakaian") {
			pakaian++
		}
	}
	if pakaian != 1 {
		t.Fatalf("category created %d times", pakaian)
	}

	// Same file again: everything is skipped, nothing is written (CORE-10 criterion 3).
	before := w.productCount()
	res = w.importCSV(file)
	if res.Committed || res.Skipped != 4 || res.Created != 0 || w.productCount() != before {
		t.Fatalf("second import: %+v", res)
	}

	// update: a changed price is applied; unchanged rows stay skipped; a new size joins the product.
	file2 := strings.Replace(file, "KP-L,PAKAIAN", "KP-L,", 1)
	file2 = strings.Replace(file2, "55.000", "57.500", 1) + "Kaos Polos,XL,60000,KP-XL,\n"
	res = w.importCSV(file2, updateMode)
	if !res.Committed || res.Updated != 1 || res.Skipped != 3 || res.Created != 1 || w.productCount() != before {
		t.Fatalf("update import: %+v", res)
	}
	got, _ := w.svc.GetProduct(w.ctx, kaos.ID)
	if len(got.Variants) != 4 || got.Variants[2].Price != 57500 || got.Variants[3].Name != "XL" || got.Variants[3].IsDefault {
		t.Fatalf("after update: %+v", got.Variants)
	}
}

func TestImportGroupsAndDryRun(t *testing.T) {
	w := newWorld(t)
	file := `nama,varian,harga jual
Kopi,Panas,15000
kopi,,16000
Kopi,panas,17000
`
	res := w.importCSV(file)
	if res.Committed || len(res.Errors) != 2 || res.Errors[0].Code != "variant_required" || res.Errors[1].Code != "duplicate_in_file" {
		t.Fatalf("groups: %+v", res.Errors)
	}
	before := w.productCount()
	res = w.importCSV("nama,harga jual\nA,1000\nB,2000\n", dryRun)
	if res.Committed || !res.DryRun || res.Created != 2 || w.productCount() != before {
		t.Fatalf("dry run: %+v", res)
	}
}

func TestImportOpeningStock(t *testing.T) {
	w := newWorld(t)
	outlet := w.outlet()
	file := "nama,harga jual,stok awal,lacak stok\nGula,15000,\"12,5\",ya\nJasa Cuci,20000,,tidak\nGaram,5000,3,tidak\n"
	res := w.importCSV(file, func(in *api.ImportRequest) { in.OutletID = &outlet })
	if res.Committed || len(res.Errors) != 1 || res.Errors[0].Code != "stock_untracked" || res.Errors[0].Row != 4 {
		t.Fatalf("untracked stock: %+v", res)
	}
	file = strings.Replace(file, "Garam,5000,3,tidak", "Garam,5000,3,", 1)
	res = w.importCSV(file, func(in *api.ImportRequest) { in.OutletID = &outlet })
	if !res.Committed || res.Created != 3 {
		t.Fatalf("stock import: %+v", res)
	}
	var onHand string
	var moves int
	err := w.d.Owner.QueryRow(context.Background(), `
		select b.on_hand::text, (select count(*) from stock_movements m where m.business_id = b.business_id and m.variant_id = b.variant_id and m.reason = 'initial' and m.ref_id = $3)
		from stock_balances b join product_variants v on v.business_id = b.business_id and v.id = b.variant_id
		join products p on p.business_id = v.business_id and p.id = v.product_id
		where b.business_id = $1 and b.outlet_id = $2 and p.name = 'Gula'`, w.biz, outlet, *res.ImportID).Scan(&onHand, &moves)
	if err != nil || onHand != "12.500" || moves != 1 {
		t.Fatalf("stock: %s %d %v", onHand, moves, err)
	}

	// With two active outlets the caller must choose.
	if _, err := w.d.Owner.Exec(context.Background(), `insert into outlets (id, business_id, code, name) values ($1, $2, 'DUA', 'Outlet Dua')`, uuid.New(), w.biz); err != nil {
		t.Fatal(err)
	}
	_, err = w.tryImport("nama,harga jual,stok awal\nKecap,9000,4\n")
	wantCode(t, err, "import_outlet_required")
	other := uuid.New()
	_, err = w.tryImport("nama,harga jual,stok awal\nKecap,9000,4\n", func(in *api.ImportRequest) { in.OutletID = &other })
	wantCode(t, err, "validation_failed")
}

func TestImportThousandRowsIsQuick(t *testing.T) {
	w := newWorld(t)
	var b strings.Builder
	b.WriteString("nama,varian,harga jual,harga modal,kategori,sku,barcode\n")
	for i := range 1000 {
		fmt.Fprintf(&b, "Produk %d,,%d,%d,Kategori %d,SKU-%05d,899%010d\n", i, 1000+i, 500+i, i%10, i, i)
	}
	start := time.Now()
	res := w.importCSV(b.String())
	took := time.Since(start)
	if !res.Committed || res.Created != 1000 {
		t.Fatalf("1000 rows: created %d, errors %+v", res.Created, res.Errors[:min(3, len(res.Errors))])
	}
	if took > 30*time.Second {
		t.Fatalf("1000 rows took %s (CORE-10 criterion 1: under 30 s)", took)
	}
	t.Logf("1000 rows in %s", took)
}

func TestImportIsolation(t *testing.T) {
	w := newWorld(t)
	w.importCSV("nama,harga jual,sku\nRahasia,1000,RH-1\n")
	// The other business may use the same SKU; it is a different catalog.
	res, err := w.svc.ImportProducts(w.octx, api.ImportRequest{FileName: "x.csv", Data: []byte("nama,harga jual,sku\nMilik Lain,2000,RH-1\n")})
	if err != nil || !res.Committed || res.Created != 1 || res.Skipped != 0 {
		t.Fatalf("other business: %+v %v", res, err)
	}
	var n int
	tx, err := w.d.App.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, _ = tx.Exec(context.Background(), `select set_config('app.business_id', $1, true)`, w.other.String())
	if err := tx.QueryRow(context.Background(), `select count(*) from product_imports where business_id = $1`, w.biz).Scan(&n); err != nil || n != 0 {
		t.Fatalf("other business sees %d of our imports (%v)", n, err)
	}
}
