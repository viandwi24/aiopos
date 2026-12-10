//go:build integration

package catalog_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog"
	"pos/api/internal/core/catalog/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/money"
	"pos/api/internal/platform/tenant"
)

type world struct {
	d     *dbtest.DB
	svc   *catalog.Service
	biz   uuid.UUID
	other uuid.UUID
	ctx   context.Context // acts for biz
	octx  context.Context // acts for other
	t     *testing.T
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	w := &world{d: dbtest.New(t), biz: uuid.New(), other: uuid.New(), t: t}
	cat, err := dbtest.LoadCatalog(ctx, w.d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	for _, b := range []uuid.UUID{w.biz, w.other} {
		if err := g.Seed(ctx, w.d.Owner, b); err != nil {
			t.Fatal(err)
		}
	}
	w.svc = catalog.New(tenant.New(w.d.App))
	w.ctx = tenant.WithBusiness(ctx, w.biz)
	w.octx = tenant.WithBusiness(ctx, w.other)
	return w
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var c apperr.Coded
	if !errors.As(err, &c) || c.Code() != code {
		t.Fatalf("error = %v, want code %q", err, code)
	}
}

func (w *world) product(name string, price money.IDR, mod ...func(*api.CreateProduct)) api.Product {
	w.t.Helper()
	in := api.CreateProduct{ID: uuid.New(), Name: name, Price: price}
	for _, m := range mod {
		m(&in)
	}
	p, err := w.svc.CreateProduct(w.ctx, in)
	if err != nil {
		w.t.Fatalf("create %q: %v", name, err)
	}
	return p
}

// changes counts the change_log entries of an entity for the business.
func (w *world) changes(entity string, id uuid.UUID, op string) int {
	w.t.Helper()
	var n int
	err := w.d.Owner.QueryRow(context.Background(),
		`select count(*) from change_log where business_id = $1 and entity = $2 and entity_id = $3 and op = $4`,
		w.biz, entity, id, op).Scan(&n)
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func TestCreateProductNeedsOnlyNameAndPrice(t *testing.T) {
	w := newWorld(t)
	p := w.product("  Nasi Goreng ", 25000)
	if p.Name != "Nasi Goreng" || p.Kind != api.KindItem || !p.TrackStock || p.Archived || p.ETag() == "" {
		t.Fatalf("product: %+v", p)
	}
	if len(p.Variants) != 1 || !p.Variants[0].IsDefault || p.Variants[0].Price != 25000 || p.Variants[0].Name != "" || p.Variants[0].SKU == "" {
		t.Fatalf("default variant: %+v", p.Variants)
	}
	if p.ModifierGroupIDs == nil {
		t.Error("modifier_group_ids must be [] not null")
	}
	if w.changes(api.EntityProduct, p.ID, api.OpUpsert) != 1 {
		t.Error("create must write one change_log upsert")
	}
	svc := w.product("Cuci Motor", 15000, func(in *api.CreateProduct) { in.Kind = api.KindService })
	if svc.TrackStock {
		t.Error("a service does not track stock by default")
	}
	got, err := w.svc.GetProduct(w.ctx, p.ID)
	if err != nil || got.ETag() != p.ETag() {
		t.Fatalf("get: %v etag %s vs %s", err, got.ETag(), p.ETag())
	}
}

func TestCreateRejections(t *testing.T) {
	w := newWorld(t)
	p := w.product("Kopi", 18000, func(in *api.CreateProduct) { in.SKU = "KOPI-1" })
	_, err := w.svc.CreateProduct(w.ctx, api.CreateProduct{ID: p.ID, Name: "Lain", Price: 1})
	wantCode(t, err, "id_taken")
	_, err = w.svc.CreateProduct(w.ctx, api.CreateProduct{ID: uuid.New(), Name: "Kopi 2", Price: 1, SKU: "KOPI-1"})
	wantCode(t, err, "sku_taken")
	// The failed create left nothing behind.
	page, err := w.svc.ListProducts(w.ctx, api.ListFilter{Query: "Kopi 2"})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("rolled back create is visible: %v %v", page.Items, err)
	}
	cases := map[string]api.CreateProduct{
		"blank name":   {ID: uuid.New(), Name: " ", Price: 1},
		"negative":     {ID: uuid.New(), Name: "x", Price: -5},
		"absurd":       {ID: uuid.New(), Name: "x", Price: api.MaxPrice + 1},
		"bad kind":     {ID: uuid.New(), Name: "x", Price: 1, Kind: "food"},
		"no id":        {Name: "x", Price: 1},
		"bad category": {ID: uuid.New(), Name: "x", Price: 1, CategoryID: ptr(uuid.New())},
	}
	for name, in := range cases {
		if _, err := w.svc.CreateProduct(w.ctx, in); err == nil {
			t.Errorf("%s accepted", name)
		} else {
			wantCode(t, err, "validation_failed")
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestSKUWarningLookupAndUniqueness(t *testing.T) {
	w := newWorld(t)
	p := w.product("Teh", 5000, func(in *api.CreateProduct) { in.SKU = "TEH-1" })
	page, err := w.svc.ListProducts(w.ctx, api.ListFilter{SKU: "TEH-1"})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != p.ID {
		t.Fatalf("sku lookup: %v %v", page.Items, err)
	}
	// Archived products keep their SKU: it still blocks reuse, and the lookup still finds it.
	if _, err := w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{Archived: api.Some(true)}); err != nil {
		t.Fatal(err)
	}
	if page, _ = w.svc.ListProducts(w.ctx, api.ListFilter{SKU: "TEH-1"}); len(page.Items) != 1 {
		t.Error("an archived product must still answer the SKU lookup")
	}
	_, err = w.svc.CreateProduct(w.ctx, api.CreateProduct{ID: uuid.New(), Name: "Teh 2", Price: 1, SKU: "TEH-1"})
	wantCode(t, err, "sku_taken")
	// The same SKU in another business is fine.
	if _, err := w.svc.CreateProduct(w.octx, api.CreateProduct{ID: uuid.New(), Name: "Teh", Price: 1, SKU: "TEH-1"}); err != nil {
		t.Fatalf("other business: %v", err)
	}
	// Changing a variant's SKU to a used one is refused; keeping its own is not.
	q := w.product("Susu", 7000, func(in *api.CreateProduct) { in.SKU = "SUSU-1" })
	_, err = w.svc.UpdateVariant(w.ctx, q.ID, q.Variants[0].ID, "", api.UpdateVariant{SKU: api.Some("TEH-1")})
	wantCode(t, err, "sku_taken")
	if _, err = w.svc.UpdateVariant(w.ctx, q.ID, q.Variants[0].ID, "", api.UpdateVariant{SKU: api.Some("SUSU-1")}); err != nil {
		t.Fatalf("own SKU: %v", err)
	}
}

func TestUpdateProductAndETag(t *testing.T) {
	w := newWorld(t)
	cat, err := w.svc.CreateCategory(w.ctx, api.CreateCategory{ID: uuid.New(), Name: "Minuman"})
	if err != nil {
		t.Fatal(err)
	}
	p := w.product("Es Jeruk", 8000)
	up, err := w.svc.UpdateProduct(w.ctx, p.ID, p.ETag(), api.UpdateProduct{
		Name: api.Some("Es Jeruk Peras"), CategoryID: api.Some(&cat.ID), TaxExempt: api.Some(true),
	})
	if err != nil || up.Name != "Es Jeruk Peras" || up.CategoryID == nil || *up.CategoryID != cat.ID || !up.TaxExempt {
		t.Fatalf("update: %+v %v", up, err)
	}
	if up.ETag() == p.ETag() {
		t.Error("ETag must move after a change")
	}
	_, err = w.svc.UpdateProduct(w.ctx, p.ID, p.ETag(), api.UpdateProduct{Name: api.Some("Basi")})
	wantCode(t, err, "precondition_failed")
	// null clears the category; absent leaves it.
	up, err = w.svc.UpdateProduct(w.ctx, p.ID, up.ETag(), api.UpdateProduct{CategoryID: api.Some[*uuid.UUID](nil)})
	if err != nil || up.CategoryID != nil || up.Name != "Es Jeruk Peras" {
		t.Fatalf("clear category: %+v %v", up, err)
	}
	// An archived category cannot take new products.
	if _, err := w.svc.UpdateCategory(w.ctx, cat.ID, api.UpdateCategory{Archived: api.Some(true)}); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{CategoryID: api.Some(&cat.ID)})
	wantCode(t, err, "validation_failed")
	// No field sent: nothing changes, nothing is logged.
	before := w.changes(api.EntityProduct, p.ID, api.OpUpsert)
	same, err := w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{})
	if err != nil || same.ETag() != up.ETag() || w.changes(api.EntityProduct, p.ID, api.OpUpsert) != before {
		t.Fatalf("empty patch: %v", err)
	}
}

func TestArchiveRestoreWritesChanges(t *testing.T) {
	w := newWorld(t)
	p := w.product("Bakso", 20000)
	if _, err := w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{Archived: api.Some(true)}); err != nil {
		t.Fatal(err)
	}
	if w.changes(api.EntityProduct, p.ID, api.OpArchive) != 1 {
		t.Error("archiving must log op=archive")
	}
	page, _ := w.svc.ListProducts(w.ctx, api.ListFilter{Query: "Bakso"})
	if len(page.Items) != 0 {
		t.Error("archived product is listed by default")
	}
	page, _ = w.svc.ListProducts(w.ctx, api.ListFilter{Query: "Bakso", IncludeArchived: true})
	if len(page.Items) != 1 || !page.Items[0].Archived {
		t.Fatalf("include_archived: %+v", page.Items)
	}
	back, err := w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{Archived: api.Some(false)})
	if err != nil || back.Archived || w.changes(api.EntityProduct, p.ID, api.OpUpsert) != 2 {
		t.Fatalf("restore: %+v %v", back, err)
	}
}

