//go:build integration

package main

// PAR-06 follow-ups over real Postgres: the unit columns of the product import and export (a file creates and edits
// units, an export read back changes nothing, a blank cell changes nothing) and the price of an extra unit per outlet
// (the device of the outlet gets its price, the server's price check accepts it).

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	catalog "pos/api/internal/core/catalog"
	catalogapi "pos/api/internal/core/catalog/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/units"
	"pos/api/internal/modules/units/api"
	"pos/api/internal/platform/tenant"
)

func (r *unitsRig) catalogSvc(withHook bool) *catalog.Service {
	s := catalog.New(tenant.New(r.d.App))
	if withHook {
		s = s.WithUnits(units.NewImportHook(r.found.Modules))
	}
	return s
}

func (r *unitsRig) variantBySKU(t *testing.T, sku string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := r.d.Owner.QueryRow(context.Background(), `select id from product_variants where business_id = $1 and sku = $2`, r.a.biz, sku).Scan(&id); err != nil {
		t.Fatalf("variant %s: %v", sku, err)
	}
	return id
}

func (r *unitsRig) importCSV(t *testing.T, svc *catalog.Service, csv string, mode string) catalogapi.ImportResult {
	t.Helper()
	res, err := svc.ImportProducts(tenant.WithBusiness(context.Background(), r.a.biz), catalogapi.ImportRequest{
		FileName: "produk.csv", Data: []byte(csv), OnExisting: mode,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (r *unitsRig) unitsOf(t *testing.T, variant uuid.UUID) api.VariantUnits {
	t.Helper()
	v, err := r.usvc.Get(context.Background(), r.a.biz, variant)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

const unitsFile = `nama,varian,harga jual,sku,satuan dasar,satuan 1,faktor 1,harga satuan 1,satuan 2,faktor 2,harga satuan 2
Mie Goreng,,3500,MIE-G,pcs,Dus,40,135000,Pak,"5,5",18000
Beras Premium,,14000,BRS-P,kg,Karung,25,340000,,,
Kerupuk,,2000,KRP-1,,,,,,,
`

func TestUnitsImportCreatesUnitsAndAnExportReadBackChangesNothing(t *testing.T) {
	r := newUnitsRig(t)
	svc := r.catalogSvc(true)

	res := r.importCSV(t, svc, unitsFile, "")
	if res.Created != 3 || len(res.Errors) != 0 {
		t.Fatalf("import: %+v", res)
	}
	mie := r.unitsOf(t, r.variantBySKU(t, "MIE-G"))
	if !mie.Configured || mie.BaseUnit != "pcs" || len(mie.Units) != 2 || mie.Units[0].Name != "Dus" || mie.Units[0].FactorMilli != 40000 ||
		mie.Units[0].Price != 135000 || mie.Units[1].FactorMilli != 5500 {
		t.Fatalf("mie units: %+v", mie)
	}
	if beras := r.unitsOf(t, r.variantBySKU(t, "BRS-P")); !beras.Configured || beras.Units[0].Name != "Karung" {
		t.Fatalf("beras units: %+v", beras)
	}
	if kr := r.unitsOf(t, r.variantBySKU(t, "KRP-1")); kr.Configured {
		t.Fatalf("a row with no unit cell got units: %+v", kr)
	}

	// Tiers, a barcode and an outlet price the file knows nothing about must survive an edit through the file.
	mieID := r.variantBySKU(t, "MIE-G")
	in := api.Input{BaseUnit: "pcs", BaseTiers: []api.Tier{{MinQtyMilli: 12000, Price: 3300}}, Units: []api.Unit{
		{ID: mie.Units[0].ID, Name: "Dus", FactorMilli: 40000, Price: 135000, Tiers: []api.Tier{{MinQtyMilli: 3000, Price: 130000}},
			OutletPrices: []api.OutletPrice{{OutletID: r.a.outlet, Price: 132000}}},
		{ID: mie.Units[1].ID, Name: "Pak", FactorMilli: 5500, Price: 18000},
	}}
	if _, err := r.usvc.Put(context.Background(), r.a.biz, mieID, in, api.Actor{}); err != nil {
		t.Fatal(err)
	}

	// Export, then import the same file: nothing changes (rows are skipped, no unit write).
	before := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'variant_units'`)
	data, _, _, err := svc.ExportProducts(tenant.WithBusiness(context.Background(), r.a.biz), catalogapi.ExportRequest{Format: "csv"})
	if err != nil {
		t.Fatal(err)
	}
	exported := string(data)
	if !strings.Contains(exported, "satuan dasar") || !strings.Contains(exported, "Dus") || !strings.Contains(exported, "harga satuan 3") {
		t.Fatalf("export lacks the unit columns:\n%s", exported)
	}
	again := r.importCSV(t, svc, exported, catalogapi.ImportExistingUpdateAll)
	if again.Updated != 0 || again.Created != 0 || len(again.Errors) != 0 {
		t.Fatalf("round trip changed something: %+v", again)
	}
	if after := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'variant_units'`); after != before {
		t.Fatalf("round trip wrote %d unit changes", after-before)
	}

	// An edit: the dus price and a new unit; tiers, base tiers and the outlet price stay; a blank row changes nothing.
	edit := `nama,varian,harga jual,sku,satuan dasar,satuan 1,faktor 1,harga satuan 1,satuan 2,faktor 2,harga satuan 2,satuan 3,faktor 3,harga satuan 3
Mie Goreng,,3500,MIE-G,,dus,40,140000,,,,Renceng,10,34000
Beras Premium,,14000,BRS-P,,,,,,,,,,
`
	res = r.importCSV(t, svc, edit, catalogapi.ImportExistingUpdateAll)
	if res.Updated != 1 || res.Skipped != 1 || len(res.Errors) != 0 {
		t.Fatalf("edit import: %+v", res)
	}
	got := r.unitsOf(t, mieID)
	if len(got.Units) != 3 || got.Units[0].Price != 140000 || got.Units[0].ID != mie.Units[0].ID || len(got.Units[0].Tiers) != 1 ||
		len(got.BaseTiers) != 1 || len(got.Units[0].OutletPrices) != 1 || got.Units[2].Name != "Renceng" || got.Units[2].FactorMilli != 10000 {
		t.Fatalf("after the edit: %+v", got)
	}
	if b := r.unitsOf(t, r.variantBySKU(t, "BRS-P")); len(b.Units) != 1 || b.Units[0].Price != 340000 {
		t.Fatalf("a blank row changed beras: %+v", b)
	}
}

func TestUnitsImportRefusesIncompleteOrWrongUnitCells(t *testing.T) {
	r := newUnitsRig(t)
	svc := r.catalogSvc(true)
	file := `nama,harga jual,sku,satuan dasar,satuan 1,faktor 1,harga satuan 1
A,1000,UA,pcs,Dus,,5000
B,1000,UB,pcs,Dus,12,
C,1000,UC,pcs,pcs,12,5000
D,1000,UD,,Dus,12,5000
E,1000,UE,pcs,Dus,0,5000
`
	res := r.importCSV(t, svc, file, "")
	if res.Created != 0 || len(res.Errors) != 5 {
		t.Fatalf("errors: %+v", res)
	}
	cols := map[int]string{}
	for _, e := range res.Errors {
		cols[e.Row] = e.Column
	}
	if cols[2] != "faktor 1" || cols[3] != "harga satuan 1" || cols[4] != "satuan 1" || cols[5] != "satuan dasar" || cols[6] != "faktor 1" {
		t.Fatalf("columns of the errors: %v", cols)
	}
	if n := r.count(t, r.a.biz, `select count(*) from units_variants`); n != 0 {
		t.Fatalf("%d unit setups written by a refused file", n)
	}
}

func TestUnitsColumnsAreIgnoredWithoutTheModuleHook(t *testing.T) {
	r := newUnitsRig(t)
	svc := r.catalogSvc(false)
	res := r.importCSV(t, svc, unitsFile, "")
	if res.Created != 3 || len(res.Errors) != 0 {
		t.Fatalf("import: %+v", res)
	}
	if n := r.count(t, r.a.biz, `select count(*) from units_variants`); n != 0 {
		t.Fatalf("units written without the module: %d", n)
	}
	data, _, _, err := svc.ExportProducts(tenant.WithBusiness(context.Background(), r.a.biz), catalogapi.ExportRequest{Format: "csv"})
	if err != nil || strings.Contains(string(data), "satuan dasar") {
		t.Fatalf("export of a business without units: %v\n%s", err, data)
	}
}

func TestUnitsOutletPriceReachesOnlyThatOutletAndTheCheckAcceptsIt(t *testing.T) {
	r := newUnitsRig(t)
	ctx := context.Background()
	dus := uuid.New()
	in := dusSetup(dus)
	in.Units[0].Tiers = nil
	in.Units[0].OutletPrices = []api.OutletPrice{{OutletID: r.a.outlet, Price: 14500}}
	v, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, in, api.Actor{})
	if err != nil || len(v.Units[0].OutletPrices) != 1 || v.Units[0].OutletPrices[0].Price != 14500 {
		t.Fatalf("saved: %+v, %v", v, err)
	}
	priceFor := func(dev syncapi.Device) string {
		var items []syncapi.Item
		err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			items, err = units.VariantReader().Snapshot(ctx, tx, dev, uuid.Nil, 50)
			return err
		})
		if err != nil || len(items) != 1 {
			t.Fatalf("snapshot: %v %v", items, err)
		}
		return string(items[0].Data)
	}
	if got := priceFor(r.a.dev()); !strings.Contains(got, `"price":14500`) {
		t.Fatalf("the outlet's device: %s", got)
	}
	other := r.a.dev()
	other.OutletID = uuid.New()
	if got := priceFor(other); !strings.Contains(got, `"price":15000`) || strings.Contains(got, "14500") {
		t.Fatalf("another outlet's device: %s", got)
	}

	// A put that leaves outlet_prices out keeps them; a list replaces them; an unknown outlet is refused.
	keep := dusSetup(dus)
	keep.Units[0].Tiers = nil
	if v, err = r.usvc.Put(ctx, r.a.biz, r.a.coffee, keep, api.Actor{}); err != nil || len(v.Units[0].OutletPrices) != 1 {
		t.Fatalf("a put without outlet prices: %+v, %v", v, err)
	}
	bad := dusSetup(dus)
	bad.Units[0].OutletPrices = []api.OutletPrice{{OutletID: uuid.New(), Price: 1}}
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, bad, api.Actor{}); !unitsCode(err, "units_invalid") {
		t.Fatalf("unknown outlet: %v", err)
	}
	clear := dusSetup(dus)
	clear.Units[0].Tiers = nil
	clear.Units[0].OutletPrices = []api.OutletPrice{}
	if v, err = r.usvc.Put(ctx, r.a.biz, r.a.coffee, clear, api.Actor{}); err != nil || len(v.Units[0].OutletPrices) != 0 {
		t.Fatalf("clearing: %+v, %v", v, err)
	}

	// The unit costs Rp20.000 but this outlet sells it at Rp15.000, the price the test sale carries: without the outlet
	// price the server would flag the line as price_unverified.
	outlet := dusSetup(dus)
	outlet.Units[0].Price = 20000
	outlet.Units[0].Tiers = nil
	outlet.Units[0].OutletPrices = []api.OutletPrice{{OutletID: r.a.outlet, Price: 15000}}
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, outlet, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	line := s.lines[0]["id"].(uuid.UUID)
	want(t, r.lines(t, s.id(), unitLine(line, &dus, "Dus", 12000)), syncapi.Applied, "")
}
