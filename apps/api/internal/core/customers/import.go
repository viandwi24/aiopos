package customers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/customers/api"
	"pos/api/internal/core/customers/store"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/sheetfile"
)

// Customer import (PAR-04). The whole file is checked and applied in one transaction:
//
//   - A row whose phone (normalised like customer.upsert) is held by a customer already, archived or
//     not, is that customer. A row without a phone is the customer without a phone that has the same
//     name (case ignored). Such a row is skipped, or with on_existing=update has the cells it filled
//     applied (name, note, limit); an archived customer stays archived (the file has no status column). That makes a second import
//     of the same file harmless.
//   - Anything else is a new customer.
//   - A phone twice in the file, or a name twice among the rows without a phone, is refused on the
//     second row.
//   - Kasbon is never touched: an import cannot create, change or settle one.
//
// all_or_nothing writes nothing when any row is wrong; valid_only writes the good rows. A dry run
// reports what would happen and writes nothing.

type importLine struct {
	num   int
	name  string
	phone string // normalised, "" for none
	note  *string
	limit *int64
	bad   bool

	action   string
	existing *store.CustomersByPhonesRow // the customer the row is (nil: new)
	id       uuid.UUID
}

type importer struct{ res *api.ImportResult }

func (im *importer) fail(l *importLine, column, code, msg string) {
	l.bad = true
	im.res.Errors = append(im.res.Errors, api.ImportRowError{Row: l.num, Column: column, Code: code, Message: msg})
}

// parseLine checks one row on its own (no database).
func (im *importer) parseLine(r sheetfile.Row, mayLimit bool) *importLine {
	l := &importLine{num: r.Num}
	c := r.Cells
	if v := c[colName]; v == "" {
		im.fail(l, colName, "required", "Wajib diisi.")
	} else if name, ok := cleanName(v); !ok {
		im.fail(l, colName, "too_long", "Paling panjang "+strconv.Itoa(api.MaxNameLen)+" karakter.")
	} else {
		l.name = name
	}
	if v := c[colPhone]; v != "" {
		if p, ok := importPhone(v); ok {
			l.phone = p
		} else {
			im.fail(l, colPhone, "invalid_phone", "Bukan nomor HP. Contoh yang benar: 0812 3456 7890 atau +62 812 3456 7890.")
		}
	}
	if v := c[colNote]; v != "" {
		if utf8.RuneCountInString(v) > api.MaxNoteLen {
			im.fail(l, colNote, "too_long", "Paling panjang "+strconv.Itoa(api.MaxNoteLen)+" karakter.")
		} else {
			l.note = &v
		}
	}
	if v := c[colLimit]; v != "" {
		switch p, ok := sheetfile.ParseRupiah(v); {
		case !ok:
			im.fail(l, colLimit, "not_rupiah", "Harus angka rupiah bulat, contoh 500000 atau 500.000.")
		case p > api.MaxMoney:
			im.fail(l, colLimit, "out_of_range", "Di luar batas yang wajar.")
		case !mayLimit:
			im.fail(l, colLimit, "limit_forbidden", "Akun ini tidak boleh mengatur batas kasbon. Kosongkan kolom ini.")
		default:
			l.limit = &p
		}
	}
	return l
}

// changed reports whether an update row would change the customer it matched.
func (l *importLine) changed(name string, note pgtype.Text, limit pgtype.Int8) bool {
	switch {
	case l.name != "" && l.name != name:
		return true
	case l.note != nil && (!note.Valid || note.String != strings.TrimSpace(*l.note)):
		return true
	case l.limit != nil && (!limit.Valid || limit.Int64 != *l.limit):
		return true
	}
	return false
}