// Archiving the last variant is allowed while the product is archived, but the product must not
// come back without a variant to sell (Fajar's finding on #79).
func TestRestoreNeedsAnActiveVariant(t *testing.T) {
	w := newWorld(t)
	p := w.product("Es Teh", 8000)
	def := p.Variants[0]
	if _, err := w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{Archived: api.Some(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.UpdateVariant(w.ctx, p.ID, def.ID, "", api.UpdateVariant{Archived: api.Some(true)}); err != nil {
		t.Fatalf("archive the last variant of an archived product: %v", err)
	}
	before := w.changes(api.EntityProduct, p.ID, api.OpUpsert)
	_, err := w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{Archived: api.Some(false)})
	wantCode(t, err, "last_active_variant")
	if w.changes(api.EntityProduct, p.ID, api.OpUpsert) != before {
		t.Error("a refused restore must not reach the devices")
	}
	got, err := w.svc.GetProduct(w.ctx, p.ID)
	if err != nil || !got.Archived {
		t.Fatalf("the product must stay archived: %+v %v", got, err)
	}

	// Restore one variant (allowed, the product is archived), and now the product may return.
	if _, err := w.svc.UpdateVariant(w.ctx, p.ID, def.ID, "", api.UpdateVariant{Archived: api.Some(false)}); err != nil {
		t.Fatal(err)
	}
	back, err := w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{Archived: api.Some(false)})
	if err != nil || back.Archived {
		t.Fatalf("restore with an active variant: %+v %v", back, err)
	}
}

