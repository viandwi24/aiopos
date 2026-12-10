//go:build integration

package main

// PAR-23: promos in and out of .csv/.xlsx files.

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"

	"pos/api/internal/modules/loyalty/api"
)

func TestLoyaltyPromoFileImportExport(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	by := api.Actor{}
	var product string
	if err := r.d.Owner.QueryRow(ctx, `select name from products where id = $1`, r.productOf(t, r.a.coffee)).Scan(&product); err != nil {
		t.Fatal(err)
	}
	imp := func(data string, dry bool) api.PromosImportResult {
		t.Helper()
		res, err := r.svc.ImportPromos(ctx, r.a.biz, api.PromosImportRequest{FileName: "promo.csv", Data: []byte(data), DryRun: dry}, by)
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		return res
	}
	promos := func() int { return r.count(t, r.a.biz, `select count(*) from loyalty_promos`) }
	head := "nama,aktif,mulai,selesai,hari,jam mulai,jam selesai,minimum belanja,khusus member,cakupan,produk,kategori,jenis hadiah,nilai\n"
	file := head +
		"Siang hemat,ya,2026-01-01,31/01/2026,sen-jum,11:00,14:00,\"30.000\",tidak,pesanan,,,persen,\"7,5\"\n" +
		"Kopi diskon,ya,,,semua,,,0,ya,produk," + product + ",,nominal,\"2.500\"\n"

	// A dry run reports and writes nothing.
	if res := imp(file, true); res.Created != 2 || res.Updated != 0 || len(res.Errors) != 0 || res.Committed || promos() != 0 {
		t.Fatalf("dry run: %+v promos %d", res, promos())
	}
	res := imp(file, false)
	if res.Created != 2 || !res.Committed || promos() != 2 {
		t.Fatalf("import: %+v promos %d", res, promos())
	}
	// The stored values: 7,5% is 750 basis points, the days Monday to Friday, 11:00 to 14:00.
	var kind string
	var value int64
	var mask, start, end int
	if err := r.d.Owner.QueryRow(ctx, `select reward_kind, reward_value, days_mask, start_minute, end_minute from loyalty_promos where name = 'Siang hemat'`).Scan(&kind, &value, &mask, &start, &end); err != nil {
		t.Fatal(err)
	}
	if kind != "percent" || value != 750 || mask != 31 || start != 660 || end != 840 {
		t.Fatalf("stored %s %d %d %d-%d", kind, value, mask, start, end)
	}
	// The same file again changes nothing; a change to one row updates only that promo (names match without case).
	if again := imp(file, false); again.Created != 0 || again.Updated != 0 || again.Unchanged != 2 {
		t.Fatalf("again: %+v", again)
	}
	changed := strings.Replace(file, "Siang hemat,ya", "siang HEMAT,tidak", 1)
	if res := imp(changed, false); res.Updated != 1 || res.Unchanged != 1 || res.Created != 0 || promos() != 2 {
		t.Fatalf("update: %+v", res)
	}
	if n := r.count(t, r.a.biz, `select count(*) from loyalty_promos where name = 'siang HEMAT' and not active`); n != 1 {
		t.Fatalf("renamed and switched off: %d", n)
	}

	// Export, then import it back: nothing changes. The xlsx export reads as a sheet.
	ex, err := r.svc.ExportPromos(ctx, r.a.biz)
	if err != nil || len(ex.Rows) != 2 || len(ex.Headers) != len(api.PromosTemplateHeaders) {
		t.Fatalf("export %+v %v", ex, err)
	}
	var csv bytes.Buffer
	csv.WriteString(strings.Join(ex.Headers, ",") + "\n")
	for _, row := range ex.Rows {
		var cells []string
		for _, c := range row {
			cell := ""
			switch v := c.(type) {
			case string:
				cell = `"` + v + `"`
			case int64:
				cell = strconv.FormatInt(v, 10)
			}
			cells = append(cells, cell)
		}
		csv.WriteString(strings.Join(cells, ",") + "\n")
	}
	if round := imp(csv.String(), false); round.Created != 0 || round.Updated != 0 || round.Unchanged != 2 || len(round.Errors) != 0 {
		t.Fatalf("round trip: %+v\n%s", round, csv.String())
	}

	// One wrong row writes nothing, with the spreadsheet row and the column named.
	bad := head +
		"Baik,ya,,,semua,,,0,tidak,pesanan,,,persen,10\n" +
		"Salah,ya,31-31-2026,,hari-aneh,25:00,,x,tidak,pesanan,Tidak ada,,persen,150\n" +
		"Baik,ya,,,semua,,,0,tidak,pesanan,,,nominal,\n"
	before := promos()
	res = imp(bad, false)
	if res.Committed || len(res.Errors) < 6 || promos() != before {
		t.Fatalf("bad file: %+v promos %d", res, promos())
	}
	cols := map[string]bool{}
	for _, e := range res.Errors {
		cols[e.Column] = true
		if e.Row < 2 {
			t.Fatalf("row %d", e.Row)
		}
	}
	for _, c := range []string{"mulai", "hari", "jam mulai", "minimum belanja", "produk", "nama"} {
		if !cols[c] {
			t.Fatalf("no error for column %q: %+v", c, res.Errors)
		}
	}
	// No default: a row without kind and value is refused, not filled in.
	if res := imp(head+"Kosong,ya,,,,,,,,,,,,\n", false); len(res.Errors) != 2 || promos() != before {
		t.Fatalf("no reward: %+v", res)
	}
	// The other business sees none of these promos.
	if n := r.count(t, r.b.biz, `select count(*) from loyalty_promos where business_id = $1`, r.b.biz); n != 0 {
		t.Fatalf("business B has %d promos", n)
	}
}
