package purchasing

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
	"pos/api/internal/platform/sheetfile"
)

// Supplier import and export (PAR-13), xlsx and csv through platform/sheetfile. A row is a supplier by name (case
// ignored). A name that exists, live or archived, is skipped, or with on_existing=update has the cells the row
// filled applied (a live supplier only; the file has no status column, so an archived one stays archived). That
// makes importing the same file twice harmless. The file is checked and applied in one transaction.

const (
	colName    = "nama"
	colContact = "kontak"
	colPhone   = "telepon"
	colAddress = "alamat"
	colNote    = "catatan"
	colTerm    = "tempo bayar (hari)"
)

var importColumns = []string{colName, colContact, colPhone, colAddress, colNote, colTerm}

// headerAliases maps a normalised header to its column, so a file typed by hand or from another app still reads.
var headerAliases = map[string]string{
	"nama": colName, "nama supplier": colName, "supplier": colName, "pemasok": colName, "name": colName, "supplier name": colName,
	"kontak": colContact, "nama kontak": colContact, "contact": colContact, "pic": colContact,
	"telepon": colPhone, "no telepon": colPhone, "no. telepon": colPhone, "nomor telepon": colPhone, "telp": colPhone, "no telp": colPhone,
	"nomor hp": colPhone, "no hp": colPhone, "no. hp": colPhone, "hp": colPhone, "phone": colPhone, "phone number": colPhone,
	"alamat": colAddress, "address": colAddress,
	"catatan": colNote, "keterangan": colNote, "note": colNote, "notes": colNote,
	"tempo bayar (hari)": colTerm, "tempo bayar": colTerm, "tempo": colTerm, "tempo hari": colTerm, "termin": colTerm, "term days": colTerm,
	"term": colTerm, "jatuh tempo": colTerm,
}

var templateExample = []any{"CV Sumber Rejeki", "Pak Budi", "081234567890", "Jl. Pasar Baru 12", "Kirim tiap Senin", int64(14)}

var templateNotes = [][]any{
	{"Isi mulai baris 2 di lembar \"Supplier\"; hapus baris contoh."},
	{"nama: wajib, paling panjang 80 karakter. Nama yang sudah ada dilewati (atau diperbarui bila Anda memilih memperbarui)."},
	{"kontak: boleh kosong, paling panjang 80 karakter. telepon: boleh kosong, paling panjang 30 karakter."},
	{"alamat dan catatan: boleh kosong, paling panjang 200 karakter."},
	{"tempo bayar (hari): boleh kosong, bilangan bulat 0 sampai 365; kosong dianggap 0 (bayar langsung)."},
	{"Impor tidak mengubah pembelian, tagihan, atau hutang yang sudah ada."},
}

func fileErr(format string, args ...any) error { return api.ErrImportFile.WithDetail(format, args...) }

type importLine struct {
	num     int
	name    string
	contact *string
	phone   *string
	address *string
	note    *string
	term    *int32
	bad     bool

	action   string
	existing *store.PurchaseSupplier
	id       uuid.UUID
}

type importer struct{ res *api.ImportResult }

func (im *importer) fail(l *importLine, column, code, msg string) {
	l.bad = true
	im.res.Errors = append(im.res.Errors, api.ImportRowError{Row: l.num, Column: column, Code: code, Message: msg})
}

func (im *importer) text(l *importLine, r sheetfile.Row, col string, max int) *string {
	v := strings.TrimSpace(r.Cells[col])
	if v == "" {
		return nil
	}
	if utf8.RuneCountInString(v) > max {
		im.fail(l, col, "too_long", "Paling panjang "+strconv.Itoa(max)+" karakter.")
		return nil
	}
	return &v
}

// parseLine checks one row on its own (no database).
func (im *importer) parseLine(r sheetfile.Row) *importLine {
	l := &importLine{num: r.Num}
	if v := strings.TrimSpace(r.Cells[colName]); v == "" {
		im.fail(l, colName, "required", "Wajib diisi.")
	} else if utf8.RuneCountInString(v) > 80 {
		im.fail(l, colName, "too_long", "Paling panjang 80 karakter.")
	} else {
		l.name = v
	}
	l.contact = im.text(l, r, colContact, 80)
	l.phone = im.text(l, r, colPhone, 30)
	l.address = im.text(l, r, colAddress, 200)
	l.note = im.text(l, r, colNote, 200)
	if v := strings.TrimSpace(r.Cells[colTerm]); v != "" {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(v), " hari"))
		if err != nil || n < 0 || n > 365 {
			im.fail(l, colTerm, "invalid_number", "Isi bilangan bulat 0 sampai 365.")
		} else {
			t := int32(n)
			l.term = &t
		}
	}
	return l
}

