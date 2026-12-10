//go:build integration

package main

// PAR-07 retail.price_types over real Postgres: the admin service (types, prices, customer types, Excel/CSV
// imports), the three sync entities, the retail.price_types.tag mutation that compares a paid sale with the
// type's prices, and row level security as pos_app.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/pricetypes"
	"pos/api/internal/modules/pricetypes/api"
	"pos/api/internal/platform/tenant"
)

type priceTypesRig struct {
	*salesWorld
	found *foundation
	svc   *pricetypes.Service
	cust  uuid.UUID // a customer of shop a
}

// newPriceTypesRig has the module on for shop a only; shop b keeps it off.
func newPriceTypesRig(t *testing.T) *priceTypesRig {
	t.Helper()
	w := newBareSalesWorld(t)
	run := tenant.New(w.d.App)
	found, err := newFoundation(run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	registerPriceTypesSync(w.svc, found.Modules)
	if _, err := found.Modules.Enable(context.Background(), w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	r := &priceTypesRig{salesWorld: w, found: found, svc: pricetypes.NewService(run, found.Modules), cust: uuid.New()}
	w.exec(t, w.a.biz, `insert into customers (id, business_id, name, phone, created_at) values ($1, $2, 'Bu Sari', '08123456789', now())`, r.cust, w.a.biz)
	return r
}

func (r *priceTypesRig) newType(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := r.svc.CreateType(context.Background(), r.a.biz, id, api.TypeInput{Name: name}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	return id
}

func (r *priceTypesRig) setPrice(t *testing.T, typeID, variant uuid.UUID, price int64) {
	t.Helper()
	if err := r.svc.SetPrice(context.Background(), r.a.biz, typeID, variant, &price, api.Actor{}); err != nil {
		t.Fatal(err)
	}
}

func (r *priceTypesRig) tag(t *testing.T, sh tenantShop, order, typeID uuid.UUID) syncapi.Result {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"order_id": order, "type_id": typeID})
	r.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: r.seq, Type: api.MutationTag, CreatedAt: time.Now().Add(-time.Minute), ActorID: sh.cashier, Payload: raw}
	res, _, err := r.salesWorld.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push tag: %v %v", res, err)
	}
	return res[0]
}

