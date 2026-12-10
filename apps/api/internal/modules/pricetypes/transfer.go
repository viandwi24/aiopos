package pricetypes

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/pricetypes/api"
	"pos/api/internal/modules/pricetypes/store"
	"pos/api/internal/platform/sheetfile"
)

// Excel import and export of the price matrix and import of customer types (PAR-07). The whole file is
// checked first; a file with any wrong row writes nothing. A dry run writes nothing either.

const (
	xlsxType       = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	csvType        = "text/csv; charset=utf-8"
	clearMark      = "-"
	exportPageSize = 1000
	maxExportRows  = 50_000
)

func importFileErr(format string, args ...any) error {
	return api.ErrImportFile.WithDetail(format, args...)
}

func fileOpts(aliases map[string]string, required ...string) sheetfile.Options {
	return sheetfile.Options{
		Aliases: aliases, Required: required, MaxRows: api.MaxImportRows,
		Invalid: importFileErr, TooMany: api.ErrTooManyRows.WithDetail("Pisahkan berkas menjadi beberapa bagian, paling banyak %d baris tiap berkas.", api.MaxImportRows),
	}
}

func priceHeader(name string) string { return "harga:" + name }

// ExportPrices implements api.Service: SKU, product, variant, normal price and one "harga:<type>" column per active type.
// The file is also the template of ImportPrices.
func (s *Service) ExportPrices(ctx context.Context, businessID uuid.UUID, format string, by api.Actor) (api.File, error) {
	if format != "" && format != "xlsx" && format != "csv" {
		return api.File{}, invalid("format", "Pilih xlsx atau csv.")
	}
	var file api.File
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		types, err := listTypes(ctx, q, businessID)
		if err != nil {
			return err
		}
		headers := []string{"SKU", "Produk", "Varian", "Harga normal"}
		for _, t := range types {
			headers = append(headers, priceHeader(t.Name))
		}
		var rows [][]any
		for offset := 0; offset < maxExportRows; offset += exportPageSize {
			items, err := matrixItems(ctx, q, businessID, "", exportPageSize, offset, types)
			if err != nil {
				return err
			}
			for _, it := range items {
				row := []any{it.SKU, it.ProductName, it.VariantName, it.BasePrice}
				byType := map[uuid.UUID]int64{}
				for _, p := range it.Prices {
					byType[p.TypeID] = p.Price
				}
				for _, t := range types {
					if p, ok := byType[t.ID]; ok {
						row = append(row, p)
					} else {
						row = append(row, nil)
					}
				}
				rows = append(rows, row)
			}
			if len(items) < exportPageSize {
				break
			}
		}
		tbl := sheetfile.Table{Title: "Harga per tipe", Headers: headers, Rows: rows}
		if format == "csv" {
			data, err := sheetfile.CSV(tbl)
			if err != nil {
				return err
			}
			file = api.File{Data: data, ContentType: csvType, FileName: "harga-per-tipe.csv"}
			return nil
		}
		data, err := sheetfile.XLSX(tbl)
		if err != nil {
			return err
		}
		file = api.File{Data: data, ContentType: xlsxType, FileName: "harga-per-tipe.xlsx"}
		return nil
	})
	return file, err
}

type priceCell struct {
	typeID uuid.UUID
	price  *int64 // nil clears
	column string
}

type priceRow struct {
	num     int
	code    string
	barcode string
	cells   []priceCell
	variant uuid.UUID
}