// changed says whether applying the row to the supplier would change anything.
func (l *importLine) changed(s store.PurchaseSupplier) bool {
	diff := func(v *string, cur pgtype.Text) bool { return v != nil && (!cur.Valid || cur.String != *v) }
	return (l.name != "" && l.name != s.Name) || diff(l.contact, s.Contact) || diff(l.phone, s.Phone) ||
		diff(l.address, s.Address) || diff(l.note, s.Note) || (l.term != nil && *l.term != s.TermDays)
}

func ptrText(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}

// ImportSuppliers implements api.Advanced.
func (s *Service) ImportSuppliers(ctx context.Context, businessID uuid.UUID, in api.ImportRequest, by api.Actor) (api.ImportResult, error) {
	mode := in.Mode
	if mode == "" {
		mode = api.ImportModeAllOrNothing
	}
	if mode != api.ImportModeAllOrNothing && mode != api.ImportModeValidOnly {
		return api.ImportResult{}, api.ErrImportFile.WithDetail("mode: pilih all_or_nothing atau valid_only.")
	}
	onExisting := in.OnExisting
	if onExisting == "" {
		onExisting = api.ImportExistingSkip
	}
	if onExisting != api.ImportExistingSkip && onExisting != api.ImportExistingUpdate {
		return api.ImportResult{}, api.ErrImportFile.WithDetail("on_existing: pilih skip atau update.")
	}
	rows, err := sheetfile.Read(in.Data, sheetfile.Options{
		Aliases: headerAliases, Required: []string{colName}, MaxRows: api.MaxImportRows, Invalid: fileErr, TooMany: api.ErrImportTooMany,
	})
	if err != nil {
		return api.ImportResult{}, err
	}
	res := api.ImportResult{DryRun: in.DryRun, Mode: mode, TotalRows: len(rows), Errors: []api.ImportRowError{}, Rows: []api.ImportRow{}}
	im := &importer{res: &res}

	lines := make([]*importLine, 0, len(rows))
	first := map[string]int{}
	for _, r := range rows {
		l := im.parseLine(r)
		if l.name != "" {
			k := strings.ToLower(l.name)
			if n, dup := first[k]; dup {
				im.fail(l, colName, "duplicate_in_file", "Nama sama dengan baris "+strconv.Itoa(n)+".")
			} else {
				first[k] = l.num
			}
		}
		lines = append(lines, l)
	}

	var out api.ImportResult
	err = s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		names := make([]string, 0, len(first))
		for k := range first {
			names = append(names, k)
		}
		known := map[string]store.PurchaseSupplier{}
		if len(names) > 0 {
			found, err := q.SuppliersByNames(ctx, store.SuppliersByNamesParams{BusinessID: businessID, Names: names})
			if err != nil {
				return fmt.Errorf("purchasing: suppliers by names: %w", err)
			}
			for _, f := range found {
				if _, ok := known[strings.ToLower(f.Name)]; !ok { // a live one comes first
					known[strings.ToLower(f.Name)] = f
				}
			}
		}
		for _, l := range lines {
			if l.bad {
				l.action = api.ImportError
				continue
			}
			sup, ok := known[strings.ToLower(l.name)]
			if !ok {
				l.action = api.ImportCreate
				continue
			}
			l.existing, l.id = &sup, sup.ID
			l.action = api.ImportSkip
			if onExisting == api.ImportExistingUpdate && sup.ArchivedAt == nil && l.changed(sup) {
				l.action = api.ImportUpdate
			}
		}
		for _, l := range lines {
			switch l.action {
			case api.ImportCreate:
				res.Created++
			case api.ImportUpdate:
				res.Updated++
			case api.ImportSkip:
				res.Skipped++
			}
			if !l.bad {
				res.ValidRows++
			}
		}
		if in.DryRun || (len(res.Errors) > 0 && mode == api.ImportModeAllOrNothing) || res.Created+res.Updated == 0 {
			fillImportRows(&res, lines)
			out = res
			return nil
		}
		for _, l := range lines {
			switch l.action {
			case api.ImportCreate:
				l.id = uuid.Must(uuid.NewV7())
				term := int32(0)
				if l.term != nil {
					term = *l.term
				}
				if _, err := q.InsertSupplier(ctx, store.InsertSupplierParams{
					ID: l.id, BusinessID: businessID, Name: l.name, Contact: ptrText(l.contact), Phone: ptrText(l.phone),
					Address: ptrText(l.address), Note: ptrText(l.note), TermDays: term,
				}); err != nil {
					return fmt.Errorf("purchasing: import supplier %q: %w", l.name, err)
				}
			case api.ImportUpdate:
				arg := store.UpdateSupplierParams{BusinessID: businessID, ID: l.id}
				if l.contact != nil {
					arg.Contact = ptrText(l.contact)
				}
				if l.phone != nil {
					arg.Phone = ptrText(l.phone)
				}
				if l.address != nil {
					arg.Address = ptrText(l.address)
				}
				if l.note != nil {
					arg.Note = ptrText(l.note)
				}
				if l.term != nil {
					arg.TermDays = pgtype.Int4{Int32: *l.term, Valid: true}
				}
				if _, err := q.UpdateSupplier(ctx, arg); err != nil {
					return fmt.Errorf("purchasing: import update supplier %s: %w", l.id, err)
				}
			}
		}
		res.Committed = true
		fillImportRows(&res, lines)
		out = res
		return audit(ctx, q, businessID, by, "purchasing.suppliers_imported", uuid.Nil, map[string]any{
			"file": in.FileName, "created": res.Created, "updated": res.Updated, "skipped": res.Skipped, "mode": mode, "on_existing": onExisting,
		})
	})
	return out, err
}

