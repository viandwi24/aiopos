package purchasing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/invoiceai"
	"pos/api/internal/modules/purchasing/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/storage"
)

// invoiceDeps is what the invoice scan needs beyond the rest of the module: the reader, the object store (the same one
// as the product photos) and the file service, which knows the storage quota of the business.
type invoiceDeps struct {
	provider invoiceai.Provider
	blobs    storage.Store
	files    platform.Files
	maxImage int64
}

// WithInvoiceAI sets up the invoice scan (PAR-22). Without it, uploads answer 503 invoice_ai_disabled. maxImageBytes is
// the size limit of an image (STORAGE_MAX_BYTES, the limit of the product photos); a PDF has api.MaxInvoicePDFBytes.
func (s *Service) WithInvoiceAI(p invoiceai.Provider, blobs storage.Store, files platform.Files, maxImageBytes int64) *Service {
	if maxImageBytes <= 0 {
		maxImageBytes = storage.DefaultMaxBytes
	}
	s.invoice = invoiceDeps{provider: p, blobs: blobs, files: files, maxImage: maxImageBytes}
	return s
}

func (d invoiceDeps) enabled() bool {
	return d.provider != nil && d.provider.Code() != invoiceai.CodeNone
}

func (d invoiceDeps) storageOn() bool {
	if d.blobs == nil {
		return false
	}
	_, off := d.blobs.(storage.None)
	return !off
}

// scanLine is a line of an invoice scan as the column `lines` keeps it.
type scanLine struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Qty       string     `json:"qty"`
	Unit      string     `json:"unit,omitempty"`
	UnitCost  int64      `json:"unit_cost"`
	Kind      string     `json:"kind,omitempty"`
	ItemID    *uuid.UUID `json:"item_id,omitempty"`
	Suggested bool       `json:"suggested,omitempty"`
	Skip      bool       `json:"skip,omitempty"`
}

// readResult is what the reader said, as the column `result` keeps it. It is never edited.
type readResult struct {
	SupplierName string     `json:"supplier_name"`
	InvoiceNo    string     `json:"invoice_no"`
	InvoiceDate  string     `json:"invoice_date"`
	Lines        []scanLine `json:"lines"`
}

// InvoiceConfig implements api.InvoiceScans.
func (s *Service) InvoiceConfig(context.Context) api.InvoiceConfig {
	d := s.invoice
	cfg := api.InvoiceConfig{MaxImageBytes: d.maxImage, MaxPDFBytes: api.MaxInvoicePDFBytes, Provider: invoiceai.CodeNone}
	if d.provider != nil {
		cfg.Provider = d.provider.Code()
	}
	cfg.Enabled = d.enabled() && d.storageOn()
	cfg.Mock = cfg.Provider == invoiceai.CodeMock
	return cfg
}

// classifyInvoice decides what an upload is from its first bytes only (never the file name or the declared type).
// A PDF is recognised by its header and nothing else is looked at: it is stored as sent and never opened.
func classifyInvoice(data []byte) (string, error) {
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		return api.TypePDF, nil
	}
	return storage.Sniff(data)
}

// cleanFileName keeps the part after the last slash, drops control characters and cuts the name to the limit. The
// name is shown back to the owner and is never used as a path.
func cleanFileName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > api.MaxInvoiceNameLen {
		name = string([]rune(name)[:api.MaxInvoiceNameLen])
	}
	return name
}