// ImportPrices implements api.Service.
func (s *Service) ImportPrices(ctx context.Context, businessID uuid.UUID, in api.ImportRequest, by api.Actor) (api.ImportResult, error) {
	res := api.ImportResult{DryRun: in.DryRun, Errors: []api.ImportError{}}
	err := s.tx(ctx, businessID, !in.DryRun, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		types, err := listTypes(ctx, q, businessID)
		if err != nil {
			return err
		}
		aliases := map[string]string{"sku": "sku", "kode": "sku", "barcode": "barcode"}
		for _, t := range types {
			col := "t:" + t.ID.String()
			aliases[sheetfile.NormaliseHeader(priceHeader(t.Name))] = col
			aliases[sheetfile.NormaliseHeader("harga: "+t.Name)] = col
		}
		rows, err := sheetfile.Read(in.Data, fileOpts(aliases))
		if err != nil {
			return err
		}
		res.TotalRows = len(rows)
		fail := func(row int, column, code, msg string) {
			res.Errors = append(res.Errors, api.ImportError{Row: row, Column: column, Code: code, Message: msg})
		}
		if len(rows) > 0 {
			hasColumn := false
			for _, t := range types {
				if _, ok := rows[0].Cells["t:"+t.ID.String()]; ok {
					hasColumn = true
				}
			}
			if !hasColumn {
				fail(1, "harga:<tipe>", "no_price_column", "Tidak ada kolom harga untuk tipe yang aktif. Unduh berkas matriks dan pakai judul kolomnya.")
			}
		}
		parsed := make([]*priceRow, 0, len(rows))
		codes := []string{}
		for _, r := range rows {
			pr := &priceRow{num: r.Num, code: r.Cells["sku"], barcode: r.Cells["barcode"]}
			if pr.code == "" && pr.barcode == "" {
				fail(r.Num, "SKU", "required", "Isi SKU atau barcode.")
			}
			for _, t := range types {
				col := "t:" + t.ID.String()
				v, ok := r.Cells[col]
				if !ok || v == "" {
					continue
				}
				if v == clearMark {
					pr.cells = append(pr.cells, priceCell{typeID: t.ID, column: priceHeader(t.Name)})
					continue
				}
				p, ok := sheetfile.ParseRupiah(v)
				switch {
				case !ok:
					fail(r.Num, priceHeader(t.Name), "not_rupiah", "Harus angka rupiah bulat, contoh 15000 atau 15.000. Tanda - mengosongkan harga.")
				case p > api.MaxPrice:
					fail(r.Num, priceHeader(t.Name), "out_of_range", "Di luar batas yang wajar.")
				default:
					pr.cells = append(pr.cells, priceCell{typeID: t.ID, price: &p, column: priceHeader(t.Name)})
				}
			}
			if pr.code != "" {
				codes = append(codes, pr.code)
			}
			if pr.barcode != "" {
				codes = append(codes, pr.barcode)
			}
			parsed = append(parsed, pr)
		}
		variants, err := q.VariantsByCodes(ctx, store.VariantsByCodesParams{BusinessID: businessID, Codes: codes})
		if err != nil {
			return fmt.Errorf("variants: %w", err)
		}
		bySKU := map[string]uuid.UUID{}
		byBarcode := map[string]uuid.UUID{}
		for _, v := range variants {
			bySKU[v.Sku] = v.ID
			if v.Barcode.Valid {
				byBarcode[v.Barcode.String] = v.ID
			}
		}
		seen := map[uuid.UUID]bool{}
		for _, pr := range parsed {
			if pr.code == "" && pr.barcode == "" {
				continue
			}
			id, ok := bySKU[pr.code]
			if !ok {
				id, ok = byBarcode[pr.barcode]
			}
			if !ok && pr.code != "" {
				id, ok = byBarcode[pr.code] // a barcode typed in the SKU column
			}
			switch {
			case !ok:
				fail(pr.num, "SKU", "variant_not_found", "SKU atau barcode ini tidak ada di katalog.")
			case seen[id]:
				fail(pr.num, "SKU", "duplicate_row", "Varian ini muncul dua kali di berkas.")
			default:
				seen[id] = true
				pr.variant = id
			}
		}
		if len(res.Errors) > 0 || in.DryRun {
			// A dry run reports what would change without writing: count by comparing.
			if len(res.Errors) == 0 {
				return countChanges(ctx, q, businessID, parsed, &res)
			}
			return nil
		}
		for _, pr := range parsed {
			for _, c := range pr.cells {
				did, err := setPrice(ctx, q, businessID, c.typeID, pr.variant, c.price)
				if err != nil {
					return err
				}
				if did {
					res.Changed++
				} else {
					res.Unchanged++
				}
			}
		}
		res.Committed = res.Changed > 0
		if res.Changed == 0 {
			return nil
		}
		return s.audit(ctx, q, businessID, by, "price_types.prices_imported", uuid.Nil, map[string]any{"file": in.FileName, "changed": res.Changed})
	})
	return res, err
}