func TestPriceTypesAdminAndIsolation(t *testing.T) {
	r := newPriceTypesRig(t)
	ctx := context.Background()
	by := api.Actor{}

	// The module is off for shop b: nothing works there.
	wantProblem(t, func() error { _, err := r.svc.ListTypes(ctx, r.b.biz); return err }(), "module_not_active")

	reseller := r.newType(t, "Reseller")
	// Names are unique among active types, ignoring case; a resend of the same id is not an error.
	wantProblem(t, func() error {
		_, err := r.svc.CreateType(ctx, r.a.biz, uuid.New(), api.TypeInput{Name: " reseller "}, by)
		return err
	}(), "price_type_name_taken")
	if _, err := r.svc.CreateType(ctx, r.a.biz, reseller, api.TypeInput{Name: "Reseller"}, by); err != nil {
		t.Fatalf("resend: %v", err)
	}
	grosir := r.newType(t, "Grosir")

	// Prices: set, read in the matrix, clear.
	r.setPrice(t, reseller, r.a.coffee, 12000)
	wantProblem(t, r.svc.SetPrice(ctx, r.a.biz, reseller, r.a.coffee, ptrOf(int64(-1)), by), "price_types_invalid")
	wantProblem(t, r.svc.SetPrice(ctx, r.a.biz, uuid.New(), r.a.coffee, ptrOf(int64(1)), by), "price_type_not_found")
	wantProblem(t, r.svc.SetPrice(ctx, r.a.biz, reseller, uuid.New(), ptrOf(int64(1)), by), "variant_not_found")
	m, err := r.svc.Matrix(ctx, r.a.biz, api.MatrixQuery{})
	if err != nil || len(m.Types) != 2 || len(m.Items) != 2 {
		t.Fatalf("matrix: %+v %v", m, err)
	}
	for _, it := range m.Items {
		if it.VariantID == r.a.coffee && (len(it.Prices) != 1 || it.Prices[0].Price != 12000 || it.BasePrice != 15000) {
			t.Fatalf("coffee row: %+v", it)
		}
		if it.VariantID == r.a.tea && len(it.Prices) != 0 {
			t.Fatalf("tea has prices: %+v", it)
		}
	}

	// A customer has one type; devices hear about it.
	if _, err := r.svc.SetCustomerType(ctx, r.a.biz, r.cust, &reseller, by); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetCustomerType(ctx, r.a.biz, r.cust, &grosir, by); err != nil {
		t.Fatal(err)
	}
	ct, err := r.svc.CustomerTypes(ctx, r.a.biz, []uuid.UUID{r.cust, uuid.New()})
	if err != nil || len(ct) != 1 || ct[0].TypeID == nil || *ct[0].TypeID != grosir {
		t.Fatalf("customer types: %+v %v", ct, err)
	}
	wantProblem(t, func() error { _, err := r.svc.SetCustomerType(ctx, r.a.biz, uuid.New(), &grosir, by); return err }(), "customer_not_found")
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'price_type_customer'`); n != 2 {
		t.Fatalf("%d customer change_log rows, want 2", n)
	}

	// Sync readers: the device sees types, the price, the customer's type; a cleared price is gone.
	dev := r.a.dev()
	tx, err := r.d.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", r.a.biz.String()); err != nil {
		t.Fatal(err)
	}
	types, err := pricetypes.TypeReader().Snapshot(ctx, tx, dev, uuid.Nil, 100)
	prices, err2 := pricetypes.PriceReader().Snapshot(ctx, tx, dev, uuid.Nil, 100)
	custs, err3 := pricetypes.CustomerReader().Snapshot(ctx, tx, dev, uuid.Nil, 100)
	if err != nil || err2 != nil || err3 != nil || len(types) != 2 || len(prices) != 1 || len(custs) != 1 {
		t.Fatalf("snapshots: %d types, %d prices, %d customers (%v %v %v)", len(types), len(prices), len(custs), err, err2, err3)
	}
	tx.Rollback(ctx) //nolint:errcheck
	if err := r.svc.SetPrice(ctx, r.a.biz, reseller, r.a.coffee, nil, by); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from pricetypes_variant_prices where archived_at is not null`); n != 1 {
		t.Fatalf("%d archived prices, want 1", n)
	}

	// Archiving a type is not deleting it; the name is free again.
	if _, err := r.svc.UpdateType(ctx, r.a.biz, grosir, api.TypeInput{Name: "Grosir", Archived: true}, by); err != nil {
		t.Fatal(err)
	}
	r.newType(t, "Grosir")
	if ts, _ := r.svc.ListTypes(ctx, r.a.biz); len(ts) != 2 {
		t.Fatalf("%d active types, want 2", len(ts))
	}
	wantProblem(t, func() error {
		_, err := r.svc.UpdateType(ctx, r.a.biz, uuid.New(), api.TypeInput{Name: "X"}, by)
		return err
	}(), "price_type_not_found")

	// Row level security as pos_app: shop b (module on, no data) sees none of shop a's rows.
	if _, err := r.found.Modules.Enable(ctx, r.b.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if ts, err := r.svc.ListTypes(ctx, r.b.biz); err != nil || len(ts) != 0 {
		t.Fatalf("shop b sees %d types (%v)", len(ts), err)
	}
	// And directly as pos_app (the API's role, subject to RLS) with shop b's tenant set.
	for _, q := range []string{`select count(*) from pricetypes_types`, `select count(*) from pricetypes_variant_prices`, `select count(*) from pricetypes_customer_types`, `select count(*) from pricetypes_order_tags`} {
		var n int
		if err := tenant.New(r.d.App).ReadTx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error { return tx.QueryRow(ctx, q).Scan(&n) }); err != nil || n != 0 {
			t.Fatalf("%s as pos_app for shop b: %d rows (%v)", q, n, err)
		}
	}
	var seen int
	if err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from pricetypes_types`).Scan(&seen)
	}); err != nil || seen != 3 {
		t.Fatalf("pos_app for shop a sees %d types (%v), want its own 3", seen, err)
	}
	wantProblem(t, func() error { _, err := r.svc.SetCustomerType(ctx, r.b.biz, r.cust, &reseller, by); return err }(), "customer_not_found")
}

func ptrOf[T any](v T) *T { return &v }

func TestPriceTypesTagComparesSaleWithTypePrices(t *testing.T) {
	r := newPriceTypesRig(t)
	reseller := r.newType(t, "Reseller")

	// Coffee is sold at Rp15.000 (the sale of the helper); the reseller price is Rp12.000, so a reseller sale at
	// Rp15.000 is a mismatch. Tea has no reseller price and is not checked.
	r.setPrice(t, reseller, r.a.coffee, 12000)
	s := r.a.sale()
	s.order["customer_id"] = r.cust
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	want(t, r.tag(t, r.a, s.id(), reseller), syncapi.NeedsReview, api.ReviewPriceUnverified)
	if n := r.count(t, r.a.biz, `select count(*) from pricetypes_order_tags where status = 'price_unverified' and jsonb_array_length(mismatches) = 1`); n != 1 {
		t.Fatalf("%d unverified tags, want 1", n)
	}
	// The tag is one row per order: a resend gives the same answer and adds nothing; the sale is untouched.
	want(t, r.tag(t, r.a, s.id(), reseller), syncapi.NeedsReview, api.ReviewPriceUnverified)
	if n := r.count(t, r.a.biz, `select count(*) from pricetypes_order_tags`); n != 1 {
		t.Fatalf("%d tags after a resend, want 1", n)
	}
	if _, err := r.d.Owner.Exec(context.Background(), `update pricetypes_order_tags set status = 'ok'`); err == nil {
		t.Fatal("a tag accepted an update")
	}

	// The price matches: applied clean.
	r.setPrice(t, reseller, r.a.coffee, 15000)
	s2 := r.a.sale()
	s2.order["customer_id"] = r.cust
	want(t, r.push(t, r.a, r.a.cashier, s2), syncapi.Applied, "")
	want(t, r.tag(t, r.a, s2.id(), reseller), syncapi.Applied, "")

	// A type on a sale without a customer is flagged, even when the prices match.
	s3 := r.a.sale()
	want(t, r.push(t, r.a, r.a.cashier, s3), syncapi.Applied, "")
	want(t, r.tag(t, r.a, s3.id(), reseller), syncapi.NeedsReview, api.ReviewPriceUnverified)
	if n := r.count(t, r.a.biz, `select count(*) from pricetypes_order_tags where status = 'no_customer'`); n != 1 {
		t.Fatalf("%d no_customer tags, want 1", n)
	}

	// Refused: a sale the server does not have, an unknown type.
	want(t, r.tag(t, r.a, uuid.New(), reseller), syncapi.Rejected, api.RejectUnknownOrder)
	s4 := r.a.sale()
	want(t, r.push(t, r.a, r.a.cashier, s4), syncapi.Applied, "")
	want(t, r.tag(t, r.a, s4.id(), uuid.New()), syncapi.Rejected, api.RejectUnknownType)

	// Module off (shop b): rejected.
	sb := r.b.sale()
	want(t, r.push(t, r.b, r.b.cashier, sb), syncapi.Applied, "")
	want(t, r.tag(t, r.b, sb.id(), reseller), syncapi.Rejected, api.RejectModuleInactive)
}

func TestPriceTypesImports(t *testing.T) {
	r := newPriceTypesRig(t)
	ctx := context.Background()
	by := api.Actor{}
	reseller := r.newType(t, "Reseller")
	r.newType(t, "Member")
	sku := "S" + r.a.coffee.String()
	teaSKU := "S" + r.a.tea.String()

	// The export is the template: it names a column for every active type.
	f, err := r.svc.ExportPrices(ctx, r.a.biz, "csv", by)
	if err != nil || !strings.Contains(string(f.Data), "harga:Reseller") || !strings.Contains(string(f.Data), "harga:Member") {
		t.Fatalf("export: %q %v", f.Data, err)
	}

	// A dry run writes nothing; a bad row stops the whole file.
	good := "SKU,harga:Reseller,harga:Member\n" + sku + ",12.000,13000\n" + teaSKU + ",,-\n"
	res, err := r.svc.ImportPrices(ctx, r.a.biz, api.ImportRequest{FileName: "h.csv", Data: []byte(good), DryRun: true}, by)
	if err != nil || len(res.Errors) != 0 || res.Changed != 2 || res.Committed {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from pricetypes_variant_prices`); n != 0 {
		t.Fatalf("a dry run wrote %d prices", n)
	}
	bad := "SKU,harga:Reseller\n" + sku + ",abc\nNOPE,100\n" + sku + ",100\n"
	res, err = r.svc.ImportPrices(ctx, r.a.biz, api.ImportRequest{Data: []byte(bad)}, by)
	if err != nil || res.Committed || len(res.Errors) != 3 {
		t.Fatalf("bad file: %+v %v", res, err)
	}
	codes := []string{res.Errors[0].Code, res.Errors[1].Code, res.Errors[2].Code}
	if codes[0] != "not_rupiah" || codes[1] != "variant_not_found" || codes[2] != "duplicate_row" {
		t.Fatalf("codes %v", codes)
	}
	if n := r.count(t, r.a.biz, `select count(*) from pricetypes_variant_prices`); n != 0 {
		t.Fatalf("a bad file wrote %d prices", n)
	}
	// A file without any type column is refused with a message, not silently ignored.
	res, err = r.svc.ImportPrices(ctx, r.a.biz, api.ImportRequest{Data: []byte("SKU,harga:Lain\n" + sku + ",1\n")}, by)
	if err != nil || res.Committed || len(res.Errors) != 1 || res.Errors[0].Code != "no_price_column" {
		t.Fatalf("no column: %+v %v", res, err)
	}

	res, err = r.svc.ImportPrices(ctx, r.a.biz, api.ImportRequest{FileName: "h.csv", Data: []byte(good)}, by)
	if err != nil || !res.Committed || res.Changed != 2 || res.Unchanged != 1 {
		t.Fatalf("import: %+v %v", res, err)
	}
	// Again: nothing changes; "-" cleared the tea price that never existed.
	res, err = r.svc.ImportPrices(ctx, r.a.biz, api.ImportRequest{Data: []byte(good)}, by)
	if err != nil || res.Committed || res.Changed != 0 || res.Unchanged != 3 {
		t.Fatalf("second import: %+v %v", res, err)
	}
	m, _ := r.svc.Matrix(ctx, r.a.biz, api.MatrixQuery{Query: "kopi"})
	if len(m.Items) == 0 {
		t.Fatalf("matrix query: %+v", m)
	}

	// Customer types by phone (written the way people type it) or by name; a customer is never created.
	csv := "nomor HP,tipe\n+62 812-3456-789,Reseller\n"
	res, err = r.svc.ImportCustomerTypes(ctx, r.a.biz, api.ImportRequest{Data: []byte(csv)}, by)
	if err != nil || !res.Committed || res.Changed != 1 {
		t.Fatalf("customer import by phone: %+v %v", res, err)
	}
	if ct, _ := r.svc.CustomerTypes(ctx, r.a.biz, []uuid.UUID{r.cust}); len(ct) != 1 || *ct[0].TypeID != reseller {
		t.Fatalf("type after import: %+v", ct)
	}
	res, err = r.svc.ImportCustomerTypes(ctx, r.a.biz, api.ImportRequest{Data: []byte("nama,tipe\nbu sari,-\n")}, by)
	if err != nil || !res.Committed || res.Changed != 1 {
		t.Fatalf("customer import by name: %+v %v", res, err)
	}
	if ct, _ := r.svc.CustomerTypes(ctx, r.a.biz, []uuid.UUID{r.cust}); len(ct) != 0 {
		t.Fatalf("type not cleared: %+v", ct)
	}
	res, err = r.svc.ImportCustomerTypes(ctx, r.a.biz, api.ImportRequest{Data: []byte("nama,tipe\nOrang Asing,Reseller\nBu Sari,Tidak Ada\n")}, by)
	if err != nil || res.Committed || len(res.Errors) != 2 || res.Errors[0].Code != "customer_not_found" || res.Errors[1].Code != "unknown_type" {
		t.Fatalf("bad customer import: %+v %v", res, err)
	}
}

// With every module on (newSalesWorld), the ordinary cashier flow is not changed by this module being registered.
func TestPriceTypesModuleOnDoesNotChangeASale(t *testing.T) {
	w := newSalesWorld(t)
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
}