// UploadInvoice implements api.InvoiceScans: it checks the file, asks the reader for a draft, keeps the file and the
// draft, and stops there. It writes no stock and no purchase order.
func (s *Service) UploadInvoice(ctx context.Context, businessID uuid.UUID, in api.InvoiceUpload, by api.Actor) (api.InvoiceScan, error) {
	d := s.invoice
	if !d.enabled() {
		return api.InvoiceScan{}, api.ErrInvoiceOff
	}
	if !d.storageOn() {
		return api.InvoiceScan{}, platform.ErrStorageDisabled
	}
	ctype, err := classifyInvoice(in.Data)
	switch {
	case errors.Is(err, storage.ErrWebP):
		return api.InvoiceScan{}, apperr.ErrValidation.WithField("file", "unsupported_type", "Format WebP belum didukung. Pakai JPEG, PNG, atau PDF.")
	case err != nil:
		return api.InvoiceScan{}, apperr.ErrValidation.WithField("file", "unsupported_type", "Berkas harus foto JPEG atau PNG, atau PDF.")
	}
	limit := d.maxImage
	if ctype == api.TypePDF {
		limit = api.MaxInvoicePDFBytes
	}
	if int64(len(in.Data)) > limit {
		return api.InvoiceScan{}, apperr.ErrBodyTooLarge.WithDetail("Berkas paling besar %d KB.", limit/1024)
	}

	// The module switch and the business's own names come first: a cheap refusal before any image is decoded.
	var (
		hints     invoiceai.Hints
		suppliers []candidate
		items     []candidate
	)
	err = s.read(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		hints.Today = today
		rows, err := q.ListSuppliers(ctx, store.ListSuppliersParams{BusinessID: businessID, Today: today})
		if err != nil {
			return fmt.Errorf("purchasing: invoice suppliers: %w", err)
		}
		for _, r := range rows {
			suppliers = append(suppliers, newCandidate(r.ID, r.Name))
			hints.Suppliers = append(hints.Suppliers, r.Name)
		}
		items, err = hintItems(ctx, q, businessID)
		for _, c := range items {
			hints.Items = append(hints.Items, c.Name)
		}
		return err
	})
	if err != nil {
		return api.InvoiceScan{}, err
	}

	// What is kept: an image is decoded and written again (EXIF gone, pixel limit, one decode at a time server-wide); a
	// PDF is kept exactly as sent.
	var (
		full, thumb []byte
		width, high int
		stored      = ctype
		sum         string
	)
	if ctype == api.TypePDF {
		full = in.Data
		h := sha256.Sum256(in.Data)
		sum = hex.EncodeToString(h[:])
	} else {
		img, err := storage.Process(in.Data)
		switch {
		case errors.Is(err, storage.ErrImageTooLarge):
			return api.InvoiceScan{}, apperr.ErrValidation.WithField("file", "too_many_pixels", "Gambar terlalu besar (maksimal 12 juta piksel).")
		case errors.Is(err, storage.ErrBusy):
			return api.InvoiceScan{}, apperr.ErrUnavailable.WithDetail("Server sedang memproses banyak gambar. Coba unggah lagi beberapa detik lagi.")
		case errors.Is(err, storage.ErrNotImage), errors.Is(err, storage.ErrWebP):
			return api.InvoiceScan{}, apperr.ErrValidation.WithField("file", "unsupported_type", "Berkas harus foto JPEG atau PNG, atau PDF.")
		case err != nil:
			return api.InvoiceScan{}, fmt.Errorf("purchasing: process invoice image: %w", err)
		}
		full, thumb, width, high, stored, sum = img.Full, img.Thumb, img.Width, img.Height, img.ContentType, img.SHA256
	}
	need := int64(len(full) + len(thumb))

	// The scans count against the same quota as the product photos and the logo.
	usage, err := d.files.Usage(ctx, businessID)
	if err != nil {
		return api.InvoiceScan{}, fmt.Errorf("purchasing: storage usage: %w", err)
	}
	var scanBytes int64
	if err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		var err error
		scanBytes, err = q.InvoiceScanBytes(ctx, businessID)
		return err
	}); err != nil {
		return api.InvoiceScan{}, fmt.Errorf("purchasing: invoice bytes: %w", err)
	}
	if usage.UsedBytes+scanBytes+need > usage.QuotaBytes {
		return api.InvoiceScan{}, platform.ErrStorageQuota
	}

	// Ask the reader. Nothing is kept yet, so a reader that is down leaves nothing behind.
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	draft, rerr := d.provider.Extract(rctx, invoiceai.Document{ContentType: stored, Data: in.Data, SHA256: sum}, hints)
	status, failure := api.InvoiceReady, ""
	switch {
	case rerr == nil && len(draft.Lines) == 0, errors.Is(rerr, invoiceai.ErrUnreadable):
		status, failure = api.InvoiceFailed, "Tidak ada baris faktur yang bisa dibaca dari berkas ini. Isi barisnya sendiri atau buang faktur ini."
		draft = invoiceai.Draft{}
	case rerr != nil:
		return api.InvoiceScan{}, api.ErrInvoiceReader
	}

	id := in.ID
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return api.InvoiceScan{}, fmt.Errorf("purchasing: invoice id: %w", err)
		}
	}
	lines, result := draftLines(id, draft, items)
	supplier, supplierText := uuid.NullUUID{}, trimTo(draft.SupplierName, 200)
	if c, ok := suggest(draft.SupplierName, suppliers); ok {
		supplier = nullID(c.ID)
	}
	var invoiceDate *time.Time
	if t, err := time.Parse(time.DateOnly, draft.InvoiceDate); err == nil {
		invoiceDate = &t
	}
	linesJSON, err := json.Marshal(lines)
	if err != nil {
		return api.InvoiceScan{}, fmt.Errorf("purchasing: invoice lines: %w", err)
	}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return api.InvoiceScan{}, fmt.Errorf("purchasing: invoice result: %w", err)
	}

	key, err := storage.NewKey(businessID)
	if err != nil {
		return api.InvoiceScan{}, err
	}
	thumbKey := ""
	if err := d.blobs.Put(ctx, key, full, stored); err != nil {
		return api.InvoiceScan{}, fmt.Errorf("purchasing: store invoice: %w", err)
	}
	if thumb != nil {
		thumbKey = storage.ThumbKey(key)
		if err := d.blobs.Put(ctx, thumbKey, thumb, stored); err != nil {
			_ = d.blobs.Delete(context.WithoutCancel(ctx), key)
			return api.InvoiceScan{}, fmt.Errorf("purchasing: store invoice thumbnail: %w", err)
		}
	}
	undo := func() {
		_ = d.blobs.Delete(context.WithoutCancel(ctx), key)
		if thumbKey != "" {
			_ = d.blobs.Delete(context.WithoutCancel(ctx), thumbKey)
		}
	}

	var out api.InvoiceScan
	err = s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		row, err := q.InsertInvoiceScan(ctx, store.InsertInvoiceScanParams{
			ID: id, BusinessID: businessID, Status: status, Provider: d.provider.Code(), FileName: text(cleanFileName(in.FileName)),
			ContentType: stored, StorageKey: key, ThumbKey: text(thumbKey), Bytes: int64(len(full)), ThumbBytes: int64(len(thumb)),
			Width: pgtype.Int4{Int32: int32(width), Valid: width > 0}, Height: pgtype.Int4{Int32: int32(high), Valid: high > 0},
			Sha256: sum, SupplierText: text(supplierText), InvoiceNo: text(trimTo(draft.InvoiceNo, 60)), InvoiceDate: invoiceDate,
			Result: resultJSON, Lines: linesJSON, SupplierID: supplier, Error: text(failure), CreatedBy: by.MembershipID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// The id is taken. The same business sent it before: that scan is the answer (a retried upload makes no
			// second one). Another business owns it: 409.
			prev, gerr := q.GetInvoiceScan(ctx, store.GetInvoiceScanParams{BusinessID: businessID, ID: id})
			if gerr != nil {
				return api.ErrInvoiceIDTaken
			}
			row = prev
			undo()
		} else if err != nil {
			return fmt.Errorf("purchasing: insert invoice scan: %w", err)
		}
		out, err = s.scanOf(ctx, q, businessID, row)
		return err
	})
	if err != nil {
		undo()
		return api.InvoiceScan{}, err
	}
	return out, nil
}