// countChanges is the dry run of ImportPrices: how many cells would change.
func countChanges(ctx context.Context, q *store.Queries, businessID uuid.UUID, rows []*priceRow, res *api.ImportResult) error {
	for _, pr := range rows {
		for _, c := range pr.cells {
			old, err := q.GetPrice(ctx, store.GetPriceParams{BusinessID: businessID, TypeID: c.typeID, VariantID: pr.variant})
			exists := err == nil && old.ArchivedAt == nil
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("price: %w", err)
			}
			switch {
			case c.price == nil && !exists, c.price != nil && exists && old.Price == *c.price:
				res.Unchanged++
			default:
				res.Changed++
			}
		}
	}
	return nil
}

var nonDigit = regexp.MustCompile(`[^0-9]`)

// normalisePhone gives the form the customers domain stores ("0812..."): digits only, a leading 62 becomes 0.
// A bare 8... (Excel drops the leading zero of a number cell) gets its 0 back. ok is false for something that
// is not a phone number. (core/customers.NormalizePhone does the same; a module may not import it.)
func normalisePhone(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if !(r >= '0' && r <= '9') && !strings.ContainsRune(" -.()", r) && !(r == '+' && i == 0) {
			return "", false
		}
	}
	d := nonDigit.ReplaceAllString(s, "")
	if strings.HasPrefix(d, "8") {
		d = "0" + d
	}
	if strings.HasPrefix(d, "62") {
		d = "0" + d[2:]
	}
	if len(d) < 6 || len(d) > 16 {
		return "", false
	}
	return d, true
}

