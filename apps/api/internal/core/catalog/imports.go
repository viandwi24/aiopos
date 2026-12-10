package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/money"
)

// Product import (CORE-10). The whole file is checked and applied in one transaction:
//
//   - Rows with the same name (case ignored) are one product; with more than one row each row is a
//     variant and must name it. The first row gives the category and "lacak stok".
//   - A row whose SKU already exists is skipped, or with on_existing=update has its price, cost and
//     barcode updated. That is what makes a second import of the same file harmless.
//   - New rows of a product whose other SKUs already exist become new variants of that product.
//   - Categories are matched by name among active ones; a missing one is created.
//   - Opening stock is written for newly created variants only, at the chosen outlet.
//
// all_or_nothing writes nothing when any row is wrong; valid_only writes the good rows. A dry run
// reports what would happen and writes nothing.

type importLine struct {
	num      int
	name     string
	variant  string
	price    int64
	cost     *int64
	category string
	sku      string
	barcode  string
	stock    string // canonical decimal, "" for none
	track    *bool
	bad      bool
	// Edit round trip (PAR-05).
	id       uuid.UUID // variant id from the "id" column
	minStock string    // canonical decimal, "" for none
	active   *bool     // "status": true active, false archived
	target   *store.ImportTargetsRow
	// Unit columns (PAR-06, module retail.units): what the row says about the units of its variant, and whether
	// applying it to the existing variant changes anything.
	units        api.ImportUnits
	unitsChanged bool

	action    string
	productID uuid.UUID
	variantID uuid.UUID // existing variant (update, skip)
	isNew     bool      // creates a variant
}

type importGroup struct {
	key      string
	lines    []*importLine
	existing uuid.UUID // product the group's known SKUs belong to
}

type importer struct {
	res *api.ImportResult
}

func (im *importer) fail(l *importLine, column, code, msg string) {
	l.bad = true
	im.res.Errors = append(im.res.Errors, api.ImportRowError{Row: l.num, Column: column, Code: code, Message: msg})
}

// parseLine checks one row on its own (no database).
func (im *importer) parseLine(r sheetRow) *importLine {
	l := &importLine{num: r.num}
	c := r.cells
	textCol := func(col, v string, max int, required bool) string {
		out, e := text(col, v, max, required)
		if e != nil {
			code, msg := "invalid", "Berisi karakter yang tidak boleh."
			if f, ok := apperr.As(e); ok && len(f.Fields()) > 0 {
				code, msg = f.Fields()[0].Code, f.Fields()[0].Message
			}
			im.fail(l, col, code, msg)
		}
		return out
	}
	l.name = textCol(colName, c[colName], api.MaxNameLen, true)
	l.variant = textCol(colVariant, c[colVariant], api.MaxVariantLen, false)
	l.category = textCol(colCategory, c[colCategory], api.MaxCategoryLen, false)
	l.sku = textCol(colSKU, c[colSKU], api.MaxSKULen, false)
	l.barcode = textCol(colBarcode, c[colBarcode], api.MaxBarcodeLen, false)

	if v := c[colPrice]; v == "" {
		im.fail(l, colPrice, "required", "Wajib diisi.")
	} else if p, ok := parseRupiah(v); !ok {
		im.fail(l, colPrice, "not_rupiah", "Harus angka rupiah bulat, contoh 15000 atau 15.000.")
	} else if money.IDR(p) > api.MaxPrice {
		im.fail(l, colPrice, "out_of_range", "Di luar batas yang wajar.")
	} else {
		l.price = p
	}
	if v := c[colCost]; v != "" {
		if p, ok := parseRupiah(v); !ok {
			im.fail(l, colCost, "not_rupiah", "Harus angka rupiah bulat, contoh 15000 atau 15.000.")
		} else if money.IDR(p) > api.MaxPrice {
			im.fail(l, colCost, "out_of_range", "Di luar batas yang wajar.")
		} else {
			l.cost = &p
		}
	}
	if v := c[colTrack]; v != "" {
		if b, ok := parseYesNo(v); ok {
			l.track = &b
		} else {
			im.fail(l, colTrack, "invalid", "Isi ya atau tidak.")
		}
	}
	if v := c[colID]; v != "" {
		if id, err := uuid.Parse(v); err != nil {
			im.fail(l, colID, "invalid", "Bukan ID yang valid. Pakai kolom id dari berkas ekspor.")
		} else {
			l.id = id
		}
	}
	if v := c[colMinStock]; v != "" {
		if q, ok := parseQty(v, r.raw); !ok {
			im.fail(l, colMinStock, "invalid", "Harus angka 0 atau lebih, paling banyak 3 angka di belakang koma.")
		} else {
			l.minStock = q
		}
	}
	if v := c[colStatus]; v != "" {
		if a, ok := parseStatus(v); ok {
			l.active = &a
		} else {
			im.fail(l, colStatus, "invalid", "Isi aktif atau arsip.")
		}
	}
	im.parseUnits(l, c, r.raw)
	if v := c[colStock]; v != "" {
		if q, ok := parseQty(v, r.raw); !ok {
			im.fail(l, colStock, "invalid", "Harus angka 0 atau lebih, paling banyak 3 angka di belakang koma.")
		} else if q != "0" {
			if l.track != nil && !*l.track {
				im.fail(l, colStock, "stock_untracked", "Stok awal diisi tetapi lacak stok \"tidak\".")
			} else {
				l.stock = q
			}
		}
	}
	return l
}