// hintItems lists the items a name may be matched to, named like an order line names them.
func hintItems(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]candidate, error) {
	rows, err := q.InvoiceHintVariants(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("purchasing: invoice items: %w", err)
	}
	out := make([]candidate, 0, len(rows))
	for _, r := range rows {
		name := r.ProductName
		if r.VariantName != "" {
			name += " - " + r.VariantName
		}
		out = append(out, newCandidate(r.ID, name))
	}
	return out, nil
}

// draftLines turns the reader's draft into the lines of the scan, each with the server's guess of the item.
func draftLines(scanID uuid.UUID, d invoiceai.Draft, items []candidate) ([]scanLine, readResult) {
	res := readResult{SupplierName: d.SupplierName, InvoiceNo: d.InvoiceNo, InvoiceDate: d.InvoiceDate}
	lines := make([]scanLine, 0, len(d.Lines))
	for i, l := range d.Lines {
		if i >= api.MaxLines {
			break
		}
		sl := scanLine{
			ID: derivedID("invoice-line", scanID.String(), fmt.Sprint(i)), Name: trimTo(l.Name, 200), Qty: strings.TrimSpace(l.Qty),
			Unit: trimTo(l.Unit, 30), UnitCost: l.UnitCost,
		}
		res.Lines = append(res.Lines, sl)
		if c, ok := suggest(l.Name, items); ok {
			id := c.ID
			sl.Kind, sl.ItemID, sl.Suggested = api.KindVariant, &id, true
		}
		lines = append(lines, sl)
	}
	return lines, res
}