// ImportCustomers implements api.Transfer.
func (s *Service) ImportCustomers(ctx context.Context, businessID uuid.UUID, in api.ImportRequest, by api.Actor) (api.ImportResult, error) {
	mode := in.Mode
	if mode == "" {
		mode = api.ImportModeAllOrNothing
	}
	if mode != api.ImportModeAllOrNothing && mode != api.ImportModeValidOnly {
		return api.ImportResult{}, badRequest("mode: pilih all_or_nothing atau valid_only.")
	}
	onExisting := in.OnExisting
	if onExisting == "" {
		onExisting = api.ImportExistingSkip
	}
	if onExisting != api.ImportExistingSkip && onExisting != api.ImportExistingUpdate {
		return api.ImportResult{}, badRequest("on_existing: pilih skip atau update.")
	}
	fileName := strings.TrimSpace(in.FileName)
	if r := []rune(fileName); len(r) > api.MaxImportFileNameLen {
		fileName = string(r[:api.MaxImportFileNameLen])
	}
	rows, err := readImportFile(in.Data)
	if err != nil {
		return api.ImportResult{}, err
	}
	res := api.ImportResult{DryRun: in.DryRun, Mode: mode, TotalRows: len(rows), Errors: []api.ImportRowError{}, Rows: []api.ImportRow{}}
	im := &importer{res: &res}

	// 1. Each row on its own, then rows against each other.
	lines := make([]*importLine, 0, len(rows))
	mayLimit := by.Perms.Has(auth.ReceivableOverLimit)
	for _, r := range rows {
		lines = append(lines, im.parseLine(r, mayLimit))
	}
	firstPhone, firstName := map[string]int{}, map[string]int{}
	for _, l := range lines {
		if l.name == "" {
			continue
		}
		if l.phone != "" {
			if first, ok := firstPhone[l.phone]; ok {
				im.fail(l, colPhone, "duplicate_in_file", "Nomor HP sama dengan baris "+strconv.Itoa(first)+".")
				continue
			}
			firstPhone[l.phone] = l.num
			continue
		}
		k := strings.ToLower(l.name)
		if first, ok := firstName[k]; ok {
			im.fail(l, colName, "duplicate_in_file", "Nama sama dengan baris "+strconv.Itoa(first)+", dan keduanya tanpa nomor HP. Isi nomor HP agar bisa dibedakan.")
			continue
		}
		firstName[k] = l.num
	}

	var out api.ImportResult
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)

		// 2. Against the customers the business has.
		phones := make([]string, 0, len(firstPhone))
		for _, l := range lines {
			if l.phone != "" && !l.bad {
				phones = append(phones, l.phone)
			}
		}
		names := make([]string, 0, len(firstName))
		for _, l := range lines {
			if l.phone == "" && l.name != "" && !l.bad {
				names = append(names, strings.ToLower(l.name))
			}
		}
		byPhone := map[string]store.CustomersByPhonesRow{}
		if len(phones) > 0 {
			known, err := q.CustomersByPhones(ctx, store.CustomersByPhonesParams{BusinessID: businessID, Phones: phones})
			if err != nil {
				return err
			}
			for _, c := range known {
				byPhone[c.Phone.String] = c
			}
		}
		byName := map[string]store.CustomersByPhonesRow{}
		if len(names) > 0 {
			known, err := q.CustomersWithoutPhoneByNames(ctx, store.CustomersWithoutPhoneByNamesParams{BusinessID: businessID, Names: names})
			if err != nil {
				return err
			}
			for _, c := range known {
				k := strings.ToLower(c.Name)
				if _, dup := byName[k]; !dup {
					byName[k] = store.CustomersByPhonesRow{ID: c.ID, Name: c.Name, Note: c.Note, ReceivableLimit: c.ReceivableLimit, FieldAt: c.FieldAt, ArchivedAt: c.ArchivedAt}
				}
			}
		}
		for _, l := range lines {
			if l.bad {
				continue
			}
			var c store.CustomersByPhonesRow
			var ok bool
			if l.phone != "" {
				c, ok = byPhone[l.phone]
			} else {
				c, ok = byName[strings.ToLower(l.name)]
			}
			if !ok {
				l.action = api.ImportCreate
				continue
			}
			l.existing, l.id = &c, c.ID
			l.action = api.ImportSkip
			if onExisting == api.ImportExistingUpdate && l.changed(c.Name, c.Note, c.ReceivableLimit) {
				l.action = api.ImportUpdate
			}
		}

		// 3. The report.
		for _, l := range lines {
			if l.bad {
				l.action = api.ImportError
			}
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
		hasErrors := len(res.Errors) > 0
		if in.DryRun || (hasErrors && mode == api.ImportModeAllOrNothing) || res.Created+res.Updated == 0 {
			fillRows(&res, lines)
			out = res
			return nil
		}

		// 4. Write.
		now := s.now().UTC()
		for _, l := range lines {
			switch l.action {
			case api.ImportCreate:
				l.id = uuid.Must(uuid.NewV7())
				ft := fieldTimes{"name": now, "phone": now, "note": now}
				n, err := q.InsertCustomer(ctx, store.InsertCustomerParams{
					ID: l.id, BusinessID: businessID, Name: l.name, Phone: pgtype.Text{String: l.phone, Valid: l.phone != ""},
					Note: noteText(l.note), ReceivableLimit: limitInt(l.limit), FieldAt: ft.json(),
					CreatedBy: nullUUID(by.MembershipID), CreatedAt: now,
				})
				if err != nil {
					return err
				}
				if n == 0 {
					return errors.New("customer import: generated id already used")
				}
				if err := api.Changed(ctx, tx, businessID, api.EntityCustomer, l.id, "upsert"); err != nil {
					return err
				}
			case api.ImportUpdate:
				cur, err := q.LockCustomer(ctx, store.LockCustomerParams{BusinessID: businessID, ID: l.id})
				if err != nil {
					return err
				}
				ft := readFieldTimes(cur.FieldAt)
				upd := store.UpdateCustomerParams{
					Name: cur.Name, Phone: cur.Phone, Note: cur.Note, ReceivableLimit: cur.ReceivableLimit,
					PhoneConflict: cur.PhoneConflict, ArchivedAt: cur.ArchivedAt, BusinessID: businessID, ID: l.id,
				}
				if l.name != "" {
					upd.Name, ft["name"] = l.name, now
				}
				if l.note != nil {
					upd.Note, ft["note"] = noteText(l.note), now
				}
				if l.limit != nil {
					upd.ReceivableLimit = limitInt(l.limit)
				}
				upd.FieldAt = ft.json()
				if err := q.UpdateCustomer(ctx, upd); err != nil {
					return err
				}
				if err := api.Changed(ctx, tx, businessID, api.EntityCustomer, l.id, "upsert"); err != nil {
					return err
				}
			}
		}
		importID := uuid.Must(uuid.NewV7())
		sum := sha256.Sum256(in.Data)
		if err := q.InsertCustomerImport(ctx, store.InsertCustomerImportParams{
			ID: importID, BusinessID: businessID, FileName: fileName, FileSha256: hex.EncodeToString(sum[:]), Mode: mode,
			OnExisting: onExisting, TotalRows: int32(res.TotalRows), CreatedCount: int32(res.Created),
			UpdatedCount: int32(res.Updated), SkippedCount: int32(res.Skipped), ErrorCount: int32(len(res.Errors)),
			CreatedBy: nullUUID(by.MembershipID),
		}); err != nil {
			return err
		}
		if err := s.audit(ctx, q, businessID, by, AuditCustomersImported, "customer_import", importID, map[string]any{
			"created": res.Created, "updated": res.Updated, "skipped": res.Skipped, "errors": len(res.Errors),
		}); err != nil {
			return err
		}
		res.ImportID, res.Committed = &importID, true
		fillRows(&res, lines)
		out = res
		return nil
	})
	return out, err
}

