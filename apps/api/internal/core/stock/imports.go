package stock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/sheetfile"
)

// Stock import (PAR-05, docs/specs/stock.md "Impor stok"). One file, one outlet, one transaction.
// A row gives a variant (SKU, or barcode when SKU is blank) and either "jumlah fisik" (the count on
// the shelf: the movement is that minus what the system holds when the import is saved) or
// "selisih" (the movement itself). Every variant that differs gets one adjustment movement
// (adjustment_in or adjustment_out, adjust reason correction) with ref_type stock_import and the
// import as ref_id. Rows that change nothing are skipped. Nothing is updated or deleted.

const (
	colSKU      = "sku"
	colBarcode  = "barcode"
	colPhysical = "jumlah fisik"
	colDelta    = "selisih"
	colNote     = "catatan"
)

var importColumns = []string{colSKU, colBarcode, colPhysical, colDelta, colNote}

var importAliases = map[string]string{
	"sku": colSKU, "kode": colSKU, "kode barang": colSKU,
	"barcode":      colBarcode,
	"jumlah fisik": colPhysical, "stok fisik": colPhysical, "fisik": colPhysical, "jumlah": colPhysical, "physical": colPhysical, "physical qty": colPhysical,
	"selisih": colDelta, "perubahan": colDelta, "delta": colDelta, "difference": colDelta,
	"catatan": colNote, "keterangan": colNote, "note": colNote,
}

func importFileErr(format string, args ...any) error {
	return api.ErrImportFile.WithDetail(format, args...)
}

var reDotThousands = regexp.MustCompile(`^-?\d{1,3}(\.\d{3})+$`)

// importQty reads a quantity as people type it. A comma is the decimal mark and dots group
// thousands (1.000,5); a value from .xlsx is a plain number with a dot as decimal mark. It returns
// thousandths.
func importQty(s string, raw bool) (int64, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if !raw {
		switch {
		case strings.Contains(s, ","):
			s = strings.ReplaceAll(s, ".", "")
			s = strings.Replace(s, ",", ".", 1)
		case reDotThousands.MatchString(s):
			s = strings.ReplaceAll(s, ".", "")
		}
	}
	v, err := parseQty(s)
	return v, err == nil
}

type importLine struct {
	row     int
	key     string
	physSet bool
	phys    int64
	delta   int64
	deltaOK bool
	note    string
	bad     bool

	action  string
	variant store.ImportVariantsRow
	before  int64
	diff    int64
}