func trimTo(v string, n int) string {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > n {
		v = string([]rune(v)[:n])
	}
	return v
}

// scanOf turns a row into the API shape, naming the mapped items and flagging an earlier scan of the same file.
func (s *Service) scanOf(ctx context.Context, q *store.Queries, businessID uuid.UUID, r store.PurchasingInvoiceScan) (api.InvoiceScan, error) {
	var lines []scanLine
	if err := json.Unmarshal(r.Lines, &lines); err != nil {
		return api.InvoiceScan{}, fmt.Errorf("purchasing: invoice %s lines: %w", r.ID, err)
	}
	out := api.InvoiceScan{
		ID: r.ID, Status: r.Status, Provider: r.Provider, Mock: r.Provider == invoiceai.CodeMock, FileName: r.FileName.String,
		ContentType: r.ContentType, Bytes: r.Bytes, Width: int(r.Width.Int32), Height: int(r.Height.Int32), HasThumb: r.ThumbKey.Valid,
		SupplierText: r.SupplierText.String, SupplierID: r.SupplierID, InvoiceNo: r.InvoiceNo.String, InvoiceDate: r.InvoiceDate,
		OrderID: r.OrderID, Error: r.Error.String, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ConvertedAt: r.ConvertedAt,
		Lines: make([]api.InvoiceLine, 0, len(lines)),
	}
	for _, l := range lines {
		il := api.InvoiceLine{ID: l.ID, Name: l.Name, Qty: l.Qty, Unit: l.Unit, UnitCost: l.UnitCost, Kind: l.Kind, Suggested: l.Suggested, Skip: l.Skip}
		if l.ItemID != nil {
			il.ItemID = nullID(*l.ItemID)
			if l.Kind == api.KindVariant {
				if v, err := q.VariantForPurchase(ctx, store.VariantForPurchaseParams{BusinessID: businessID, ID: *l.ItemID}); err == nil {
					il.ItemName = v.ProductName
					if v.VariantName != "" {
						il.ItemName += " - " + v.VariantName
					}
				}
			}
		}
		if qty, err := parseQty(l.Qty); err == nil {
			il.LineTotal = lineTotal(l.UnitCost, qty)
			if !l.Skip {
				out.Total += il.LineTotal
			}
		}
		out.Lines = append(out.Lines, il)
	}
	if r.Status != api.InvoiceDiscarded {
		if id, err := q.InvoiceScanBySha(ctx, store.InvoiceScanByShaParams{BusinessID: businessID, Sha256: r.Sha256}); err == nil && id != r.ID {
			out.DuplicateOf = nullID(id)
		}
	}
	return out, nil
}

