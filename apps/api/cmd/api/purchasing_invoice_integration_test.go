//go:build integration

package main

// PAR-22 (docs/specs/modules/inventory-purchasing.md "Faktur dari foto"): an uploaded invoice is read by the mock reader,
// reviewed, mapped and turned into a DRAFT purchase order; nothing in the flow moves stock. Real Postgres, a real
// directory as the object store, queries as pos_app.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	coreplatform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/invoiceai"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/tenant"
)

const invoiceImageMax = 256 << 10

func (w *purchasingWorld) withInvoiceAI(t *testing.T, p invoiceai.Provider) storage.Store {
	t.Helper()
	st, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := coreplatform.NewFiles(tenant.New(w.d.App), st, invoiceImageMax)
	w.svc.WithInvoiceAI(p, st, files, invoiceImageMax)
	return st
}

func invoiceJPEG(t *testing.T, seed uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{uint8(x) ^ seed, uint8(y), seed, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 70}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func invoicePDF(extra string) []byte {
	return []byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n% " + extra + "\n%%EOF\n")
}

func (w *purchasingWorld) stockSnapshot(t *testing.T) string {
	t.Helper()
	return w.str(t, w.a.biz, `select (select count(*) from stock_movements where business_id = $1)::text || '/' ||
		coalesce((select sum(on_hand) from stock_balances where business_id = $1), 0)::text`, w.a.biz)
}

func TestInvoiceScanFlowMakesOnlyADraftPurchase(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	st := w.withInvoiceAI(t, invoiceai.Mock{})
	before := w.stockSnapshot(t)

	cfg := w.svc.InvoiceConfig(ctx)
	if !cfg.Enabled || !cfg.Mock || cfg.Provider != "mock" || cfg.MaxPDFBytes != api.MaxInvoicePDFBytes || cfg.MaxImageBytes != invoiceImageMax {
		t.Fatalf("config %+v", cfg)
	}

	data := invoiceJPEG(t, 7)
	scan, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{FileName: `C:\fakepath\faktur supplier.jpg`, Data: data}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Status != api.InvoiceReady || !scan.Mock || scan.Provider != "mock" || scan.FileName != "faktur supplier.jpg" ||
		scan.ContentType != "image/jpeg" || !scan.HasThumb || scan.Width != 320 || len(scan.Lines) < 2 || scan.Total <= 0 {
		t.Fatalf("scan %+v", scan)
	}
	// The supplier the reader named is one of the business's own; the lines name its own items, spelled differently.
	if !scan.SupplierID.Valid || scan.SupplierID.UUID != w.sup {
		t.Fatalf("supplier not matched: %+v", scan)
	}
	mapped := 0
	for _, l := range scan.Lines {
		if l.ItemID.Valid {
			mapped++
			if !l.Suggested || l.Kind != api.KindVariant || l.ItemName == "" {
				t.Fatalf("suggestion %+v", l)
			}
		}
	}
	if mapped == 0 {
		t.Fatalf("no line was matched to an item: %+v", scan.Lines)
	}
	// Reading wrote no stock and no purchase.
	if got := w.stockSnapshot(t); got != before {
		t.Fatalf("stock changed by reading: %s -> %s", before, got)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchase_orders where business_id = $1`, w.a.biz); n != 0 {
		t.Fatalf("%d purchase orders after reading", n)
	}

	// The same file gives the same draft (deterministic), and says it is a duplicate.
	again, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{})
	if err != nil || again.ID == scan.ID || !again.DuplicateOf.Valid || again.DuplicateOf.UUID != scan.ID {
		t.Fatalf("second upload %+v %v", again, err)
	}
	for i := range scan.Lines {
		if again.Lines[i].Name != scan.Lines[i].Name || again.Lines[i].Qty != scan.Lines[i].Qty || again.Lines[i].UnitCost != scan.Lines[i].UnitCost {
			t.Fatalf("the mock is not deterministic: %+v vs %+v", scan.Lines[i], again.Lines[i])
		}
	}
	// The same id again returns the stored scan.
	if r, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{ID: scan.ID, Data: data}, api.Actor{}); err != nil || r.ID != scan.ID {
		t.Fatalf("resend %+v %v", r, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchasing_invoice_scans where business_id = $1`, w.a.biz); n != 2 {
		t.Fatalf("%d scans", n)
	}

	// The file comes back, thumbnail too.
	f, err := w.svc.OpenInvoiceFile(ctx, w.a.biz, scan.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(f.Body)
	f.Body.Close()
	if f.ContentType != "image/jpeg" || len(body) == 0 {
		t.Fatalf("file %s %d", f.ContentType, len(body))
	}
	if tf, err := w.svc.OpenInvoiceFile(ctx, w.a.biz, scan.ID, true); err != nil {
		t.Fatal(err)
	} else {
		tf.Body.Close()
	}

	// Converting before the lines are mapped is refused and writes nothing.
	conv := api.InvoiceConvert{OrderID: uuid.New(), OutletID: w.a.outlet}
	review := api.InvoiceReview{SupplierText: scan.SupplierText, InvoiceNo: scan.InvoiceNo, InvoiceDate: scan.InvoiceDate}
	for _, l := range scan.Lines {
		review.Lines = append(review.Lines, api.InvoiceLineInput{ID: l.ID, Name: l.Name, Qty: l.Qty, Unit: l.Unit, UnitCost: l.UnitCost})
	}
	review.SupplierID = uuid.NullUUID{}
	if _, err := w.svc.ReviewInvoice(ctx, w.a.biz, scan.ID, review); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.svc.ConvertInvoice(ctx, w.a.biz, scan.ID, conv, nil, api.Actor{}); !isCode(err, "invalid_invoice") { // no supplier yet
		t.Fatalf("convert without supplier: %v", err)
	}
	review.SupplierID = uuid.NullUUID{UUID: w.sup, Valid: true}
	if _, err := w.svc.ReviewInvoice(ctx, w.a.biz, scan.ID, review); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.svc.ConvertInvoice(ctx, w.a.biz, scan.ID, conv, nil, api.Actor{}); !isCode(err, "invoice_unmapped") {
		t.Fatalf("convert with unmapped lines: %v", err)
	}

	// Map the first line to coffee, skip the rest, and convert.
	review.Lines = review.Lines[:1]
	review.Lines[0].Kind, review.Lines[0].ItemID = api.KindVariant, w.a.coffee
	review.Lines[0].Qty, review.Lines[0].UnitCost = "12", 4500
	reviewed, err := w.svc.ReviewInvoice(ctx, w.a.biz, scan.ID, review)
	if err != nil || reviewed.Total != 54000 || reviewed.Lines[0].Suggested || reviewed.Lines[0].ItemName == "" {
		t.Fatalf("reviewed %+v %v", reviewed, err)
	}
	done, order, err := w.svc.ConvertInvoice(ctx, w.a.biz, scan.ID, conv, nil, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != api.InvoiceConverted || !done.OrderID.Valid || done.OrderID.UUID != conv.OrderID || done.ConvertedAt == nil {
		t.Fatalf("converted scan %+v", done)
	}
	if order.Status != api.StatusDraft || order.Total != 54000 || len(order.Lines) != 1 || order.Lines[0].ItemID != w.a.coffee ||
		order.Lines[0].Qty != "12" || order.SupplierID != w.sup || !strings.Contains(order.Note, "mode uji") {
		t.Fatalf("order %+v", order)
	}
	// Still no stock, no receipt, no bill: the purchase is a draft until a person places and receives it.
	if got := w.stockSnapshot(t); got != before {
		t.Fatalf("stock changed by converting: %s -> %s", before, got)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchase_receipts where business_id = $1`, w.a.biz); n != 0 {
		t.Fatalf("%d receipts", n)
	}
	// The same request again answers the same order; a different order id, an edit and a discard are refused.
	if _, o2, err := w.svc.ConvertInvoice(ctx, w.a.biz, scan.ID, conv, nil, api.Actor{}); err != nil || o2.ID != order.ID {
		t.Fatalf("resend convert: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchase_orders where business_id = $1`, w.a.biz); n != 1 {
		t.Fatalf("%d orders after a resend", n)
	}
	if _, _, err := w.svc.ConvertInvoice(ctx, w.a.biz, scan.ID, api.InvoiceConvert{OrderID: uuid.New(), OutletID: w.a.outlet}, nil, api.Actor{}); !isCode(err, "invoice_not_ready") {
		t.Fatalf("second order from one scan: %v", err)
	}
	if _, err := w.svc.ReviewInvoice(ctx, w.a.biz, scan.ID, review); !isCode(err, "invoice_not_ready") {
		t.Fatalf("review after converting: %v", err)
	}
	if _, err := w.svc.DiscardInvoice(ctx, w.a.biz, scan.ID); !isCode(err, "invoice_not_ready") {
		t.Fatalf("discard after converting: %v", err)
	}
	// The draft is a normal one: it can be edited and placed like any other.
	if _, err := w.svc.PlaceOrder(ctx, w.a.biz, order.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := w.stockSnapshot(t); got != before {
		t.Fatalf("placing moved stock: %s -> %s", before, got)
	}

	// An id that already names a purchase order is never taken over.
	other, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: invoiceJPEG(t, 9)}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	r2 := api.InvoiceReview{SupplierID: uuid.NullUUID{UUID: w.sup, Valid: true},
		Lines: []api.InvoiceLineInput{{Name: "Kopi", Qty: "1", UnitCost: 1000, Kind: api.KindVariant, ItemID: w.a.coffee}}}
	if _, err := w.svc.ReviewInvoice(ctx, w.a.biz, other.ID, r2); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.svc.ConvertInvoice(ctx, w.a.biz, other.ID, api.InvoiceConvert{OrderID: order.ID, OutletID: w.a.outlet}, nil, api.Actor{}); !isCode(err, "order_id_taken") {
		t.Fatalf("reuse an order id: %v", err)
	}
	if d, err := w.svc.DiscardInvoice(ctx, w.a.biz, other.ID); err != nil || d.Status != api.InvoiceDiscarded {
		t.Fatalf("discard %+v %v", d, err)
	}
	if list, err := w.svc.InvoiceScans(ctx, w.a.biz, api.InvoiceConverted, 0, 0); err != nil || len(list) != 1 || list[0].ID != scan.ID {
		t.Fatalf("list %v %v", list, err)
	}

	// A scan is never deleted (trigger), and what was read never changes.
	err = tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from purchasing_invoice_scans where business_id = $1`, w.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("a scan was deleted")
	}
	_ = st
}

func TestInvoiceScanRejectsWhatIsNotAnImageOrPDF(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	st := w.withInvoiceAI(t, invoiceai.Mock{})
	before := w.stockSnapshot(t)

	bad := map[string][]byte{
		"svg":      []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html":     []byte(`<html><body>faktur</body></html>`),
		"empty":    {},
		"text":     []byte("faktur supplier"),
		"zip":      {'P', 'K', 3, 4, 0, 0},
		"webp":     append([]byte("RIFF\x10\x00\x00\x00WEBP"), make([]byte, 16)...),
		"pdf late": append([]byte("  \n"), invoicePDF("x")...), // the header must be the first bytes
	}
	for name, data := range bad {
		if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{FileName: "faktur.pdf", Data: data}, api.Actor{}); !isCode(err, "validation_failed") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A declared name or type means nothing: an SVG called faktur.jpg is still an SVG.
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{FileName: "faktur.jpg", Data: bad["svg"]}, api.Actor{}); err == nil {
		t.Error("svg named jpg accepted")
	}

	// Size limits: an image obeys the photo limit, a PDF its own.
	big := append(invoicePDF("big"), bytes.Repeat([]byte{'a'}, int(api.MaxInvoicePDFBytes))...)
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: big}, api.Actor{}); !isCode(err, "payload_too_large") {
		t.Errorf("pdf over the limit: %v", err)
	}
	var hugeImg bytes.Buffer
	if err := png.Encode(&hugeImg, image.NewNRGBA(image.Rect(0, 0, 4100, 3100))); err != nil { // 12.7 million pixels
		t.Fatal(err)
	}
	if hugeImg.Len() > invoiceImageMax {
		hugeImg.Truncate(0)
		_ = png.Encode(&hugeImg, image.NewNRGBA(image.Rect(0, 0, 4100, 3100)))
	}
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: hugeImg.Bytes()}, api.Actor{}); err == nil {
		t.Error("an image with too many pixels was accepted")
	}
	bigImg := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF}, invoiceImageMax)
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: bigImg}, api.Actor{}); !isCode(err, "payload_too_large") {
		t.Errorf("image over the limit: %v", err)
	}

	// A PDF is kept as sent (never opened) and gets no thumbnail; it is read like an image.
	pdf := invoicePDF("faktur 1")
	scan, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{FileName: "faktur.pdf", Data: pdf}, api.Actor{})
	if err != nil || scan.ContentType != "application/pdf" || scan.HasThumb || scan.Width != 0 || scan.Status != api.InvoiceReady || len(scan.Lines) == 0 {
		t.Fatalf("pdf scan %+v %v", scan, err)
	}
	f, err := w.svc.OpenInvoiceFile(ctx, w.a.biz, scan.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f.Body)
	f.Body.Close()
	if !bytes.Equal(got, pdf) || f.ContentType != "application/pdf" {
		t.Fatalf("pdf bytes changed or typed %q", f.ContentType)
	}
	if _, err := w.svc.OpenInvoiceFile(ctx, w.a.biz, scan.ID, true); !isCode(err, "not_found") {
		t.Fatalf("pdf thumbnail: %v", err)
	}

	// Nothing refused left anything behind, and no stock moved.
	if n := w.count(t, w.a.biz, `select count(*) from purchasing_invoice_scans where business_id = $1`, w.a.biz); n != 1 {
		t.Fatalf("%d scans", n)
	}
	if got := w.stockSnapshot(t); got != before {
		t.Fatalf("stock changed: %s -> %s", before, got)
	}
	_ = st
}

func TestInvoiceScanProviderNoneModuleOffAndQuota(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	data := invoiceJPEG(t, 3)

	// Not set up at all, then provider none: uploads are refused, config says so.
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{}); !isCode(err, "invoice_ai_disabled") {
		t.Fatalf("unset: %v", err)
	}
	w.withInvoiceAI(t, invoiceai.None{})
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{}); !isCode(err, "invoice_ai_disabled") {
		t.Fatalf("none: %v", err)
	}
	if c := w.svc.InvoiceConfig(ctx); c.Enabled || c.Mock || c.Provider != "none" {
		t.Fatalf("config %+v", c)
	}

	// Storage off with the mock: refused as storage_disabled.
	files := coreplatform.NewFiles(tenant.New(w.d.App), storage.None{}, invoiceImageMax)
	w.svc.WithInvoiceAI(invoiceai.Mock{}, storage.None{}, files, invoiceImageMax)
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{}); !isCode(err, "storage_disabled") {
		t.Fatalf("storage off: %v", err)
	}

	// Module off: 409 on every call.
	w.withInvoiceAI(t, invoiceai.Mock{})
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{}); !isCode(err, "module_not_active") {
		t.Fatalf("module off upload: %v", err)
	}
	if _, err := w.svc.InvoiceScans(ctx, w.a.biz, "", 0, 0); !isCode(err, "module_not_active") {
		t.Fatalf("module off list: %v", err)
	}
	if _, err := w.found.Modules.Enable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}

	// The quota is shared with the photos: with no room left the upload is refused and nothing is kept.
	w.exec(t, w.a.biz, `update business_settings set storage_quota_bytes = 1000 where business_id = $1`, w.a.biz)
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{}); !isCode(err, "storage_quota_exceeded") {
		t.Fatalf("quota: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchasing_invoice_scans where business_id = $1`, w.a.biz); n != 0 {
		t.Fatalf("%d scans after refusals", n)
	}
}

// failingReader makes the reader the thing that breaks.
type failingReader struct{ err error }

func (failingReader) Code() string { return invoiceai.CodeMock }
func (f failingReader) Extract(context.Context, invoiceai.Document, invoiceai.Hints) (invoiceai.Draft, error) {
	return invoiceai.Draft{}, f.err
}

func TestInvoiceScanUnreadableAndReaderDown(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	data := invoiceJPEG(t, 5)

	// A reader that is down leaves nothing behind.
	w.withInvoiceAI(t, failingReader{err: errors.New("boom")})
	if _, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{}); !isCode(err, "invoice_reader_failed") {
		t.Fatalf("reader down: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchasing_invoice_scans where business_id = $1`, w.a.biz); n != 0 {
		t.Fatalf("%d scans", n)
	}

	// Nothing readable: the scan is kept as failed, and the owner can type the lines and go on.
	w.withInvoiceAI(t, failingReader{err: invoiceai.ErrUnreadable})
	scan, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: data}, api.Actor{})
	if err != nil || scan.Status != api.InvoiceFailed || scan.Error == "" || len(scan.Lines) != 0 {
		t.Fatalf("failed scan %+v %v", scan, err)
	}
	if _, _, err := w.svc.ConvertInvoice(ctx, w.a.biz, scan.ID, api.InvoiceConvert{OrderID: uuid.New(), OutletID: w.a.outlet}, nil, api.Actor{}); !isCode(err, "invalid_invoice") {
		t.Fatalf("convert a failed scan: %v", err)
	}
	rv, err := w.svc.ReviewInvoice(ctx, w.a.biz, scan.ID, api.InvoiceReview{SupplierID: uuid.NullUUID{UUID: w.sup, Valid: true},
		Lines: []api.InvoiceLineInput{{Name: "Kopi", Qty: "2.5", UnitCost: 4000, Kind: api.KindVariant, ItemID: w.a.coffee}}})
	if err != nil || rv.Status != api.InvoiceReady || rv.Error != "" || rv.Total != 10000 {
		t.Fatalf("typed by hand %+v %v", rv, err)
	}
	// Bad lines are refused with nothing written.
	for name, l := range map[string]api.InvoiceLineInput{
		"qty":  {Name: "A", Qty: "0", UnitCost: 1},
		"cost": {Name: "A", Qty: "1", UnitCost: -1},
		"name": {Name: " ", Qty: "1", UnitCost: 1},
		"kind": {Name: "A", Qty: "1", UnitCost: 1, ItemID: w.a.coffee},
	} {
		if _, err := w.svc.ReviewInvoice(ctx, w.a.biz, scan.ID, api.InvoiceReview{Lines: []api.InvoiceLineInput{l}}); !isCode(err, "invalid_invoice") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An item that does not exist stops the conversion, not the review.
	if _, err := w.svc.ReviewInvoice(ctx, w.a.biz, scan.ID, api.InvoiceReview{SupplierID: uuid.NullUUID{UUID: w.sup, Valid: true},
		Lines: []api.InvoiceLineInput{{Name: "Hantu", Qty: "1", UnitCost: 1, Kind: api.KindVariant, ItemID: uuid.New()}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.svc.ConvertInvoice(ctx, w.a.biz, scan.ID, api.InvoiceConvert{OrderID: uuid.New(), OutletID: w.a.outlet}, nil, api.Actor{}); !isCode(err, "item_unknown") {
		t.Fatalf("unknown item: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchase_orders where business_id = $1`, w.a.biz); n != 0 {
		t.Fatalf("%d orders after a failed conversion", n)
	}
	if got, err := w.svc.InvoiceScan(ctx, w.a.biz, scan.ID); err != nil || got.Status != api.InvoiceReady {
		t.Fatalf("scan after a failed conversion %+v %v", got, err)
	}
}

func TestInvoiceScanIsolationBetweenBusinesses(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	w.withInvoiceAI(t, invoiceai.Mock{})
	scan, err := w.svc.UploadInvoice(ctx, w.a.biz, api.InvoiceUpload{Data: invoiceJPEG(t, 11)}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}

	// Business b sees, opens and changes nothing of a's.
	if _, err := w.svc.InvoiceScan(ctx, w.b.biz, scan.ID); !isCode(err, "not_found") {
		t.Fatalf("b reads a's scan: %v", err)
	}
	if _, err := w.svc.OpenInvoiceFile(ctx, w.b.biz, scan.ID, false); !isCode(err, "not_found") {
		t.Fatalf("b opens a's file: %v", err)
	}
	if _, err := w.svc.ReviewInvoice(ctx, w.b.biz, scan.ID, api.InvoiceReview{}); !isCode(err, "not_found") {
		t.Fatalf("b reviews a's scan: %v", err)
	}
	if _, _, err := w.svc.ConvertInvoice(ctx, w.b.biz, scan.ID, api.InvoiceConvert{OrderID: uuid.New(), OutletID: w.b.outlet}, nil, api.Actor{}); !isCode(err, "not_found") {
		t.Fatalf("b converts a's scan: %v", err)
	}
	if _, err := w.svc.DiscardInvoice(ctx, w.b.biz, scan.ID); !isCode(err, "not_found") {
		t.Fatalf("b discards a's scan: %v", err)
	}
	if list, err := w.svc.InvoiceScans(ctx, w.b.biz, "", 0, 0); err != nil || len(list) != 0 {
		t.Fatalf("b lists %v %v", list, err)
	}
	// Business b uploading the id of a's scan neither sees it nor takes it over.
	if _, err := w.svc.UploadInvoice(ctx, w.b.biz, api.InvoiceUpload{ID: scan.ID, Data: invoiceJPEG(t, 12)}, api.Actor{}); err == nil {
		t.Fatal("b took over a's scan id")
	}
	// As pos_app in b's context the table is empty to a raw query, and a write for a is refused.
	var n int
	if err := tenant.New(w.d.App).ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from purchasing_invoice_scans`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("raw read as b: %d %v", n, err)
	}
	if err := tenant.New(w.d.App).Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update purchasing_invoice_scans set status = 'discarded' where business_id = $1`, w.a.biz)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := w.svc.InvoiceScan(ctx, w.a.biz, scan.ID); err != nil || got.Status != api.InvoiceReady {
		t.Fatalf("a's scan changed by b: %+v %v", got, err)
	}
	// The result of the reader is as stored: nobody edits it.
	err = tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update purchasing_invoice_scans set result = '{}'::jsonb where business_id = $1`, w.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("the reader's result was edited")
	}
	var raw []byte
	if err := tenant.New(w.d.App).ReadTx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select result from purchasing_invoice_scans where id = $1`, scan.ID).Scan(&raw)
	}); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Lines []map[string]any `json:"lines"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || len(res.Lines) == 0 {
		t.Fatalf("result %s %v", raw, err)
	}
}