func TestVariants(t *testing.T) {
	w := newWorld(t)
	p := w.product("Kopi Susu", 18000)
	def := p.Variants[0]
	// Only variant: cannot be archived.
	_, err := w.svc.UpdateVariant(w.ctx, p.ID, def.ID, "", api.UpdateVariant{Archived: api.Some(true)})
	wantCode(t, err, "last_active_variant")

	large := uuid.New()
	p2, err := w.svc.AddVariant(w.ctx, p.ID, api.CreateVariant{ID: large, Name: "Large", Price: 22000, Cost: ptr(money.IDR(9000)), Barcode: "899123"})
	if err != nil || len(p2.Variants) != 2 || p2.Variants[0].ID != def.ID || p2.Variants[1].ID != large {
		t.Fatalf("add: %+v %v", p2.Variants, err)
	}
	if v := p2.Variants[1]; v.IsDefault || v.Price != 22000 || v.Cost == nil || *v.Cost != 9000 || v.Barcode == nil || *v.Barcode != "899123" || v.SKU == "" {
		t.Fatalf("large: %+v", v)
	}
	if p2.ETag() == p.ETag() {
		t.Error("adding a variant must move the product ETag")
	}
	_, err = w.svc.AddVariant(w.ctx, p.ID, api.CreateVariant{ID: uuid.New(), Name: " ", Price: 1})
	wantCode(t, err, "validation_failed")
	_, err = w.svc.AddVariant(w.ctx, p.ID, api.CreateVariant{ID: large, Name: "Dup", Price: 1})
	wantCode(t, err, "id_taken")

	// Stale If-Match is refused; a fresh one edits price, clears cost and barcode.
	_, err = w.svc.UpdateVariant(w.ctx, p.ID, large, p.ETag(), api.UpdateVariant{Price: api.Some(money.IDR(23000))})
	wantCode(t, err, "precondition_failed")
	p3, err := w.svc.UpdateVariant(w.ctx, p.ID, large, p2.ETag(), api.UpdateVariant{
		Price: api.Some(money.IDR(23000)), Cost: api.Some[*money.IDR](nil), Barcode: api.Some[*string](nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := p3.Variants[1]; v.Price != 23000 || v.Cost != nil || v.Barcode != nil || v.Name != "Large" {
		t.Fatalf("after patch: %+v", v)
	}
	// Now the default one may go, and then the other is the last one.
	p4, err := w.svc.UpdateVariant(w.ctx, p.ID, def.ID, "", api.UpdateVariant{Archived: api.Some(true)})
	if err != nil || !p4.Variants[0].Archived {
		t.Fatalf("archive default: %+v %v", p4, err)
	}
	_, err = w.svc.UpdateVariant(w.ctx, p.ID, large, "", api.UpdateVariant{Archived: api.Some(true)})
	wantCode(t, err, "last_active_variant")
	// A variant of another product is not found through this one.
	other := w.product("Teh Tarik", 9000)
	_, err = w.svc.UpdateVariant(w.ctx, other.ID, large, "", api.UpdateVariant{Price: api.Some(money.IDR(1))})
	wantCode(t, err, "not_found")
	if w.changes(api.EntityProduct, p.ID, api.OpUpsert) < 3 {
		t.Error("each variant change must log the product")
	}
}

func TestListOrderPagingAndSearch(t *testing.T) {
	w := newWorld(t)
	cat, _ := w.svc.CreateCategory(w.ctx, api.CreateCategory{ID: uuid.New(), Name: "Zed"})
	names := []string{"Zed bravo", "zed Alfa", "Zed charlie", "ZED delta", "zed Echo"}
	for i, n := range names {
		w.product(n, money.IDR(1000*(i+1)), func(in *api.CreateProduct) {
			if i%2 == 0 {
				in.CategoryID = &cat.ID
			}
			in.Barcode = fmt.Sprintf("8990%d", i)
		})
	}
	var got []string
	cursor := ""
	pages := 0
	for {
		page, err := w.svc.ListProducts(w.ctx, api.ListFilter{Query: "zed", Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, it := range page.Items {
			got = append(got, it.Name)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	want := []string{"zed Alfa", "Zed bravo", "Zed charlie", "ZED delta", "zed Echo"}
	if fmt.Sprint(got) != fmt.Sprint(want) || pages != 3 {
		t.Fatalf("order/paging: %v in %d pages, want %v in 3", got, pages, want)
	}
	page, _ := w.svc.ListProducts(w.ctx, api.ListFilter{CategoryID: &cat.ID})
	if len(page.Items) != 3 {
		t.Errorf("category filter: %d", len(page.Items))
	}
	if page, _ = w.svc.ListProducts(w.ctx, api.ListFilter{Query: "89902"}); len(page.Items) != 1 || page.Items[0].Name != "Zed charlie" {
		t.Errorf("barcode search: %+v", page.Items)
	}
	// Wildcards in the search box are plain characters.
	if page, _ = w.svc.ListProducts(w.ctx, api.ListFilter{Query: "%"}); len(page.Items) != 0 {
		t.Errorf("%% matched everything: %d", len(page.Items))
	}
	_, err := w.svc.ListProducts(w.ctx, api.ListFilter{Cursor: "garbage"})
	wantCode(t, err, "bad_request")
}

func TestCategories(t *testing.T) {
	w := newWorld(t)
	b := uuid.New()
	a, err := w.svc.CreateCategory(w.ctx, api.CreateCategory{ID: uuid.New(), Name: "Z-Makanan", Sort: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.CreateCategory(w.ctx, api.CreateCategory{ID: b, Name: "Z-Minuman", Sort: 1}); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.CreateCategory(w.ctx, api.CreateCategory{ID: b, Name: "dup"})
	wantCode(t, err, "id_taken")
	_, err = w.svc.CreateCategory(w.ctx, api.CreateCategory{ID: uuid.New(), Name: " "})
	wantCode(t, err, "validation_failed")
	if w.changes(api.EntityCategory, a.ID, api.OpUpsert) != 1 {
		t.Error("category create must be logged")
	}
	up, err := w.svc.UpdateCategory(w.ctx, a.ID, api.UpdateCategory{Name: api.Some("Z-Makanan Berat"), Archived: api.Some(true)})
	if err != nil || !up.Archived || up.Name != "Z-Makanan Berat" || w.changes(api.EntityCategory, a.ID, api.OpArchive) != 1 {
		t.Fatalf("update: %+v %v", up, err)
	}
	active, _ := w.svc.ListCategories(w.ctx, false)
	all, _ := w.svc.ListCategories(w.ctx, true)
	if len(all) != len(active)+1 {
		t.Errorf("archived filter: %d vs %d", len(active), len(all))
	}
	_, err = w.svc.UpdateCategory(w.ctx, uuid.New(), api.UpdateCategory{Sort: api.Some(int32(1))})
	wantCode(t, err, "not_found")
}

func TestBusinessesAreIsolated(t *testing.T) {
	w := newWorld(t)
	p := w.product("Rahasia", 1000, func(in *api.CreateProduct) { in.SKU = "SECRET-1" })
	if _, err := w.svc.GetProduct(w.octx, p.ID); err == nil {
		t.Fatal("other business can read the product")
	} else {
		wantCode(t, err, "not_found")
	}
	_, err := w.svc.UpdateProduct(w.octx, p.ID, "", api.UpdateProduct{Name: api.Some("hack")})
	wantCode(t, err, "not_found")
	_, err = w.svc.AddVariant(w.octx, p.ID, api.CreateVariant{ID: uuid.New(), Name: "x", Price: 1})
	wantCode(t, err, "not_found")
	page, _ := w.svc.ListProducts(w.octx, api.ListFilter{Query: "Rahasia"})
	if len(page.Items) != 0 {
		t.Error("other business lists the product")
	}
	// A category of another business cannot be attached.
	oc, _ := w.svc.CreateCategory(w.octx, api.CreateCategory{ID: uuid.New(), Name: "Milik lain"})
	_, err = w.svc.UpdateProduct(w.ctx, p.ID, "", api.UpdateProduct{CategoryID: api.Some(&oc.ID)})
	wantCode(t, err, "validation_failed")
	// No business in the context is a bug, never "all businesses".
	if _, err := w.svc.ListProducts(context.Background(), api.ListFilter{}); err == nil {
		t.Error("no business accepted")
	}
}