// InvoiceScans implements api.InvoiceScans.
func (s *Service) InvoiceScans(ctx context.Context, businessID uuid.UUID, status string, limit, offset int) ([]api.InvoiceScan, error) {
	out := []api.InvoiceScan{}
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		rows, err := q.ListInvoiceScans(ctx, store.ListInvoiceScansParams{
			BusinessID: businessID, Status: status, RowLimit: limitOf(limit), RowOffset: offsetOf(offset),
		})
		if err != nil {
			return fmt.Errorf("purchasing: list invoice scans: %w", err)
		}
		for _, r := range rows {
			sc, err := s.scanOf(ctx, q, businessID, r)
			if err != nil {
				return err
			}
			out = append(out, sc)
		}
		return nil
	})
	return out, err
}

// InvoiceScan implements api.InvoiceScans.
func (s *Service) InvoiceScan(ctx context.Context, businessID, id uuid.UUID) (api.InvoiceScan, error) {
	var out api.InvoiceScan
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		row, err := q.GetInvoiceScan(ctx, store.GetInvoiceScanParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("purchasing: invoice scan %s: %w", id, err)
		}
		out, err = s.scanOf(ctx, q, businessID, row)
		return err
	})
	return out, err
}

// OpenInvoiceFile implements api.InvoiceScans. A PDF is only ever handed back as bytes; the HTTP layer sends it as a
// download. A scan of another business is a plain 404.
func (s *Service) OpenInvoiceFile(ctx context.Context, businessID, id uuid.UUID, thumb bool) (platform.FileContent, error) {
	d := s.invoice
	if !d.storageOn() {
		return platform.FileContent{}, platform.ErrStorageDisabled
	}
	var row store.PurchasingInvoiceScan
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		var err error
		row, err = q.GetInvoiceScan(ctx, store.GetInvoiceScanParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		return err
	})
	if err != nil {
		return platform.FileContent{}, err
	}
	key, size := row.StorageKey, row.Bytes
	if thumb {
		if !row.ThumbKey.Valid {
			return platform.FileContent{}, api.ErrNotFound
		}
		key, size = row.ThumbKey.String, row.ThumbBytes
	}
	body, err := d.blobs.Open(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return platform.FileContent{}, api.ErrNotFound
	}
	if err != nil {
		return platform.FileContent{}, fmt.Errorf("purchasing: open invoice %s: %w", id, err)
	}
	return platform.FileContent{Body: body, ContentType: row.ContentType, Size: size}, nil
}

// editable reports whether a scan can still be reviewed, converted or discarded.
func editable(status string) bool { return status == api.InvoiceReady || status == api.InvoiceFailed }

