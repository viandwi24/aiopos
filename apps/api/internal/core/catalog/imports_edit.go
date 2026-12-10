package catalog

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/auth"
)

// The edit round trip of the product import (PAR-05, on_existing update_all). Rows are matched to
// variants by id or SKU; the file may change name, category, price, cost, barcode, minimum stock and
// status. Blank cells mean "leave as is" (cost, barcode, category, minimum stock), so a file can only
// set values, never clear them; nothing is deleted. A row that changes nothing is skipped, so
// exporting and importing the same file again changes nothing.
//
// Name and category belong to the product: every row of one product must agree. The variant name
// is not changed by an import. Status is read per product: when every active variant of a product
// is marked "arsip" the product is archived; otherwise the product is active and each variant
// follows its own row.

type variantEdit struct {
	line    *importLine
	cur     *store.ImportTargetsRow
	price   *int64
	cost    *int64
	barcode *string
	minStk  *string
	archive *bool // archive (true) or restore (false) this variant
	units   bool  // the unit columns change this variant's units (written by ImportProducts, PAR-06)
}

type productEdit struct {
	id       uuid.UUID
	setName  *string
	setCat   bool
	catName  string // "" clears... never set by an import; a name to find or create
	archive  *bool  // archive (true) or restore (false) the product
	finalArc bool
	variants []*variantEdit
}

type editSet struct {
	products []*productEdit
}

func (v *variantEdit) any() bool {
	return v.price != nil || v.cost != nil || v.barcode != nil || v.minStk != nil || v.archive != nil || v.units
}