// ImportCustomerTypes implements api.Service: columns "nomor HP" and/or "nama" find the customer, "tipe" is the
// type name (empty or "-" removes the type). It never creates a customer.
func (s *Service) ImportCustomerTypes(ctx context.Context, businessID uuid.UUID, in api.ImportRequest, by api.Actor) (api.ImportResult, error) {
	res := api.ImportResult{DryRun: in.DryRun, Errors: []api.ImportError{}}
	aliases := map[string]string{
		"nomor hp": "phone", "no hp": "phone", "nomor telepon": "phone", "telepon": "phone", "hp": "phone", "phone": "phone",
		"nama": "name", "nama pelanggan": "name", "tipe": "type", "tipe pelanggan": "type",
	}
	err := s.tx(ctx, businessID, !in.DryRun, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := sheetfile.Read(in.Data, fileOpts(aliases, "type"))
		if err != nil {
			return err
		}
		res.TotalRows = len(rows)
		fail := func(row int, column, code, msg string) {
			res.Errors = append(res.Errors, api.ImportError{Row: row, Column: column, Code: code, Message: msg})
		}
		types, err := listTypes(ctx, q, businessID)
		if err != nil {
			return err
		}
		typeByName := map[string]uuid.UUID{}
		for _, t := range types {
			typeByName[nameKey(t.Name)] = t.ID
		}
		var phones, names []string
		for _, r := range rows {
			if p, ok := normalisePhone(r.Cells["phone"]); ok {
				phones = append(phones, p)
			}
			if n := nameKey(r.Cells["name"]); n != "" {
				names = append(names, n)
			}
		}
		found, err := q.CustomersByPhones(ctx, store.CustomersByPhonesParams{BusinessID: businessID, Phones: phones, Names: names})
		if err != nil {
			return fmt.Errorf("customers: %w", err)
		}
		byPhone := map[string]uuid.UUID{}
		byName := map[string][]uuid.UUID{}
		for _, c := range found {
			if c.Phone.Valid {
				byPhone[c.Phone.String] = c.ID
			}
			byName[nameKey(c.Name)] = append(byName[nameKey(c.Name)], c.ID)
		}
		type assignment struct {
			customer uuid.UUID
			typeID   *uuid.UUID
		}
		var plan []assignment
		seen := map[uuid.UUID]bool{}
		for _, r := range rows {
			rawPhone, rawName, rawType := r.Cells["phone"], r.Cells["name"], r.Cells["type"]
			if rawPhone == "" && rawName == "" {
				fail(r.Num, "nomor HP", "required", "Isi nomor HP atau nama pelanggan.")
				continue
			}
			var id uuid.UUID
			switch p, ok := normalisePhone(rawPhone); {
			case rawPhone != "" && !ok:
				fail(r.Num, "nomor HP", "invalid_phone", "Bukan nomor HP. Contoh yang benar: 0812 3456 7890.")
				continue
			case rawPhone != "":
				if id, ok = byPhone[p]; !ok {
					fail(r.Num, "nomor HP", "customer_not_found", "Tidak ada pelanggan dengan nomor ini. Impor ini tidak membuat pelanggan.")
					continue
				}
			default:
				m := byName[nameKey(rawName)]
				if len(m) == 0 {
					fail(r.Num, "nama", "customer_not_found", "Tidak ada pelanggan dengan nama ini. Impor ini tidak membuat pelanggan.")
					continue
				}
				if len(m) > 1 {
					fail(r.Num, "nama", "customer_ambiguous", "Ada lebih dari satu pelanggan dengan nama ini. Pakai nomor HP.")
					continue
				}
				id = m[0]
			}
			var typeID *uuid.UUID
			if rawType != "" && rawType != clearMark {
				t, ok := typeByName[nameKey(rawType)]
				if !ok {
					fail(r.Num, "tipe", "unknown_type", "Tipe ini tidak ada atau sudah diarsipkan.")
					continue
				}
				typeID = &t
			}
			if seen[id] {
				fail(r.Num, "nomor HP", "duplicate_row", "Pelanggan ini muncul dua kali di berkas.")
				continue
			}
			seen[id] = true
			plan = append(plan, assignment{customer: id, typeID: typeID})
		}
		if len(res.Errors) > 0 {
			return nil
		}
		ids := make([]uuid.UUID, 0, len(plan))
		for _, a := range plan {
			ids = append(ids, a.customer)
		}
		current, err := q.CustomerTypesOf(ctx, store.CustomerTypesOfParams{BusinessID: businessID, CustomerIds: ids})
		if err != nil {
			return fmt.Errorf("customer types: %w", err)
		}
		now := map[uuid.UUID]uuid.NullUUID{}
		for _, c := range current {
			now[c.CustomerID] = c.TypeID
		}
		for _, a := range plan {
			cur := now[a.customer]
			same := (a.typeID == nil && !cur.Valid) || (a.typeID != nil && cur.Valid && cur.UUID == *a.typeID)
			if same {
				res.Unchanged++
				continue
			}
			res.Changed++
			if in.DryRun {
				continue
			}
			if err := setCustomerType(ctx, q, businessID, a.customer, a.typeID); err != nil {
				return err
			}
		}
		res.Committed = !in.DryRun && res.Changed > 0
		if !res.Committed {
			return nil
		}
		return s.audit(ctx, q, businessID, by, "price_types.customer_types_imported", uuid.Nil, map[string]any{"file": in.FileName, "changed": res.Changed})
	})
	return res, err
}