// ReviewInvoice implements api.InvoiceScans: it replaces the working copy (supplier, number, date, lines). Nothing
// outside the scan changes.
func (s *Service) ReviewInvoice(ctx context.Context, businessID, id uuid.UUID, in api.InvoiceReview) (api.InvoiceScan, error) {
	if len(in.Lines) > api.MaxLines {
		return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Satu faktur paling banyak %d baris.", api.MaxLines)
	}
	supplierText, ok1 := textOK(in.SupplierText, 200)
	invoiceNo, ok2 := textOK(in.InvoiceNo, 60)
	if !ok1 || !ok2 {
		return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Nama supplier paling banyak 200 karakter dan nomor faktur 60.")
	}
	lines := make([]scanLine, 0, len(in.Lines))
	seen := map[uuid.UUID]bool{}
	for i, l := range in.Lines {
		name, ok := textOK(l.Name, 200)
		if !ok || name == "" {
			return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Baris %d: nama wajib, paling banyak 200 karakter.", i+1)
		}
		qty, err := parseQty(l.Qty)
		if err != nil {
			return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Baris %d: %s.", i+1, err.Error())
		}
		unit, ok := textOK(l.Unit, 30)
		if !ok {
			return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Baris %d: satuan paling banyak 30 karakter.", i+1)
		}
		if l.UnitCost < 0 || l.UnitCost > api.MaxUnitCost {
			return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Baris %d: harga satuan harus antara 0 dan %d.", i+1, api.MaxUnitCost)
		}
		sl := scanLine{ID: l.ID, Name: name, Qty: formatQty(qty), Unit: unit, UnitCost: l.UnitCost, Skip: l.Skip}
		if sl.ID == uuid.Nil {
			sl.ID = uuid.Must(uuid.NewV7())
		}
		if seen[sl.ID] {
			return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Baris %d: id baris dobel.", i+1)
		}
		seen[sl.ID] = true
		if l.ItemID != uuid.Nil {
			if l.Kind != api.KindVariant && l.Kind != api.KindIngredient {
				return api.InvoiceScan{}, api.ErrInvoiceInvalid.WithDetail("Baris %d: jenis barang harus variant atau ingredient.", i+1)
			}
			id := l.ItemID
			sl.Kind, sl.ItemID = l.Kind, &id
		}
		lines = append(lines, sl)
	}
	linesJSON, err := json.Marshal(lines)
	if err != nil {
		return api.InvoiceScan{}, fmt.Errorf("purchasing: invoice lines: %w", err)
	}
	var out api.InvoiceScan
	err = s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		row, err := lockScan(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		if !editable(row.Status) {
			return api.ErrInvoiceNotReady
		}
		if in.SupplierID.Valid {
			sup, err := q.GetSupplier(ctx, store.GetSupplierParams{BusinessID: businessID, ID: in.SupplierID.UUID})
			if errors.Is(err, pgx.ErrNoRows) {
				return api.ErrInvoiceInvalid.WithDetail("Supplier tidak ditemukan.")
			}
			if err != nil {
				return fmt.Errorf("purchasing: supplier %s: %w", in.SupplierID.UUID, err)
			}
			if sup.ArchivedAt != nil {
				return api.ErrSupplierArchived
			}
		}
		if err := q.UpdateInvoiceReview(ctx, store.UpdateInvoiceReviewParams{
			BusinessID: businessID, ID: id, SupplierID: in.SupplierID, SupplierText: text(supplierText), InvoiceNo: text(invoiceNo),
			InvoiceDate: in.InvoiceDate, Lines: linesJSON,
		}); err != nil {
			return fmt.Errorf("purchasing: review invoice %s: %w", id, err)
		}
		row, err = q.GetInvoiceScan(ctx, store.GetInvoiceScanParams{BusinessID: businessID, ID: id})
		if err != nil {
			return fmt.Errorf("purchasing: invoice scan %s: %w", id, err)
		}
		out, err = s.scanOf(ctx, q, businessID, row)
		return err
	})
	return out, err
}