func fillImportRows(res *api.ImportResult, lines []*importLine) {
	for _, l := range lines {
		r := api.ImportRow{Row: l.num, Action: l.action, Name: l.name}
		if l.id != uuid.Nil {
			id := l.id
			r.SupplierID = &id
		}
		res.Rows = append(res.Rows, r)
	}
}

const (
	xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	csvType  = "text/csv; charset=utf-8"
)

// ImportTemplate implements api.Advanced.
func (s *Service) ImportTemplate(format string) (api.File, error) {
	t := sheetfile.Table{Title: "Supplier", Headers: importColumns, Rows: [][]any{templateExample}}
	switch format {
	case "", "xlsx":
		notes := sheetfile.Table{Title: "Petunjuk", Headers: []string{"Petunjuk"}, Rows: templateNotes}
		data, err := sheetfile.XLSX(t, notes)
		return api.File{Data: data, ContentType: xlsxType, FileName: "templat-impor-supplier.xlsx"}, err
	case "csv":
		data, err := sheetfile.CSV(t)
		return api.File{Data: data, ContentType: csvType, FileName: "templat-impor-supplier.csv"}, err
	}
	return api.File{}, api.ErrInvalidFormat
}

func encode(format string, tables ...sheetfile.Table) (data []byte, ctype string, err error) {
	switch format {
	case "csv":
		data, err = sheetfile.CSV(tables...)
		return data, csvType, err
	case "", "xlsx":
		data, err = sheetfile.XLSX(tables...)
		return data, xlsxType, err
	}
	return nil, "", api.ErrInvalidFormat
}

func cellText(t pgtype.Text) any {
	if !t.Valid {
		return nil
	}
	return t.String
}

// ExportSuppliers implements api.Advanced: what the supplier list shows, with what is still owed. Names and phone
// numbers of suppliers are business data, so an export leaves an audit entry.
func (s *Service) ExportSuppliers(ctx context.Context, businessID uuid.UUID, format string, includeArchived bool, by api.Actor) (api.File, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.File{}, api.ErrInvalidFormat
	}
	var f api.File
	err := s.write(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		rows, err := q.ListSuppliers(ctx, store.ListSuppliersParams{BusinessID: businessID, IncludeArchived: includeArchived, Today: today})
		if err != nil {
			return fmt.Errorf("purchasing: list suppliers: %w", err)
		}
		t := sheetfile.Table{Title: "Supplier", Headers: append(append([]string{}, importColumns...), "hutang berjalan", "lewat jatuh tempo", "status")}
		for _, r := range rows {
			status := "aktif"
			if r.ArchivedAt != nil {
				status = "diarsipkan"
			}
			t.Rows = append(t.Rows, []any{r.Name, cellText(r.Contact), cellText(r.Phone), cellText(r.Address), cellText(r.Note),
				int64(r.TermDays), r.Outstanding, r.Overdue, status})
		}
		data, ctype, err := encode(format, t)
		if err != nil {
			return err
		}
		f = api.File{Data: data, ContentType: ctype, FileName: "supplier-" + today.Format("2006-01-02") + "." + format}
		return audit(ctx, q, businessID, by, "purchasing.suppliers_exported", uuid.Nil, map[string]any{"rows": len(rows), "format": format})
	})
	return f, err
}