// planEdits decides, for every row matched to a variant, what an edit import would change, marks
// the rows (action update, or error for a conflict) and returns the writes.
func planEdits(ctx context.Context, q *store.Queries, biz uuid.UUID, im *importer, lines []*importLine, catByName map[string]uuid.UUID) (*editSet, error) {
	all, err := q.ListCategories(ctx, store.ListCategoriesParams{BusinessID: biz, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	catName := map[uuid.UUID]string{}
	for _, c := range all {
		catName[c.ID] = c.Name
	}
	byProduct := map[uuid.UUID][]*importLine{}
	var order []uuid.UUID
	needVariants := false
	for _, l := range lines {
		if l.bad || l.target == nil {
			continue
		}
		if _, ok := byProduct[l.productID]; !ok {
			order = append(order, l.productID)
		}
		byProduct[l.productID] = append(byProduct[l.productID], l)
		if l.active != nil {
			needVariants = true
		}
	}
	siblings := map[uuid.UUID][]store.ProductVariant{}
	if needVariants {
		vs, err := q.ListVariantsOfProducts(ctx, store.ListVariantsOfProductsParams{BusinessID: biz, ProductIds: order})
		if err != nil {
			return nil, err
		}
		for _, v := range vs {
			siblings[v.ProductID] = append(siblings[v.ProductID], v)
		}
	}

	set := &editSet{}
	for _, pid := range order {
		ls := byProduct[pid]
		cur := ls[0].target
		pe := &productEdit{id: pid, finalArc: cur.ProductArchivedAt != nil}
		changedRows := map[*importLine]bool{}

		// Name and category: one value for the product.
		var wantName, wantCat string
		var nameRow, catRow int
		for _, l := range ls {
			if l.bad {
				continue
			}
			if wantName == "" {
				wantName, nameRow = l.name, l.num
			} else if l.name != wantName {
				im.fail(l, colName, "name_conflict", "Nama produk berbeda dari baris "+strconv.Itoa(nameRow)+" untuk produk yang sama.")
				continue
			}
			if l.category != "" {
				if wantCat == "" {
					wantCat, catRow = l.category, l.num
				} else if !strings.EqualFold(l.category, wantCat) {
					im.fail(l, colCategory, "category_conflict", "Kategori berbeda dari baris "+strconv.Itoa(catRow)+" untuk produk yang sama.")
				}
			}
		}
		if wantName != "" && wantName != cur.ProductName {
			n := wantName
			pe.setName = &n
			for _, l := range ls {
				if !l.bad && l.name == wantName {
					changedRows[l] = true
				}
			}
		}
		if wantCat != "" && !strings.EqualFold(wantCat, catName[cur.CategoryID.UUID]) {
			pe.setCat, pe.catName = true, wantCat
			for _, l := range ls {
				if !l.bad && strings.EqualFold(l.category, wantCat) {
					changedRows[l] = true
				}
			}
		}

		// Variants.
		for _, l := range ls {
			if l.bad {
				continue
			}
			t := l.target
			ve := &variantEdit{line: l, cur: t, units: l.unitsChanged}
			if l.price != t.Price {
				p := l.price
				ve.price = &p
			}
			if l.cost != nil && (!t.Cost.Valid || t.Cost.Int64 != *l.cost) {
				c := *l.cost
				ve.cost = &c
			}
			if l.barcode != "" && (!t.Barcode.Valid || t.Barcode.String != l.barcode) {
				b := l.barcode
				ve.barcode = &b
			}
			if l.minStock != "" && canonicalQty(t.MinStock) != l.minStock {
				if !t.TrackStock {
					im.fail(l, colMinStock, "stock_untracked", "Stok produk ini tidak dilacak, jadi stok minimal tidak bisa diatur.")
					continue
				}
				m := l.minStock
				ve.minStk = &m
			}
			pe.variants = append(pe.variants, ve)
		}

		// Status.
		if needVariants {
			planStatus(im, pe, cur, siblings[pid])
		}

		any := pe.archive != nil
		for _, ve := range pe.variants {
			if ve.line.bad {
				continue
			}
			if ve.any() || changedRows[ve.line] || pe.archive != nil {
				ve.line.action = api.ImportUpdate
				any = true
			}
		}
		if pe.setName != nil || pe.setCat {
			any = true
		}
		if any {
			set.products = append(set.products, pe)
		}
	}
	return set, nil
}

// planStatus reads the "status" column of one product's rows. See the comment at the top.
func planStatus(im *importer, pe *productEdit, cur *store.ImportTargetsRow, sibs []store.ProductVariant) {
	inFile := map[uuid.UUID]*variantEdit{}
	opinion := 0
	archiveVotes := 0
	for _, ve := range pe.variants {
		if ve.line.bad {
			continue
		}
		inFile[ve.cur.ID] = ve
		if ve.line.active != nil {
			opinion++
			if !*ve.line.active {
				archiveVotes++
			}
		}
	}
	if opinion == 0 {
		return
	}
	// Active variants the file says nothing about keep the product alive.
	keep := 0
	for _, v := range sibs {
		ve, in := inFile[v.ID]
		if v.ArchivedAt == nil && (!in || ve.line.active == nil) {
			keep++
		}
	}
	productArchived := cur.ProductArchivedAt != nil
	if archiveVotes == opinion && keep == 0 {
		// Every active variant is marked "arsip": the product is archived, variants stay as they are.
		if !productArchived {
			t := true
			pe.archive, pe.finalArc = &t, true
		}
		return
	}
	// The product is active; each variant follows its own row.
	active := keep
	for _, ve := range inFile {
		want := ve.cur.VariantArchivedAt != nil
		if ve.line.active != nil {
			want = !*ve.line.active
		}
		if !want {
			active++
		}
	}
	if active == 0 {
		for _, ve := range inFile {
			im.fail(ve.line, colStatus, api.ErrNoActiveVariant.Code(), "Produk tidak akan punya varian aktif.")
		}
		return
	}
	if productArchived {
		f := false
		pe.archive, pe.finalArc = &f, false
	}
	for _, ve := range inFile {
		if ve.line.active == nil {
			continue
		}
		want := !*ve.line.active
		if want != (ve.cur.VariantArchivedAt != nil) {
			w := want
			ve.archive = &w
		}
	}
}

// apply writes the planned edits. Lines that turned bad during planning are skipped.
func (e *editSet) apply(ctx context.Context, q *store.Queries, biz, importID uuid.UUID, catByName map[string]uuid.UUID, touch func(uuid.UUID), archivedNow map[uuid.UUID]bool) error {
	var auditIDs []uuid.UUID
	var auditData [][]byte
	for _, pe := range e.products {
		up := store.UpdateProductParams{BusinessID: biz, ID: pe.id}
		write := false
		if pe.setName != nil {
			up.Name, write = pgtype.Text{String: *pe.setName, Valid: true}, true
		}
		if pe.setCat {
			id, ok := catByName[strings.ToLower(pe.catName)]
			if !ok {
				id = uuid.Must(uuid.NewV7())
				if _, err := q.InsertCategory(ctx, store.InsertCategoryParams{ID: id, BusinessID: biz, Name: pe.catName, Sort: int32(len(catByName))}); err != nil {
					return mapWrite(err)
				}
				if err := change(ctx, q, biz, api.EntityCategory, id, false); err != nil {
					return err
				}
				catByName[strings.ToLower(pe.catName)] = id
			}
			up.SetCategory, up.CategoryID, write = true, uuid.NullUUID{UUID: id, Valid: true}, true
		}
		for _, ve := range pe.variants {
			if ve.line.bad || !ve.any() {
				continue
			}
			if ve.price != nil || ve.cost != nil || ve.barcode != nil || ve.archive != nil {
				vp := store.UpdateVariantParams{BusinessID: biz, ProductID: pe.id, ID: ve.cur.ID}
				if ve.price != nil {
					vp.Price = pgtype.Int8{Int64: *ve.price, Valid: true}
				}
				if ve.cost != nil {
					vp.SetCost, vp.Cost = true, pgtype.Int8{Int64: *ve.cost, Valid: true}
				}
				if ve.barcode != nil {
					vp.SetBarcode, vp.Barcode = true, pgtype.Text{String: *ve.barcode, Valid: true}
				}
				if ve.archive != nil {
					vp.Archived = pgtype.Bool{Bool: *ve.archive, Valid: true}
				}
				if _, err := q.UpdateVariant(ctx, vp); err != nil {
					return mapWrite(err)
				}
			}
			if ve.minStk != nil {
				if err := q.SetVariantMinStock(ctx, store.SetVariantMinStockParams{
					BusinessID: biz, ID: ve.cur.ID, MinStock: pgtype.Text{String: *ve.minStk, Valid: true},
				}); err != nil {
					return err
				}
			}
			if ve.price != nil {
				raw, _ := json.Marshal(map[string]any{"product_id": pe.id, "old": ve.cur.Price, "new": *ve.price, "source": "import", "import_id": importID})
				auditIDs, auditData = append(auditIDs, ve.cur.ID), append(auditData, raw)
			}
		}
		if pe.archive != nil {
			up.Archived, write = pgtype.Bool{Bool: *pe.archive, Valid: true}, true
		}
		if write {
			if _, err := q.UpdateProduct(ctx, up); err != nil {
				return mapWrite(err)
			}
		}
		archivedNow[pe.id] = pe.finalArc
		touch(pe.id)
	}
	if len(auditIDs) > 0 {
		p := store.BulkInsertPriceAuditsParams{BusinessID: biz, VariantIds: auditIDs, Data: auditData}
		if pr, ok := auth.PrincipalFrom(ctx); ok {
			p.ActorMembershipID = uuid.NullUUID{UUID: pr.MembershipID, Valid: pr.MembershipID != uuid.Nil}
			p.ActorUserID = uuid.NullUUID{UUID: pr.UserID, Valid: pr.UserID != uuid.Nil}
		}
		return q.BulkInsertPriceAudits(ctx, p)
	}
	return nil
}