func lockScan(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (store.PurchasingInvoiceScan, error) {
	row, err := q.GetInvoiceScanForUpdate(ctx, store.GetInvoiceScanForUpdateParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, api.ErrNotFound
	}
	if err != nil {
		return row, fmt.Errorf("purchasing: lock invoice scan %s: %w", id, err)
	}
	return row, nil
}

// ConvertInvoice implements api.InvoiceScans: the one step that makes a document, and that document is a draft
// purchase order. It receives nothing and writes no stock; the owner places and receives it like any other.
func (s *Service) ConvertInvoice(ctx context.Context, businessID, id uuid.UUID, in api.InvoiceConvert, outlets []uuid.UUID, by api.Actor) (api.InvoiceScan, api.Order, error) {
	if in.OrderID == uuid.Nil {
		return api.InvoiceScan{}, api.Order{}, api.ErrInvalidOrder.WithDetail("id wajib.")
	}
	var (
		out   api.InvoiceScan
		order api.Order
	)
	err := s.write(ctx, businessID, func(tx pgx.Tx, q *store.Queries, keys map[string]bool) error {
		row, err := lockScan(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		if row.Status == api.InvoiceConverted && row.OrderID.Valid && row.OrderID.UUID == in.OrderID {
			// The same request again: the order it made is the answer.
			if order, err = loadOrder(ctx, q, businessID, in.OrderID, outlets); err != nil {
				return err
			}
			out, err = s.scanOf(ctx, q, businessID, row)
			return err
		}
		if !editable(row.Status) {
			return api.ErrInvoiceNotReady
		}
		if !row.SupplierID.Valid {
			return api.ErrInvoiceInvalid.WithDetail("Pilih supplier faktur ini dulu.")
		}
		var lines []scanLine
		if err := json.Unmarshal(row.Lines, &lines); err != nil {
			return fmt.Errorf("purchasing: invoice %s lines: %w", id, err)
		}
		input := api.OrderInput{ID: in.OrderID, SupplierID: row.SupplierID.UUID, OutletID: in.OutletID, ExpectedDate: in.ExpectedDate, Note: in.Note}
		if strings.TrimSpace(input.Note) == "" {
			input.Note = "Dari faktur foto"
			if row.InvoiceNo.String != "" {
				input.Note = "Dari faktur " + row.InvoiceNo.String
			}
			if row.Provider == invoiceai.CodeMock {
				input.Note = trimTo(input.Note+" (mode uji)", 200)
			}
		}
		for i, l := range lines {
			if l.Skip {
				continue
			}
			if l.ItemID == nil {
				return api.ErrInvoiceUnmapped.WithDetail("Baris %d (%s) belum dipetakan ke barang. Pilih barangnya atau tandai dilewati.", i+1, l.Name)
			}
			input.Lines = append(input.Lines, api.LineInput{ID: l.ID, Kind: l.Kind, ItemID: *l.ItemID, Qty: l.Qty, UnitCost: l.UnitCost})
		}
		if len(input.Lines) == 0 {
			return api.ErrOrderEmpty
		}
		// An id that already names an order is never taken over by the scan.
		if _, err := lockOrder(ctx, q, businessID, in.OrderID, nil); err == nil {
			return api.ErrOrderIDTaken
		} else if !errors.Is(err, api.ErrNotFound) {
			return err
		}
		if order, err = s.createOrderTx(ctx, tx, q, keys, businessID, input, outlets, by); err != nil {
			return err
		}
		if err := q.MarkInvoiceConverted(ctx, store.MarkInvoiceConvertedParams{
			BusinessID: businessID, ID: id, OrderID: nullID(in.OrderID), SupplierID: row.SupplierID,
		}); err != nil {
			return fmt.Errorf("purchasing: mark invoice %s converted: %w", id, err)
		}
		row, err = q.GetInvoiceScan(ctx, store.GetInvoiceScanParams{BusinessID: businessID, ID: id})
		if err != nil {
			return fmt.Errorf("purchasing: invoice scan %s: %w", id, err)
		}
		out, err = s.scanOf(ctx, q, businessID, row)
		return err
	})
	if err != nil {
		return api.InvoiceScan{}, api.Order{}, err
	}
	return out, order, nil
}

// DiscardInvoice implements api.InvoiceScans. The scan and its file stay (nothing is deleted); it just leaves the list
// of work to do.
func (s *Service) DiscardInvoice(ctx context.Context, businessID, id uuid.UUID) (api.InvoiceScan, error) {
	var out api.InvoiceScan
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		row, err := lockScan(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		if row.Status == api.InvoiceDiscarded {
			out, err = s.scanOf(ctx, q, businessID, row)
			return err
		}
		if !editable(row.Status) {
			return api.ErrInvoiceNotReady
		}
		if err := q.MarkInvoiceDiscarded(ctx, store.MarkInvoiceDiscardedParams{BusinessID: businessID, ID: id}); err != nil {
			return fmt.Errorf("purchasing: discard invoice %s: %w", id, err)
		}
		row, err = q.GetInvoiceScan(ctx, store.GetInvoiceScanParams{BusinessID: businessID, ID: id})
		if err != nil {
			return fmt.Errorf("purchasing: invoice scan %s: %w", id, err)
		}
		out, err = s.scanOf(ctx, q, businessID, row)
		return err
	})
	return out, err
}