// decimalMilli turns a canonical decimal text ("12", "0.5") into thousandths.
func decimalMilli(s string) int64 {
	whole, frac, _ := strings.Cut(s, ".")
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt((frac + "000")[:3], 10, 64)
	return w*1000 + f
}

// parseUnits reads the unit columns of one row (no database): the base unit and up to three extra units. A unit needs
// its name, factor and price together; a row with no unit cell is left alone.
func (im *importer) parseUnits(l *importLine, c map[string]string, raw bool) {
	base, e := text(colBaseUnit, c[colBaseUnit], 20, false)
	if e != nil {
		im.fail(l, colBaseUnit, "invalid", "Satuan dasar paling panjang 20 karakter.")
	}
	l.units.BaseUnit = base
	seen := map[string]bool{strings.ToLower(base): base != ""}
	for i := range colUnitName {
		name, factor, price := c[colUnitName[i]], c[colUnitQty[i]], c[colUnitPrice[i]]
		if name == "" && factor == "" && price == "" {
			continue
		}
		u := api.ImportUnit{}
		switch n, e := text(colUnitName[i], name, 20, true); {
		case e != nil:
			im.fail(l, colUnitName[i], "required", "Isi nama satuan (paling panjang 20 karakter).")
		case seen[strings.ToLower(n)]:
			im.fail(l, colUnitName[i], "duplicate_in_row", "Nama satuan sama dengan satuan lain di baris ini.")
		default:
			u.Name = n
			seen[strings.ToLower(n)] = true
		}
		if q, ok := parseQty(factor, raw); !ok || decimalMilli(q) < 1 || decimalMilli(q) > 100_000_000 {
			im.fail(l, colUnitQty[i], "invalid", "Isi satuan harus angka antara 0,001 dan 100.000 satuan dasar.")
		} else {
			u.FactorMilli = decimalMilli(q)
		}
		if p, ok := parseRupiah(price); !ok || money.IDR(p) > 2_000_000_000 {
			im.fail(l, colUnitPrice[i], "not_rupiah", "Harga satuan harus angka rupiah bulat, contoh 60000 atau 60.000.")
		} else {
			u.Price = p
		}
		l.units.Units = append(l.units.Units, u)
	}
}