// ImportAdjustments implements api.Service.
func (s *Service) ImportAdjustments(ctx context.Context, businessID uuid.UUID, in api.ImportRequest, by api.Actor) (api.ImportResult, error) {
	mode := in.Mode
	if mode == "" {
		mode = api.ImportAllOrNothing
	}
	if mode != api.ImportAllOrNothing && mode != api.ImportValidOnly {
		return api.ImportResult{}, invalid("mode harus all_or_nothing atau valid_only.")
	}
	if in.OutletID == uuid.Nil {
		return api.ImportResult{}, invalid("outlet_id wajib.")
	}
	rows, err := sheetfile.Read(in.Data, sheetfile.Options{
		Aliases: importAliases, MaxRows: api.MaxImportRows, Invalid: importFileErr, TooMany: api.ErrImportTooManyRows,
	})
	if err != nil {
		return api.ImportResult{}, err
	}
	var hasKey, hasQty bool
	for _, r := range rows {
		if _, ok := r.Cells[colSKU]; ok {
			hasKey = true
		}
		if _, ok := r.Cells[colBarcode]; ok {
			hasKey = true
		}
		if _, ok := r.Cells[colPhysical]; ok {
			hasQty = true
		}
		if _, ok := r.Cells[colDelta]; ok {
			hasQty = true
		}
	}
	if len(rows) > 0 && (!hasKey || !hasQty) {
		return api.ImportResult{}, importFileErr("Berkas harus punya kolom sku (atau barcode) dan jumlah fisik (atau selisih). Pakai templat dari halaman impor.")
	}

	res := api.ImportResult{DryRun: in.DryRun, Mode: mode, TotalRows: len(rows), Errors: []api.ImportRowError{}, Rows: []api.ImportRow{}}
	fail := func(l *importLine, column, code, msg string) {
		l.bad = true
		res.Errors = append(res.Errors, api.ImportRowError{Row: l.row, Column: column, Code: code, Message: msg})
	}

	lines := make([]*importLine, 0, len(rows))
	codes := make([]string, 0, len(rows))
	for _, r := range rows {
		l := &importLine{row: r.Num}
		lines = append(lines, l)
		c := r.Cells
		l.key = c[colSKU]
		if l.key == "" {
			l.key = c[colBarcode]
		}
		if l.key == "" {
			fail(l, colSKU, "required", "Isi SKU atau barcode.")
		} else if utf8.RuneCountInString(l.key) > 64 {
			fail(l, colSKU, "invalid", "Terlalu panjang.")
		} else {
			codes = append(codes, l.key)
		}
		phys, delta := c[colPhysical], c[colDelta]
		switch {
		case phys != "" && delta != "":
			fail(l, colPhysical, "ambiguous", "Isi jumlah fisik atau selisih, jangan keduanya.")
		case phys == "" && delta == "":
			fail(l, colPhysical, "required", "Isi jumlah fisik atau selisih.")
		case phys != "":
			v, ok := importQty(phys, r.Raw)
			if !ok || v < 0 {
				fail(l, colPhysical, "invalid", "Harus angka 0 atau lebih, paling banyak 3 angka di belakang koma.")
			} else {
				l.physSet, l.phys = true, v
			}
		default:
			v, ok := importQty(delta, r.Raw)
			if !ok {
				fail(l, colDelta, "invalid", "Harus angka (boleh negatif), paling banyak 3 angka di belakang koma.")
			} else {
				l.delta, l.deltaOK = v, true
			}
		}
		l.note = c[colNote]
		if utf8.RuneCountInString(l.note) > maxNoteLen {
			fail(l, colNote, "invalid", "Catatan paling panjang "+strconv.Itoa(maxNoteLen)+" karakter.")
		}
	}

	var out api.ImportResult
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: in.OutletID})
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", in.OutletID)
		}
		if !in.DryRun {
			if err := q.LockImportBalances(ctx, store.LockImportBalancesParams{BusinessID: businessID, OutletID: in.OutletID, Codes: codes}); err != nil {
				return err
			}
		}
		found, err := q.ImportVariants(ctx, store.ImportVariantsParams{BusinessID: businessID, OutletID: in.OutletID, Codes: codes})
		if err != nil {
			return err
		}
		bySKU := map[string]store.ImportVariantsRow{}
		byBarcode := map[string][]store.ImportVariantsRow{}
		for _, v := range found {
			bySKU[v.Sku] = v
			if v.Barcode != "" {
				byBarcode[v.Barcode] = append(byBarcode[v.Barcode], v)
			}
		}
		seen := map[uuid.UUID]int{}
		for _, l := range lines {
			if l.bad {
				continue
			}
			v, ok := bySKU[l.key]
			if !ok {
				switch cand := byBarcode[l.key]; len(cand) {
				case 0:
					fail(l, colSKU, "not_found", "SKU atau barcode tidak ditemukan.")
					continue
				case 1:
					v = cand[0]
				default:
					fail(l, colBarcode, "ambiguous_barcode", "Barcode dipakai lebih dari satu varian; pakai SKU.")
					continue
				}
			}
			switch {
			case v.Archived:
				fail(l, colSKU, "archived", "Produk atau varian ini sudah diarsipkan.")
				continue
			case !v.TrackStock:
				fail(l, colSKU, api.RejectNotTracked, "Stok produk ini tidak dilacak. Nyalakan lacak stok dulu.")
				continue
			}
			if first, dup := seen[v.ID]; dup {
				fail(l, colSKU, "duplicate_in_file", "Varian yang sama sudah ada di baris "+strconv.Itoa(first)+".")
				continue
			}
			seen[v.ID] = l.row
			before, err := parseQty(v.OnHand)
			if err != nil {
				return err
			}
			l.variant, l.before = v, before
			if l.physSet {
				l.diff = l.phys - before
			} else {
				l.diff = l.delta
			}
			if l.diff > maxQty*1000 || l.diff < -maxQty*1000 {
				fail(l, colPhysical, "out_of_range", "Terlalu besar.")
				continue
			}
			l.action = api.ImportSkip
			if l.diff != 0 {
				l.action = api.ImportAdjust
			}
		}
		for _, l := range lines {
			r := api.ImportRow{Row: l.row, Action: l.action}
			if l.bad {
				r.Action = api.ImportError
			} else {
				res.ValidRows++
				r.SKU, r.ProductName, r.VariantName = l.variant.Sku, l.variant.ProductName, l.variant.VariantName
				r.Before, r.Delta, r.After = formatQty(l.before), formatQty(l.diff), formatQty(l.before+l.diff)
				if l.action == api.ImportAdjust {
					res.Adjusted++
				} else {
					res.Skipped++
				}
			}
			res.Rows = append(res.Rows, r)
		}
		if in.DryRun || (len(res.Errors) > 0 && mode == api.ImportAllOrNothing) || res.Adjusted == 0 {
			out = res
			return nil
		}

		// A file with "selisih" rows adds on top of the stock, so the same file sent again (double click, retry)
		// would double it. Refuse the same file for the same outlet within 10 minutes.
		sum := sha256.Sum256(in.Data)
		hasDelta := false
		for _, l := range lines {
			if !l.bad && l.action == api.ImportAdjust && !l.physSet {
				hasDelta = true
			}
		}
		if hasDelta {
			seen, err := q.RecentStockImportSeen(ctx, store.RecentStockImportSeenParams{
				BusinessID: businessID, Action: AuditImported, FileSha256: hex.EncodeToString(sum[:]), OutletID: in.OutletID.String(),
			})
			if err != nil {
				return err
			}
			if seen {
				return apperr.ErrConflict.WithDetail("Berkas yang sama baru saja diimpor ke outlet ini. Tunggu 10 menit atau ubah isi berkasnya bila memang ingin mengimpor lagi.")
			}
		}
		importID := uuid.Must(uuid.NewV7())
		now := s.now()
		for _, l := range lines {
			if l.bad || l.action != api.ImportAdjust {
				continue
			}
			note := l.note
			if note == "" {
				note = "Impor stok"
			}
			wrote, err := record(ctx, tx, movement{
				ID: uuid.Must(uuid.NewV7()), BusinessID: businessID, OutletID: in.OutletID, VariantID: l.variant.ID, Qty: l.diff,
				Reason: ledgerReasonOf(l.diff), AdjustReason: api.AdjustCorrection, RefType: api.RefStockImport, RefID: importID,
				Note: note, CreatedBy: by.MembershipID, CreatedAt: now,
			})
			if err != nil {
				return err
			}
			if !wrote {
				return invalid("Gerakan stok tidak bisa ditulis untuk baris %d.", l.row)
			}
		}
		fileName := strings.TrimSpace(in.FileName)
		if r := []rune(fileName); len(r) > 200 {
			fileName = string(r[:200])
		}
		if err := audit(ctx, q, businessID, by, AuditImported, api.RefStockImport, importID, map[string]any{
			"outlet_id": in.OutletID, "adjusted": res.Adjusted, "skipped": res.Skipped, "errors": len(res.Errors),
			"file_name": fileName, "file_sha256": hex.EncodeToString(sum[:]), "mode": mode,
		}); err != nil {
			return err
		}
		res.ImportID, res.Committed = &importID, true
		out = res
		return nil
	})
	return out, err
}

// ImportTemplate implements api.Service.
func (s *Service) ImportTemplate(format string) ([]byte, string, string, error) {
	table := sheetfile.Table{Title: "Stok", Headers: importColumns, Rows: [][]any{{"ESTEH-L", nil, "48", nil, "Hitung ulang rak depan"}}}
	switch format {
	case "", "xlsx":
		data, err := sheetfile.XLSX(table)
		return data, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "templat-impor-stok.xlsx", err
	case "csv":
		data, err := sheetfile.CSV(table)
		return data, "text/csv; charset=utf-8", "templat-impor-stok.csv", err
	}
	return nil, "", "", invalid("format harus xlsx atau csv.")
}