func noteText(n *string) pgtype.Text {
	if n == nil {
		return pgtype.Text{}
	}
	t := strings.TrimSpace(*n)
	return pgtype.Text{String: t, Valid: t != ""}
}

func limitInt(n *int64) pgtype.Int8 {
	if n == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *n, Valid: true}
}

func fillRows(res *api.ImportResult, lines []*importLine) {
	for _, l := range lines {
		r := api.ImportRow{Row: l.num, Action: l.action, Name: l.name, Phone: l.phone}
		if l.id != uuid.Nil {
			id := l.id
			r.CustomerID = &id
		}
		res.Rows = append(res.Rows, r)
	}
}

// ImportTemplate implements api.Transfer.
func (s *Service) ImportTemplate(format string) (api.File, error) { return importTemplate(format) }

// ExportCustomers implements api.Transfer. The file holds what the admin list shows (name, phone,
// note, limit, kasbon still owed) and nothing internal. Phone numbers are personal data, so an export
// leaves an audit entry.
func (s *Service) ExportCustomers(ctx context.Context, businessID uuid.UUID, format string, includeArchived bool, by api.Actor) (api.File, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.File{}, badRequest("format: pilih xlsx atau csv.")
	}
	var f api.File
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		rows, err := q.ExportCustomers(ctx, store.ExportCustomersParams{BusinessID: businessID, IncludeArchived: includeArchived})
		if err != nil {
			return err
		}
		t := sheetfile.Table{Title: "Pelanggan", Headers: append(append([]string{}, importColumns...), "sisa kasbon", "status")}
		for _, r := range rows {
			status := "aktif"
			if r.ArchivedAt != nil {
				status = "diarsipkan"
			}
			t.Rows = append(t.Rows, []any{r.Name, cellStr(r.Phone), cellStr(r.Note), cellInt(r.ReceivableLimit), r.Outstanding, status})
		}
		var data []byte
		var ctype string
		if format == "csv" {
			data, err = sheetfile.CSV(t)
			ctype = "text/csv; charset=utf-8"
		} else {
			data, err = sheetfile.XLSX(t)
			ctype = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		}
		if err != nil {
			return err
		}
		day, err := s.today(ctx, q, businessID)
		if err != nil {
			return err
		}
		f = api.File{Data: data, ContentType: ctype, FileName: exportFileName(day, format)}
		return s.audit(ctx, q, businessID, by, AuditCustomersExported, "customer", uuid.Nil, map[string]any{"rows": len(rows), "format": format})
	})
	return f, err
}

func cellStr(t pgtype.Text) any {
	if !t.Valid {
		return nil
	}
	return t.String
}

func cellInt(v pgtype.Int8) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}