// unitColumnOf names the column a unit problem is shown at.
func unitColumnOf(l *importLine) string {
	if l.units.BaseUnit == "" {
		return colBaseUnit
	}
	return colUnitName[0]
}

// planUnits decides what the unit columns of the rows do (PAR-06). They count only while the module is on and a hook
// is wired; for rows that match an existing variant, only on update_all (like every other edit of an existing row).
// It marks the rows whose units would change (unitsChanged) and refuses the rows whose units cannot be applied.
// It returns whether the module is on.
func (s *Service) planUnits(ctx context.Context, tx pgx.Tx, biz uuid.UUID, im *importer, lines []*importLine, editAll bool) (bool, error) {
	any := false
	for _, l := range lines {
		if !l.bad && !l.units.Empty() {
			any = true
		}
	}
	if !any || s.units == nil {
		return false, nil
	}
	on, err := s.units.Active(ctx, tx, biz)
	if err != nil || !on {
		return false, err
	}
	wanted := map[uuid.UUID]api.ImportUnits{}
	byVariant := map[uuid.UUID]*importLine{}
	for _, l := range lines {
		if l.bad || l.units.Empty() {
			continue
		}
		if l.target == nil {
			if msg := s.units.Check(l.units); msg != "" {
				im.fail(l, unitColumnOf(l), "invalid", msg)
			}
			continue
		}
		if editAll {
			wanted[l.variantID] = l.units
			byVariant[l.variantID] = l
		}
	}
	if len(wanted) == 0 {
		return true, nil
	}
	plans, err := s.units.Plan(ctx, tx, biz, wanted)
	if err != nil {
		return false, err
	}
	for id, l := range byVariant {
		switch p := plans[id]; {
		case p.Problem != "":
			im.fail(l, unitColumnOf(l), "invalid", p.Problem)
		case p.Changed:
			l.unitsChanged = true
		}
	}
	return true, nil
}

