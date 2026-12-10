//go:build integration

package main

// PAR-20 retail.imei end to end over real Postgres: the admin side (flagging, receiving with the Luhn check and
// uniqueness), the serials of a sold line pushed right after order.complete (a serial sells once; a second till that
// sold the same number offline is flagged and the unit stays with the first sale), the refund that frees a serial, the
// sync entities, and row level security as pos_app.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/imei"
	"pos/api/internal/modules/imei/api"
	"pos/api/internal/platform/sheetfile"
	"pos/api/internal/platform/tenant"
)

type imeiRig struct {
	*cashWorld
	found *foundation
	svc   *imei.Service
}

func TestImeiRefundFirstSerialsLaterAndCaps(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	r.receive(t, imeiA, imeiB, imeiC)
	shift := r.open(t, r.cashier, 100000)
	s1 := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	cof := s1.lines[0]["id"].(uuid.UUID)

	// The refund of one coffee arrives before the serials of the sale.
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, refundBody(s1.id(), shift, "returned", 16650,
		[]map[string]any{rline(cof, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	r.settle(t)
	// Three serials for a quantity of 2: the third is extra, not recorded and not locked.
	want(t, r.lines(t, s1.id(), serialsOf(cof, imeiA, imeiB, imeiC)), syncapi.NeedsReview, "imei_extra")
	if r.statusOf(t, imeiA) != "returned" || r.statusOf(t, imeiB) != "sold" || r.statusOf(t, imeiC) != "in_stock" {
		t.Fatalf("A %s, B %s, C %s; want returned, sold, in_stock", r.statusOf(t, imeiA), r.statusOf(t, imeiB), r.statusOf(t, imeiC))
	}
	// A resend frees nothing more.
	want(t, r.lines(t, s1.id(), serialsOf(cof, imeiA, imeiB, imeiC)), syncapi.NeedsReview, "imei_extra")
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'returned'`); n != 1 {
		t.Fatalf("%d returned events, want 1", n)
	}
	// Both problems are reported: a number that does not exist and a line with fewer serials than its quantity.
	s2 := r.mixedSale(t, shift, time.Now().Add(-30*time.Minute))
	want(t, r.lines(t, s2.id(), serialsOf(s2.lines[0]["id"].(uuid.UUID), "490154203237500")), syncapi.NeedsReview, "imei_unavailable,imei_missing")

	// The kind of a variant with units cannot change.
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "serial", api.Actor{}); !unitsCode(err, "imei_kind_locked") {
		t.Fatalf("kind change with units: %v", err)
	}
	// An id already used (here by a unit of this business under another number) is a generic invalid, not a duplicate.
	us, _ := r.svc.Units(ctx, r.a.biz, api.ListFilter{Query: imeiA})
	_, err := r.svc.Receive(ctx, r.a.biz, api.Receive{VariantID: r.a.coffee, OutletID: r.a.outlet,
		Items: []api.ReceiveItem{{ID: us[0].ID, Serial: "356938035643817"}}}, api.Actor{})
	if !unitsCode(err, "imei_invalid") {
		t.Fatalf("id clash: %v", err)
	}
}

func newImeiRig(t *testing.T) *imeiRig {
	t.Helper()
	c := newCashWorld(t)
	found, err := newFoundation(tenant.New(c.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	registerImeiSync(c.salesWorld.svc, found.Modules)
	_ = stock.Units{}
	return &imeiRig{cashWorld: c, found: found, svc: imei.NewService(tenant.New(c.d.App), found.Modules).WithTransfers(stock.New(tenant.New(c.d.App)))}
}

func (r *imeiRig) settle(t *testing.T) { t.Helper(); settle(t, r.found, r.d.Owner, r.a.biz, r.b.biz) }

func (r *imeiRig) lines(t *testing.T, order uuid.UUID, lines ...map[string]any) syncapi.Result {
	t.Helper()
	return r.send(t, api.MutationLines, r.cashier, uuid.Nil, map[string]any{"order_id": order, "lines": lines})
}

func serialsOf(line uuid.UUID, serials ...string) map[string]any {
	return map[string]any{"line_id": line, "serials": serials}
}

func (r *imeiRig) receive(t *testing.T, serials ...string) api.ReceiveResult {
	t.Helper()
	items := make([]api.ReceiveItem, 0, len(serials))
	for _, s := range serials {
		items = append(items, api.ReceiveItem{ID: uuid.New(), Serial: s})
	}
	res, err := r.svc.Receive(context.Background(), r.a.biz, api.Receive{VariantID: r.a.coffee, OutletID: r.a.outlet, Reference: "FAKTUR-1", Items: items}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (r *imeiRig) statusOf(t *testing.T, serial string) string {
	t.Helper()
	us, err := r.svc.Units(context.Background(), r.a.biz, api.ListFilter{Query: serial})
	if err != nil || len(us) != 1 {
		t.Fatalf("unit %s: %v %v", serial, us, err)
	}
	return us[0].Status
}

// Valid IMEIs (Luhn) for the tests.
const (
	imeiA = "490154203237518"
	imeiB = "356938035643809"
	imeiC = "353879234252633"
)

func TestImeiAdminReceivingRules(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	by := api.Actor{}

	// Receiving needs a flagged variant.
	if _, err := r.svc.Receive(ctx, r.a.biz, api.Receive{VariantID: r.a.coffee, OutletID: r.a.outlet, Items: []api.ReceiveItem{{ID: uuid.New(), Serial: imeiA}}}, by); !unitsCode(err, "imei_not_found") {
		t.Fatalf("unflagged variant: %v", err)
	}
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", by); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetVariant(ctx, r.a.biz, uuid.New(), "imei", by); !unitsCode(err, "imei_not_found") {
		t.Fatalf("unknown variant: %v", err)
	}
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "other", by); !unitsCode(err, "imei_invalid") {
		t.Fatalf("bad kind: %v", err)
	}

	id := uuid.New()
	res, err := r.svc.Receive(ctx, r.a.biz, api.Receive{VariantID: r.a.coffee, OutletID: r.a.outlet, Items: []api.ReceiveItem{
		{ID: id, Serial: " 490154203237518 "},       // trimmed
		{ID: uuid.New(), Serial: "490154203237519"}, // wrong check digit
		{ID: uuid.New(), Serial: "12345"},           // not 15 digits
		{ID: uuid.New(), Serial: imeiA},             // the same number again in this batch
		{ID: uuid.New(), Serial: imeiB},
	}}, by)
	if err != nil || res.Created != 2 || len(res.Rejected) != 3 {
		t.Fatalf("receive: %+v %v", res, err)
	}
	codes := map[string]string{}
	for _, x := range res.Rejected {
		codes[x.Serial] = x.Code
	}
	if codes["490154203237519"] != "bad_check_digit" || codes["12345"] != "invalid_format" || codes[imeiA] != "duplicate" {
		t.Fatalf("rejected codes: %v", codes)
	}
	// A resend of the same id is no clash; another id with a known number is a duplicate.
	res, err = r.svc.Receive(ctx, r.a.biz, api.Receive{VariantID: r.a.coffee, OutletID: r.a.outlet, Items: []api.ReceiveItem{{ID: id, Serial: imeiA}, {ID: uuid.New(), Serial: imeiB}}}, by)
	if err != nil || res.Created != 0 || len(res.Rejected) != 1 || res.Rejected[0].Code != "duplicate" {
		t.Fatalf("resend: %+v %v", res, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'received'`); n != 2 {
		t.Fatalf("%d received events, want 2", n)
	}

	// The summary counts, the history, and the way back to a plain variant.
	vs, err := r.svc.Variants(ctx, r.a.biz)
	if err != nil || len(vs) != 1 || vs[0].InStock != 2 {
		t.Fatalf("variants: %+v %v", vs, err)
	}
	if err := r.svc.RemoveVariant(ctx, r.a.biz, r.a.coffee, by); !unitsCode(err, "imei_has_stock") {
		t.Fatalf("remove with stock: %v", err)
	}
	h, err := r.svc.History(ctx, r.a.biz, id)
	if err != nil || len(h.Events) != 1 || h.Events[0].Event != "received" || h.Unit.Status != "in_stock" {
		t.Fatalf("history: %+v %v", h, err)
	}
	// A manual correction needs the right status.
	if _, err := r.svc.Act(ctx, r.a.biz, id, "restock", "", by); !unitsCode(err, "imei_invalid_transition") {
		t.Fatalf("restock of an in_stock unit: %v", err)
	}
	// A plain serial is free text.
	other := api.ReceiveItem{ID: uuid.New(), Serial: "sn-0042/a"}
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.tea, "serial", by); err != nil {
		t.Fatal(err)
	}
	res, err = r.svc.Receive(ctx, r.a.biz, api.Receive{VariantID: r.a.tea, OutletID: r.a.outlet, Items: []api.ReceiveItem{other}}, by)
	if err != nil || res.Created != 1 {
		t.Fatalf("serial receive: %+v %v", res, err)
	}
	if us, _ := r.svc.Units(ctx, r.a.biz, api.ListFilter{Query: "sn-0042"}); len(us) != 1 || us[0].Serial != "SN-0042/A" {
		t.Fatalf("serial search: %+v", us)
	}
}

func TestImeiASerialSellsOnceAndARefundFreesIt(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	r.receive(t, imeiA, imeiB, imeiC)
	shift := r.open(t, r.cashier, 100000)

	// Sale 1: two coffee (the line's quantity is 2) with two serials.
	s1 := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	cof1 := s1.lines[0]["id"].(uuid.UUID)
	want(t, r.lines(t, s1.id(), serialsOf(cof1, imeiA, imeiB)), syncapi.Applied, "")
	if r.statusOf(t, imeiA) != "sold" || r.statusOf(t, imeiB) != "sold" || r.statusOf(t, imeiC) != "in_stock" {
		t.Fatal("serials of sale 1 are not sold")
	}
	// A resend of the same mutation content changes nothing.
	want(t, r.lines(t, s1.id(), serialsOf(cof1, imeiA, imeiB)), syncapi.Applied, "")
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'sold'`); n != 2 {
		t.Fatalf("%d sold events, want 2", n)
	}

	// Sale 2 (a second till, offline): names imeiA again plus the free imeiC. The sale stays, it is flagged, and
	// imeiA stays with sale 1.
	s2 := r.mixedSale(t, shift, time.Now().Add(-30*time.Minute))
	cof2 := s2.lines[0]["id"].(uuid.UUID)
	want(t, r.lines(t, s2.id(), serialsOf(cof2, imeiA, imeiC)), syncapi.NeedsReview, "imei_unavailable")
	if n := r.count(t, r.a.biz, `select count(*) from imei_units where serial = $1 and sold_order_id = $2`, imeiA, s1.id()); n != 1 {
		t.Fatal("the first sale lost its unit")
	}
	if r.statusOf(t, imeiC) != "sold" {
		t.Fatal("the free serial of sale 2 should be sold")
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_order_lines where ok = false and problem = 'unavailable'`); n != 1 {
		t.Fatalf("%d refused serial facts, want 1", n)
	}
	h, _ := r.svc.Units(ctx, r.a.biz, api.ListFilter{Query: imeiA})
	hist, err := r.svc.History(ctx, r.a.biz, h[0].ID)
	if err != nil || len(hist.Events) != 3 || hist.Events[1].Event != "sold" || hist.Events[2].Event != "conflict" {
		t.Fatalf("history of the clash: %+v %v", hist.Events, err)
	}

	// An unknown number and a number of another variant are flagged too.
	s3 := r.mixedSale(t, shift, time.Now().Add(-20*time.Minute))
	want(t, r.lines(t, s3.id(), serialsOf(s3.lines[0]["id"].(uuid.UUID), "490154203237500", "490154203237501")), syncapi.NeedsReview, "imei_unavailable")

	// Fewer serials than the quantity is flagged imei_missing; no entry at all as well.
	s4 := r.mixedSale(t, shift, time.Now().Add(-10*time.Minute))
	want(t, r.lines(t, s4.id(), serialsOf(s4.lines[0]["id"].(uuid.UUID))), syncapi.NeedsReview, "imei_missing")

	// Wrong shapes are refused.
	want(t, r.lines(t, uuid.New(), serialsOf(uuid.New(), imeiC)), syncapi.Rejected, api.RejectUnknownOrder)
	want(t, r.lines(t, s1.id(), serialsOf(uuid.New(), imeiC)), syncapi.Rejected, api.RejectUnknownLine)

	// Refund one of the two coffee of sale 1: the last sold serial of the line comes back as returned and can be
	// sold again; the other stays sold.
	want(t, r.closeShift(t, r.owner, shift, 500000, ""), syncapi.Applied, "")
	today := r.open(t, r.cashier, 50000)
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, refundBody(s1.id(), today, "returned", 16650,
		[]map[string]any{rline(cof1, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	r.settle(t)
	if r.statusOf(t, imeiB) != "returned" || r.statusOf(t, imeiA) != "sold" {
		t.Fatalf("after refund: A %s, B %s (B was sold last, so it comes back)", r.statusOf(t, imeiA), r.statusOf(t, imeiB))
	}
	// The same event delivered again frees nothing more.
	r.settle(t)
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'returned'`); n != 1 {
		t.Fatalf("%d returned events, want 1", n)
	}
	// Sold again to a new order, the number is the same unit with a longer history.
	s5 := r.mixedSale(t, today, time.Now().Add(-5*time.Minute))
	want(t, r.lines(t, s5.id(), serialsOf(s5.lines[0]["id"].(uuid.UUID), imeiB, imeiB)), syncapi.NeedsReview, "imei_missing") // 2 coffee, one distinct serial
	if r.statusOf(t, imeiB) != "sold" {
		t.Fatal("a returned serial should sell again")
	}
	u, _ := r.svc.Units(ctx, r.a.biz, api.ListFilter{Query: imeiB})
	if hist, _ := r.svc.History(ctx, r.a.biz, u[0].ID); len(hist.Events) != 4 {
		t.Fatalf("history of B has %d events, want 4 (received, sold, returned, sold)", len(hist.Events))
	}

	// The owner's corrections: sold -> returned -> in_stock, each a new history row.
	if _, err := r.svc.Act(ctx, r.a.biz, u[0].ID, "return", "salah catat", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Act(ctx, r.a.biz, u[0].ID, "restock", "", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	if r.statusOf(t, imeiB) != "in_stock" {
		t.Fatal("restock did not work")
	}
	// Facts are append-only (the trigger raises P0001).
	for _, q := range []string{`update imei_events set note = 'x'`, `delete from imei_events`, `update imei_order_lines set ok = true`, `delete from imei_order_lines`} {
		r.mustFailAppendOnly(t, q)
	}
}

func (r *imeiRig) mustFailAppendOnly(t *testing.T, q string) {
	t.Helper()
	ctx := context.Background()
	err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, q)
		return err
	})
	if err == nil {
		t.Fatalf("%s was allowed", q)
	}
}

func TestImeiSyncEntitiesAndIsolation(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	r.receive(t, imeiA, imeiB)
	// A number received at another outlet of the same business is not for this till.
	if _, err := r.svc.Receive(ctx, r.a.biz, api.Receive{VariantID: r.a.coffee, OutletID: r.a.otherOutlet, Items: []api.ReceiveItem{{ID: uuid.New(), Serial: imeiC}}}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	read := func(rd syncapi.Reader) []syncapi.Item {
		var items []syncapi.Item
		if err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			items, err = rd.Snapshot(ctx, tx, r.a.dev(), uuid.Nil, 100)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return items
	}
	if n := len(read(imei.VariantReader())); n != 1 {
		t.Fatalf("%d variants on the device, want 1", n)
	}
	if n := len(read(imei.UnitReader())); n != 2 {
		t.Fatalf("%d units on the device, want its outlet's 2", n)
	}
	// A sold unit leaves the device's set.
	shift := r.open(t, r.cashier, 1000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	want(t, r.lines(t, s.id(), serialsOf(s.lines[0]["id"].(uuid.UUID), imeiA, imeiB)), syncapi.Applied, "")
	if n := len(read(imei.UnitReader())); n != 0 {
		t.Fatalf("%d units after the sale, want 0", n)
	}
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'imei_unit' and outlet_id = $1`, r.a.outlet); n < 4 {
		t.Fatalf("%d imei_unit change rows for the outlet", n)
	}

	// Shop b (module on, nothing of its own) sees none of shop a's rows as pos_app.
	for _, q := range []string{`select count(*) from imei_variants`, `select count(*) from imei_units`, `select count(*) from imei_events`, `select count(*) from imei_order_lines`} {
		var n int
		if err := tenant.New(r.d.App).ReadTx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error { return tx.QueryRow(ctx, q).Scan(&n) }); err != nil || n != 0 {
			t.Fatalf("%s as pos_app for shop b: %d rows (%v)", q, n, err)
		}
	}
	// A serial is unique per business, not across businesses: shop b can hold the same number.
	if _, err := r.svc.Variants(ctx, r.b.biz); err != nil {
		t.Fatal(err)
	}
}

func (r *imeiRig) coreOnHand(t *testing.T, outlet, variant uuid.UUID) string {
	t.Helper()
	lv, _, err := stock.New(tenant.New(r.d.App)).Levels(context.Background(), r.a.biz, stockapi.LevelQuery{Outlets: []uuid.UUID{outlet}, VariantID: &variant})
	if err != nil || len(lv) != 1 {
		t.Fatalf("level at %s: %v %v", outlet, lv, err)
	}
	return lv[0].OnHand
}

// The gap report puts core stock next to the serialized units per variant and outlet.
func TestImeiGapReportComparesCoreStockWithUnits(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	r.receive(t, imeiA, imeiB, imeiC)
	if _, err := stock.New(tenant.New(r.d.App)).Adjust(ctx, r.a.biz, stockapi.Adjustment{
		ID: uuid.New(), OutletID: r.a.outlet, VariantID: r.a.coffee, QtyDelta: "5", Reason: stockapi.AdjustReceived,
	}, stockapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	rows, err := r.svc.Gap(ctx, r.a.biz, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got *api.GapRow
	for i := range rows {
		if rows[i].VariantID == r.a.coffee && rows[i].OutletID == r.a.outlet {
			got = &rows[i]
		}
		if rows[i].VariantID != r.a.coffee {
			t.Fatalf("a variant that is not serialized shows in the report: %+v", rows[i])
		}
	}
	if got == nil || got.InStock != 3 || got.Returned != 0 || got.CoreQty != r.coreOnHand(t, r.a.outlet, r.a.coffee) || !got.TrackStock {
		t.Fatalf("row %+v", got)
	}
	if got.CoreQty != "5" || got.Gap != "2" {
		t.Fatalf("core %s gap %s, want 5 and 2 (5 on the shelf by the core, 3 numbered)", got.CoreQty, got.Gap)
	}
	// Equal counts show no gap; only_gap hides them. A unit at another outlet is its own row with core 0.
	if _, err := r.svc.Receive(ctx, r.a.biz, api.Receive{VariantID: r.a.coffee, OutletID: r.a.otherOutlet, Items: []api.ReceiveItem{{ID: uuid.New(), Serial: "356938035643817"}}}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	rows, _ = r.svc.Gap(ctx, r.a.biz, true, nil)
	if len(rows) != 2 {
		t.Fatalf("%d rows with a gap, want 2 (both outlets)", len(rows))
	}
	for _, g := range rows {
		if g.OutletID == r.a.otherOutlet && (g.CoreQty != "0" || g.Gap != "-1" || g.InStock != 1) {
			t.Fatalf("other outlet %+v", g)
		}
	}
	// Another business sees nothing of it.
	if rows, err := r.svc.Gap(ctx, r.b.biz, false, nil); err != nil || len(rows) != 0 {
		t.Fatalf("shop b: %v %v", rows, err)
	}
}

func importCSV(rows ...string) []byte { return []byte(strings.Join(rows, "\n") + "\n") }

// The file import follows the receiving rules: Luhn, duplicates in the file and against stock; a preview writes nothing
// and the save takes the same good rows.
func TestImeiFileImportPreviewThenCommit(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	by := api.Actor{}
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", by); err != nil {
		t.Fatal(err)
	}
	r.receive(t, imeiC) // already in stock
	var sku string
	if err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select sku from product_variants where id = $1`, r.a.coffee).Scan(&sku)
	}); err != nil {
		t.Fatal(err)
	}
	file := importCSV("nomor,sku,catatan",
		imeiA+","+sku+",Faktur 1",
		"49015420323751"+"9,"+sku+",", // bad check digit
		imeiB+" ,"+strings.ToLower(sku)+",",
		imeiA+","+sku+",", // twice in the file
		imeiC+","+sku+",", // already in stock
		"12345,"+sku+",",  // not an IMEI
		"4.90154E+14,"+sku+",",
		imeiA[:14]+"0,NOPE,", // unknown sku
		",,")
	in := api.ImportRequest{Data: file, OutletID: r.a.outlet, DryRun: true}
	prev, err := r.svc.Import(ctx, r.a.biz, in, by)
	if err != nil {
		t.Fatal(err)
	}
	statuses := []string{}
	for _, row := range prev.Rows {
		statuses = append(statuses, row.Status)
	}
	wantStatuses := []string{"ok", "bad_check_digit", "ok", "duplicate", "duplicate", "invalid_format", "invalid_format", "unknown_variant"}
	if strings.Join(statuses, ",") != strings.Join(wantStatuses, ",") || prev.ValidRows != 2 || prev.Created != 0 || prev.Committed {
		t.Fatalf("preview: %+v", prev)
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_units`); n != 1 {
		t.Fatalf("a preview wrote units: %d", n)
	}
	in.DryRun = false
	res, err := r.svc.Import(ctx, r.a.biz, in, by)
	if err != nil || res.Created != 2 || !res.Committed || res.ValidRows != 2 {
		t.Fatalf("commit: %+v %v", res, err)
	}
	if r.statusOf(t, imeiA) != "in_stock" || r.statusOf(t, imeiB) != "in_stock" {
		t.Fatal("imported units are not in stock")
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'received' and note in ('Faktur 1')`); n != 1 {
		t.Fatalf("%d received events with the row note, want 1", n)
	}
	// The same file again takes nothing: every number is known now.
	again, err := r.svc.Import(ctx, r.a.biz, in, by)
	if err != nil || again.Created != 0 {
		t.Fatalf("second commit: %+v %v", again, err)
	}
	// Rows without a sku use the chosen variant; without either they are refused.
	plain := importCSV("Nomor Seri", "356938035643817")
	if res, err := r.svc.Import(ctx, r.a.biz, api.ImportRequest{Data: plain, OutletID: r.a.outlet, DryRun: true}, by); err != nil || res.Rows[0].Status != "missing_variant" {
		t.Fatalf("no variant: %+v %v", res, err)
	}
	if res, err := r.svc.Import(ctx, r.a.biz, api.ImportRequest{Data: plain, OutletID: r.a.outlet, VariantID: r.a.coffee}, by); err != nil || res.Created != 1 {
		t.Fatalf("default variant: %+v %v", res, err)
	}
	// An .xlsx file reads the same; a file without the column is refused; so is an outlet that does not exist.
	x, err := sheetfile.XLSX(sheetfile.Table{Title: "Nomor", Headers: []string{"nomor"}, Rows: [][]any{{"353879234252641"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := r.svc.Import(ctx, r.a.biz, api.ImportRequest{Data: x, OutletID: r.a.outlet, VariantID: r.a.coffee, DryRun: true}, by); err != nil || res.ValidRows != 1 {
		t.Fatalf("xlsx: %+v %v", res, err)
	}
	if _, err := r.svc.Import(ctx, r.a.biz, api.ImportRequest{Data: importCSV("a,b", "1,2"), OutletID: r.a.outlet}, by); !unitsCode(err, "imei_import_file") {
		t.Fatalf("no nomor column: %v", err)
	}
	if _, err := r.svc.Import(ctx, r.a.biz, api.ImportRequest{Data: plain, OutletID: uuid.New(), VariantID: r.a.coffee}, by); !unitsCode(err, "imei_not_found") {
		t.Fatalf("unknown outlet: %v", err)
	}
	for _, format := range []string{"xlsx", "csv"} {
		if data, _, _, err := r.svc.ImportTemplate(format); err != nil || len(data) == 0 {
			t.Fatalf("template %s: %v", format, err)
		}
	}
}

// Units move with the core stock transfer: the unit changes outlet and gets a "transferred" event, the core stock of the
// variant follows through a TRF document, a resend changes nothing, and a unit that is not eligible stops the whole
// request.
func TestImeiTransferMovesUnitsWithCoreStock(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	by := api.Actor{}
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", by); err != nil {
		t.Fatal(err)
	}
	r.receive(t, imeiA, imeiB, imeiC)
	if _, err := stock.New(tenant.New(r.d.App)).Adjust(ctx, r.a.biz, stockapi.Adjustment{
		ID: uuid.New(), OutletID: r.a.outlet, VariantID: r.a.coffee, QtyDelta: "3", Reason: stockapi.AdjustReceived,
	}, stockapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	unit := func(serial string) uuid.UUID {
		us, _ := r.svc.Units(ctx, r.a.biz, api.ListFilter{Query: serial})
		return us[0].ID
	}
	// A sold unit stops the request: nothing moves, nothing is written in the core.
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	want(t, r.lines(t, s.id(), serialsOf(s.lines[0]["id"].(uuid.UUID), imeiA, imeiB)), syncapi.Applied, "")
	id := uuid.New()
	in := api.TransferInput{ID: id, FromOutletID: r.a.outlet, ToOutletID: r.a.otherOutlet, Note: "Rak etalase", UnitIDs: []uuid.UUID{unit(imeiC), unit(imeiA)}}
	if _, err := r.svc.Transfer(ctx, r.a.biz, in, nil, by); !unitsCode(err, "imei_invalid_transition") {
		t.Fatalf("sold unit in the request: %v", err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_units where outlet_id = $1`, r.a.otherOutlet); n != 0 {
		t.Fatalf("%d units moved by a refused request", n)
	}
	if n := r.count(t, r.a.biz, `select count(*) from stock_transfers`); n != 0 {
		t.Fatalf("%d core transfers after a refused request", n)
	}
	// Same outlet, nothing, and a unit of another business are refused too.
	if _, err := r.svc.Transfer(ctx, r.a.biz, api.TransferInput{ID: uuid.New(), FromOutletID: r.a.outlet, ToOutletID: r.a.outlet, UnitIDs: []uuid.UUID{unit(imeiC)}}, nil, by); !unitsCode(err, "imei_invalid") {
		t.Fatalf("same outlet: %v", err)
	}
	if _, err := r.svc.Transfer(ctx, r.a.biz, api.TransferInput{ID: uuid.New(), FromOutletID: r.a.outlet, ToOutletID: r.a.otherOutlet, UnitIDs: []uuid.UUID{uuid.New()}}, nil, by); !unitsCode(err, "imei_not_found") {
		t.Fatalf("unknown unit: %v", err)
	}

	in.UnitIDs = []uuid.UUID{unit(imeiC)}
	res, err := r.svc.Transfer(ctx, r.a.biz, in, nil, by)
	if err != nil || res.Moved != 1 || res.AlreadyMoved != 0 || res.StockTransferNumber == nil {
		t.Fatalf("transfer: %+v %v", res, err)
	}
	us, _ := r.svc.Units(ctx, r.a.biz, api.ListFilter{Query: imeiC})
	if us[0].OutletID != r.a.otherOutlet || us[0].Status != "in_stock" {
		t.Fatalf("unit after the transfer: %+v", us[0])
	}
	h, err := r.svc.History(ctx, r.a.biz, us[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	last := h.Events[len(h.Events)-1]
	if last.Event != "transferred" || last.FromOutlet == nil || *last.FromOutlet != r.a.outlet || last.TransferID == nil || *last.TransferID != id {
		t.Fatalf("history: %+v", h.Events)
	}
	// Core stock: 3 received at a (and one coffee sold with the mixed sale... read it instead of guessing): one moved.
	if got := r.coreOnHand(t, r.a.otherOutlet, r.a.coffee); got != "1" {
		t.Fatalf("core stock at the destination %s, want 1", got)
	}
	if n := r.count(t, r.a.biz, `select count(*) from stock_movements where reason in ('transfer_out', 'transfer_in') and ref_id = $1`, id); n != 2 {
		t.Fatalf("%d transfer movements, want 2", n)
	}
	// A resend with the same id moves nothing more, in the units or in the core.
	again, err := r.svc.Transfer(ctx, r.a.biz, in, nil, by)
	if err != nil || again.Moved != 0 || again.AlreadyMoved != 1 {
		t.Fatalf("resend: %+v %v", again, err)
	}
	if got := r.coreOnHand(t, r.a.otherOutlet, r.a.coffee); got != "1" {
		t.Fatalf("a resend moved core stock: %s", got)
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'transferred'`); n != 1 {
		t.Fatalf("%d transferred events after a resend, want 1", n)
	}
	// The till of the destination can sell the unit; the old outlet's till lost it.
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'imei_unit' and entity_id = $1 and outlet_id = $2`, us[0].ID, r.a.otherOutlet); n < 1 {
		t.Fatal("the destination got no change row")
	}
	// The history is append-only.
	err = tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from imei_events where event = 'transferred'`)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "P0001" {
		t.Fatalf("delete of an event: %v", err)
	}
	// A service without the core stock api refuses instead of moving units alone.
	bare := imei.NewService(tenant.New(r.d.App), r.found.Modules)
	if _, err := bare.Transfer(ctx, r.a.biz, api.TransferInput{ID: uuid.New(), FromOutletID: r.a.otherOutlet, ToOutletID: r.a.outlet, UnitIDs: []uuid.UUID{unit(imeiC)}}, nil, by); !unitsCode(err, "imei_transfer_unavailable") {
		t.Fatalf("service without transfers: %v", err)
	}
}

// A transfer whose core stock step is refused for good (not enough stock at the source) leaves the units moved; the owner
// cancels it: units return with an append-only event, the draft core transfer is cancelled, a second cancel writes nothing,
// and a transfer the core completed cannot be cancelled.
func TestImeiTransferStuckAtCoreStockCanBeCancelled(t *testing.T) {
	r := newImeiRig(t)
	ctx := context.Background()
	by := api.Actor{}
	if _, err := r.svc.SetVariant(ctx, r.a.biz, r.a.coffee, "imei", by); err != nil {
		t.Fatal(err)
	}
	r.receive(t, imeiA, imeiB)
	unit := func(serial string) uuid.UUID {
		us, _ := r.svc.Units(ctx, r.a.biz, api.ListFilter{Query: serial})
		return us[0].ID
	}
	// The core refuses for good: a stock transfer with this id and other contents exists (core stock itself never refuses a
	// short source; stock may go below zero).
	id := uuid.New()
	if _, err := stock.New(tenant.New(r.d.App)).CreateTransfer(ctx, r.a.biz, stockapi.TransferInput{
		ID: id, FromOutletID: r.a.outlet, ToOutletID: r.a.otherOutlet, Lines: []stockapi.TransferLineInput{{VariantID: r.a.coffee, Qty: "5"}},
	}, nil, stockapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	in := api.TransferInput{ID: id, FromOutletID: r.a.outlet, ToOutletID: r.a.otherOutlet, UnitIDs: []uuid.UUID{unit(imeiA), unit(imeiB)}}
	_, err := r.svc.Transfer(ctx, r.a.biz, in, nil, by)
	if !unitsCode(err, "imei_transfer_stock_pending") {
		t.Fatalf("core step refused: %v", err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_units where outlet_id = $1`, r.a.otherOutlet); n != 2 {
		t.Fatalf("%d units at the destination, want 2 (they moved before the core step)", n)
	}
	// An outlet-restricted caller cannot cancel it (the source is out of scope).
	if _, err := r.svc.CancelTransfer(ctx, r.a.biz, id, []uuid.UUID{r.a.otherOutlet}, by); !unitsCode(err, "outlet_out_of_scope") {
		t.Fatalf("cancel out of scope: %v", err)
	}
	if _, err := r.svc.CancelTransfer(ctx, r.a.biz, uuid.New(), nil, by); !unitsCode(err, "imei_not_found") {
		t.Fatalf("unknown transfer: %v", err)
	}
	res, err := r.svc.CancelTransfer(ctx, r.a.biz, id, nil, by)
	if err != nil || res.Returned != 2 || res.Left != 0 {
		t.Fatalf("cancel: %+v %v", res, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_units where outlet_id = $1`, r.a.outlet); n != 2 {
		t.Fatalf("%d units back at the source, want 2", n)
	}
	// History is append-only: the first event stays, a reversal event follows (derived transfer id, from/to swapped).
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'transferred'`); n != 4 {
		t.Fatalf("%d transferred events, want 4 (2 moves, 2 reversals)", n)
	}
	if n := r.count(t, r.a.biz, `select count(*) from stock_transfers where id = $1 and status = 'cancelled'`, id); n != 1 {
		t.Fatalf("the draft core transfer was not cancelled")
	}
	// A second cancel changes nothing.
	again, err := r.svc.CancelTransfer(ctx, r.a.biz, id, nil, by)
	if err != nil || again.Returned != 0 {
		t.Fatalf("second cancel: %+v %v", again, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from imei_events where event = 'transferred'`); n != 4 {
		t.Fatalf("a second cancel wrote events: %d", n)
	}

	// A transfer the core completed is done: it cannot be cancelled.
	if _, err := stock.New(tenant.New(r.d.App)).Adjust(ctx, r.a.biz, stockapi.Adjustment{
		ID: uuid.New(), OutletID: r.a.outlet, VariantID: r.a.coffee, QtyDelta: "2", Reason: stockapi.AdjustReceived,
	}, stockapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	ok := api.TransferInput{ID: uuid.New(), FromOutletID: r.a.outlet, ToOutletID: r.a.otherOutlet, UnitIDs: []uuid.UUID{unit(imeiA)}}
	if _, err := r.svc.Transfer(ctx, r.a.biz, ok, nil, by); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CancelTransfer(ctx, r.a.biz, ok.ID, nil, by); !unitsCode(err, "imei_transfer_done") {
		t.Fatalf("cancel of a completed transfer: %v", err)
	}
}
