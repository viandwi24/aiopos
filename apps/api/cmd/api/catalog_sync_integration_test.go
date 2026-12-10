//go:build integration

package main

// The catalog reaches a device through sync: the readers main.go registers, over real Postgres.
// It lives in cmd/api because only the composition root may join a domain implementation to
// core/sync (scripts/check-boundaries.ts).

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog"
	catalogapi "pos/api/internal/core/catalog/api"
	coresync "pos/api/internal/core/sync"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/money"
	"pos/api/internal/platform/tenant"
)

type syncWorld struct {
	d             *dbtest.DB
	svc           *coresync.Service
	cat           *catalog.Service
	ctx, otherCtx context.Context
	dev, otherDev syncapi.Device
}

func newSyncWorld(t *testing.T) *syncWorld {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	w := &syncWorld{d: d}
	devs := make([]syncapi.Device, 2)
	for i := range devs {
		biz := uuid.New()
		if err := g.Seed(ctx, d.Owner, biz); err != nil {
			t.Fatal(err)
		}
		devs[i].BusinessID = biz
		devs[i].Role = syncapi.RoleCashier
		if err := d.Owner.QueryRow(ctx, `select id, outlet_id from devices where business_id = $1`, biz).Scan(&devs[i].ID, &devs[i].OutletID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Owner.Exec(ctx, `delete from change_log`); err != nil {
		t.Fatal(err)
	}
	w.dev, w.otherDev = devs[0], devs[1]
	w.ctx, w.otherCtx = tenant.WithBusiness(ctx, w.dev.BusinessID), tenant.WithBusiness(ctx, w.otherDev.BusinessID)
	w.cat = catalog.New(tenant.New(d.App))
	w.svc = coresync.New(tenant.New(d.App), nil)
	registerSyncEntities(w.svc) // the registration run() in main.go makes
	return w
}

// download is the whole bootstrap of a device, page by page.
func (w *syncWorld) download(t *testing.T, d syncapi.Device) (entities []syncapi.Change, cursor int64) {
	t.Helper()
	w.svc.SetBootstrapPageSize(7)
	token := ""
	for range 200 {
		page, err := w.svc.Bootstrap(context.Background(), d, token)
		if err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
		entities = append(entities, page.Entities...)
		cursor = page.Cursor
		if page.NextToken == "" {
			return entities, cursor
		}
		token = page.NextToken
	}
	t.Fatal("bootstrap did not end")
	return nil, 0
}

func find(cs []syncapi.Change, entity string, id uuid.UUID) *syncapi.Change {
	for i := range cs {
		if cs[i].Entity == entity && cs[i].EntityID == id {
			return &cs[i]
		}
	}
	return nil
}

// strict decodes data into the contract type and fails on a field the contract does not have.
func strict(t *testing.T, raw json.RawMessage, into any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		t.Fatalf("data does not fit the contract: %v\n%s", err, raw)
	}
}

func TestCatalogReachesTheDeviceByBootstrapAndPull(t *testing.T) {
	w := newSyncWorld(t)
	cat, err := w.cat.CreateCategory(w.ctx, catalogapi.CreateCategory{ID: uuid.New(), Name: "Minuman", Sort: 2})
	if err != nil {
		t.Fatal(err)
	}
	cost := money.IDR(5000)
	p, err := w.cat.CreateProduct(w.ctx, catalogapi.CreateProduct{
		ID: uuid.New(), Name: "Es Kopi Susu", Price: 18000, Cost: &cost, CategoryID: &cat.ID, Barcode: "8999",
	})
	if err != nil {
		t.Fatal(err)
	}
	// A product of another business is never visible, in the snapshot or in a pull.
	op, err := w.cat.CreateProduct(w.otherCtx, catalogapi.CreateProduct{ID: uuid.New(), Name: "Rahasia Tetangga", Price: 1})
	if err != nil {
		t.Fatal(err)
	}

	// First download: the category before the product, both with the data the contract describes.
	snap, _ := w.download(t, w.dev)
	ci, pi := -1, -1
	for i, c := range snap {
		if c.Op != "upsert" || c.Seq != 0 || len(c.Data) == 0 {
			t.Fatalf("snapshot entity = %+v", c)
		}
		if c.EntityID == cat.ID {
			ci = i
		}
		if c.EntityID == p.ID {
			pi = i
		}
	}
	if ci < 0 || pi < 0 || ci > pi {
		t.Fatalf("category at %d, product at %d: want both, category first", ci, pi)
	}
	if find(snap, "product", op.ID) != nil {
		t.Fatal("a product of another business is in the snapshot")
	}
	var gp gen.Product
	strict(t, snap[pi].Data, &gp)
	if gp.Name != "Es Kopi Susu" || gp.CategoryId == nil || *gp.CategoryId != cat.ID || len(gp.Variants) != 1 {
		t.Fatalf("product = %+v", gp)
	}
	v := gp.Variants[0]
	if v.Price != 18000 || v.Barcode == nil || *v.Barcode != "8999" || !v.IsDefault {
		t.Fatalf("variant = %+v", v)
	}
	if v.Cost != nil || bytes.Contains(snap[pi].Data, []byte("cost")) {
		t.Fatalf("the cost price reached the device: %s", snap[pi].Data)
	}
	var gc gen.Category
	strict(t, snap[ci].Data, &gc)
	if gc.Name != "Minuman" || gc.Sort != 2 {
		t.Fatalf("category = %+v", gc)
	}

	// A pull carries the current state of what changed, and nothing of the other business.
	page, err := w.svc.Pull(context.Background(), w.dev, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	if find(page.Changes, "product", op.ID) != nil {
		t.Fatal("a change of another business is in the pull")
	}
	pc := find(page.Changes, "product", p.ID)
	if pc == nil || pc.Op != "upsert" || len(pc.Data) == 0 {
		t.Fatalf("pull change = %+v", pc)
	}

	// Archived: the device is told to drop it, with no data, and a new device never gets it.
	if _, err := w.cat.UpdateProduct(w.ctx, p.ID, "", catalogapi.UpdateProduct{Archived: catalogapi.Some(true)}); err != nil {
		t.Fatal(err)
	}
	page, err = w.svc.Pull(context.Background(), w.dev, page.Cursor, 500)
	if err != nil || len(page.Changes) != 1 {
		t.Fatalf("pull after archive: %+v %v", page, err)
	}
	if c := page.Changes[0]; c.EntityID != p.ID || c.Op != "archive" || len(c.Data) != 0 {
		t.Fatalf("archive change = %+v", c)
	}
	snap, _ = w.download(t, w.dev)
	if find(snap, "product", p.ID) != nil {
		t.Fatal("an archived product is in the snapshot")
	}
	if find(snap, "category", cat.ID) == nil {
		t.Fatal("the live category is missing from the snapshot")
	}
}