// ImportProducts implements api.Service.
func (s *Service) ImportProducts(ctx context.Context, in api.ImportRequest) (api.ImportResult, error) {
	mode := in.Mode
	if mode == "" {
		mode = api.ImportModeAllOrNothing
	}
	if mode != api.ImportModeAllOrNothing && mode != api.ImportModeValidOnly {
		return api.ImportResult{}, fieldErr("mode", "invalid", "Pilih all_or_nothing atau valid_only.")
	}
	onExisting := in.OnExisting
	if onExisting == "" {
		onExisting = api.ImportExistingSkip
	}
	if onExisting != api.ImportExistingSkip && onExisting != api.ImportExistingUpdate && onExisting != api.ImportExistingUpdateAll {
		return api.ImportResult{}, fieldErr("on_existing", "invalid", "Pilih skip, update, atau update_all.")
	}
	editAll := onExisting == api.ImportExistingUpdateAll
	fileName := strings.TrimSpace(in.FileName)
	if r := []rune(fileName); len(r) > api.MaxImportFileNameLen {
		fileName = string(r[:api.MaxImportFileNameLen])
	}
	var actor uuid.NullUUID
	scope := auth.ScopeAll()
	if p, ok := auth.PrincipalFrom(ctx); ok {
		if p.Kind != auth.KindUser {
			return api.ImportResult{}, apperr.ErrForbidden
		}
		scope = p.Scope
		if p.MembershipID != uuid.Nil {
			actor = uuid.NullUUID{UUID: p.MembershipID, Valid: true}
		}
	}
	if in.OutletID != nil {
		if err := scope.Check(*in.OutletID); err != nil {
			return api.ImportResult{}, err
		}
	}

	rows, err := readImportFile(in.Data)
	if err != nil {
		return api.ImportResult{}, err
	}
	res := api.ImportResult{DryRun: in.DryRun, Mode: mode, TotalRows: len(rows), Errors: []api.ImportRowError{}, Rows: []api.ImportRow{}}
	im := &importer{res: &res}

	// 1. Each row on its own, then rows against each other.
	lines := make([]*importLine, 0, len(rows))
	for _, r := range rows {
		lines = append(lines, im.parseLine(r))
	}
	firstSKU := map[string]int{}
	for _, l := range lines {
		if l.sku == "" {
			continue
		}
		k := strings.ToLower(l.sku)
		if first, ok := firstSKU[k]; ok {
			im.fail(l, colSKU, "duplicate_in_file", "SKU sama dengan baris "+strconv.Itoa(first)+".")
			continue
		}
		firstSKU[k] = l.num
	}
	firstID := map[uuid.UUID]int{}
	for _, l := range lines {
		if l.id == uuid.Nil || l.bad {
			continue
		}
		if first, ok := firstID[l.id]; ok {
			im.fail(l, colID, "duplicate_in_file", "ID sama dengan baris "+strconv.Itoa(first)+".")
			continue
		}
		firstID[l.id] = l.num
	}
	var groups []*importGroup
	byKey := map[string]*importGroup{}
	for _, l := range lines {
		if l.name == "" {
			continue // already reported
		}
		if l.id != uuid.Nil {
			// A row named by id is that variant, whatever its name says: never merged by name.
			groups = append(groups, &importGroup{key: "id:" + l.id.String(), lines: []*importLine{l}})
			continue
		}
		k := strings.ToLower(l.name)
		g := byKey[k]
		if g == nil {
			g = &importGroup{key: k}
			byKey[k] = g
			groups = append(groups, g)
		}
		g.lines = append(g.lines, l)
	}
	for _, g := range groups {
		if len(g.lines) < 2 {
			continue
		}
		seen := map[string]int{}
		for _, l := range g.lines {
			if l.variant == "" {
				im.fail(l, colVariant, "variant_required", "Nama produk ini muncul di beberapa baris; isi nama varian di setiap barisnya.")
				continue
			}
			k := strings.ToLower(l.variant)
			if first, ok := seen[k]; ok {
				im.fail(l, colVariant, "duplicate_in_file", "Varian sama dengan baris "+strconv.Itoa(first)+".")
				continue
			}
			seen[k] = l.num
		}
	}

	var out api.ImportResult
	err = s.runTx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, biz uuid.UUID) error {
		// 2. Against the catalog: known SKUs, categories, outlet.
		skus := make([]string, 0, len(firstSKU))
		ids := make([]uuid.UUID, 0, len(firstID))
		for _, l := range lines {
			if l.bad {
				continue
			}
			if l.sku != "" {
				skus = append(skus, l.sku)
			}
			if l.id != uuid.Nil {
				ids = append(ids, l.id)
			}
		}
		known, err := q.ImportTargets(ctx, store.ImportTargetsParams{BusinessID: biz, Ids: ids, Skus: skus})
		if err != nil {
			return err
		}
		bySKU := map[string]*store.ImportTargetsRow{}
		byID := map[uuid.UUID]*store.ImportTargetsRow{}
		for i := range known {
			bySKU[known[i].Sku] = &known[i]
			byID[known[i].ID] = &known[i]
		}
		// The unique constraint is case-sensitive; a SKU differing only in case is still refused
		// at the till's search, so it is matched exactly here and created as typed otherwise.
		seenVariant := map[uuid.UUID]int{}
		for _, g := range groups {
			for _, l := range g.lines {
				if l.bad {
					continue
				}
				var v *store.ImportTargetsRow
				if l.id != uuid.Nil {
					if v = byID[l.id]; v == nil {
						im.fail(l, colID, "not_found", "ID tidak ditemukan di produk Anda. Pakai berkas hasil ekspor terbaru.")
						continue
					}
					if l.sku != "" && l.sku != v.Sku {
						im.fail(l, colSKU, "sku_mismatch", "SKU tidak bisa diubah lewat impor; SKU di berkas berbeda dari SKU varian ini.")
						continue
					}
				} else if l.sku != "" {
					v = bySKU[l.sku]
				}
				if v == nil {
					continue
				}
				if first, dup := seenVariant[v.ID]; dup {
					im.fail(l, colSKU, "duplicate_in_file", "Varian yang sama sudah ada di baris "+strconv.Itoa(first)+".")
					continue
				}
				seenVariant[v.ID] = l.num
				if g.existing != uuid.Nil && g.existing != v.ProductID {
					im.fail(l, colSKU, "sku_other_product", "SKU ini milik produk lain dari baris lain dengan nama yang sama.")
					continue
				}
				g.existing = v.ProductID
				l.productID, l.variantID, l.target = v.ProductID, v.ID, v
				l.action = api.ImportSkip
				if onExisting == api.ImportExistingUpdate && changed(l, v) {
					l.action = api.ImportUpdate
				}
			}
		}
		cats, err := q.ListCategories(ctx, store.ListCategoriesParams{BusinessID: biz})
		if err != nil {
			return err
		}
		catByName := map[string]uuid.UUID{}
		for _, c := range cats {
			if _, dup := catByName[strings.ToLower(c.Name)]; !dup {
				catByName[strings.ToLower(c.Name)] = c.ID
			}
		}
		unitsOn, err := s.planUnits(ctx, tx, biz, im, lines, editAll)
		if err != nil {
			return err
		}
		var edits *editSet
		if editAll {
			if edits, err = planEdits(ctx, q, biz, im, lines, catByName); err != nil {
				return err
			}
		}
		needStock := false
		for _, g := range groups {
			for _, l := range g.lines {
				if l.bad || l.action != "" {
					continue
				}
				l.action, l.isNew = api.ImportCreate, true
				if l.stock != "" {
					needStock = true
				}
			}
		}

		var outlet uuid.UUID
		if needStock {
			if outlet, err = importOutlet(ctx, q, biz, in.OutletID); err != nil {
				return err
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
		importID := uuid.Must(uuid.NewV7())
		touched := map[uuid.UUID]bool{}
		var order []uuid.UUID
		touch := func(id uuid.UUID) {
			if !touched[id] {
				touched[id] = true
				order = append(order, id)
			}
		}
		for _, g := range groups {
			var live []*importLine
			for _, l := range g.lines {
				if !l.bad {
					live = append(live, l)
				}
			}
			if len(live) == 0 {
				continue
			}
			productID := g.existing
			sort := int32(0)
			if productID == uuid.Nil {
				first := live[0]
				productID = uuid.Must(uuid.NewV7())
				catID := uuid.NullUUID{}
				if first.category != "" {
					id, ok := catByName[strings.ToLower(first.category)]
					if !ok {
						id = uuid.Must(uuid.NewV7())
						if _, err := q.InsertCategory(ctx, store.InsertCategoryParams{ID: id, BusinessID: biz, Name: first.category, Sort: int32(len(catByName))}); err != nil {
							return mapWrite(err)
						}
						if err := change(ctx, q, biz, api.EntityCategory, id, false); err != nil {
							return err
						}
						catByName[strings.ToLower(first.category)] = id
					}
					catID = uuid.NullUUID{UUID: id, Valid: true}
				}
				track := first.track == nil || *first.track
				if _, err := q.InsertProduct(ctx, store.InsertProductParams{
					ID: productID, BusinessID: biz, CategoryID: catID, Name: first.name, Kind: api.KindItem, TrackStock: track,
				}); err != nil {
					return mapWrite(err)
				}
			} else {
				if sort, err = q.NextVariantSort(ctx, store.NextVariantSortParams{BusinessID: biz, ProductID: productID}); err != nil {
					return err
				}
			}
			firstNew := g.existing == uuid.Nil
			for _, l := range live {
				l.productID = productID
				switch l.action {
				case api.ImportUpdate:
					if editAll {
						continue // written by edits.apply below
					}
					p := store.UpdateVariantParams{
						BusinessID: biz, ProductID: productID, ID: l.variantID,
						Price: pgtype.Int8{Int64: l.price, Valid: true},
					}
					if l.cost != nil {
						p.SetCost, p.Cost = true, pgtype.Int8{Int64: *l.cost, Valid: true}
					}
					if l.barcode != "" {
						p.SetBarcode, p.Barcode = true, pgtype.Text{String: l.barcode, Valid: true}
					}
					if _, err := q.UpdateVariant(ctx, p); err != nil {
						return mapWrite(err)
					}
					touch(productID)
				case api.ImportCreate:
					sku, err := resolveSKU(ctx, q, biz, l.sku, uuid.Nil)
					if err != nil {
						return err
					}
					l.sku = sku
					v := store.InsertVariantParams{
						ID: uuid.Must(uuid.NewV7()), BusinessID: biz, ProductID: productID, Name: l.variant,
						IsDefault: firstNew, Sku: sku, Barcode: pgtype.Text{String: l.barcode, Valid: l.barcode != ""},
						Price: l.price, Sort: sort,
					}
					if !firstNew && v.Name == "" {
						v.Name = l.name // a new variant of an existing product needs a name
					}
					if l.cost != nil {
						v.Cost = pgtype.Int8{Int64: *l.cost, Valid: true}
					}
					if _, err := q.InsertVariant(ctx, v); err != nil {
						return mapWrite(err)
					}
					firstNew = false
					sort++
					if unitsOn && !l.units.Empty() {
						if err := s.units.Apply(ctx, tx, biz, v.ID, l.units); err != nil {
							return err
						}
					}
					if l.stock != "" {
						if err := initialStock(ctx, q, biz, outlet, v.ID, importID, l.stock, actor); err != nil {
							return err
						}
					}
					touch(productID)
				}
			}
		}
		archivedNow := map[uuid.UUID]bool{}
		if edits != nil {
			if err := edits.apply(ctx, q, biz, importID, catByName, touch, archivedNow); err != nil {
				return err
			}
		}
		if unitsOn && editAll {
			for _, l := range lines {
				if l.bad || !l.unitsChanged {
					continue
				}
				if err := s.units.Apply(ctx, tx, biz, l.variantID, l.units); err != nil {
					return err
				}
				touch(l.productID)
			}
		}
		// change_log last: its insert holds a per-business lock until commit.
		for _, id := range order {
			if _, err := q.TouchProduct(ctx, store.TouchProductParams{BusinessID: biz, ID: id}); err != nil {
				return err
			}
			if err := change(ctx, q, biz, api.EntityProduct, id, archivedNow[id]); err != nil {
				return err
			}
		}
		if edits != nil && res.Updated > 0 {
			if err := auditRow(ctx, q, biz, AuditProductsEdited, "product_import", importID, map[string]any{
				"updated": res.Updated, "created": res.Created, "skipped": res.Skipped, "file_name": fileName,
			}); err != nil {
				return err
			}
		}
		sum := sha256.Sum256(in.Data)
		rec := store.InsertProductImportParams{
			ID: importID, BusinessID: biz, FileName: fileName, FileSha256: hex.EncodeToString(sum[:]), Mode: mode,
			TotalRows: int32(res.TotalRows), CreatedCount: int32(res.Created), UpdatedCount: int32(res.Updated),
			SkippedCount: int32(res.Skipped), ErrorCount: int32(len(res.Errors)), CreatedBy: actor,
		}
		if needStock {
			rec.OutletID = uuid.NullUUID{UUID: outlet, Valid: true}
		}
		if err := q.InsertProductImport(ctx, rec); err != nil {
			return err
		}
		res.ImportID, res.Committed = &importID, true
		fillRows(&res, lines)
		out = res
		return nil
	})
	return out, err
}
