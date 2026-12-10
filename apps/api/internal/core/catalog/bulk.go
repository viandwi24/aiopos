package catalog

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/auth"
)

// Bulk actions on products (PAR-05). One transaction, one statement per kind of write, so 500
// products take well under a second. A product that cannot take the action (not found, untracked,
// a price that would go negative) is reported with its code and left alone; the others are applied.
// Nothing is deleted: archive and restore only move archived_at.

// Audit actions of the bulk and import paths.
const (
	AuditPriceChanged   = "product.price_changed"
	AuditBulkPrefix     = "product.bulk_"
	AuditProductsEdited = "product.import_applied"
)

// MaxPercent bounds a percent price change to something a typo cannot turn into a disaster.
const maxPercent = 1000

// adjustPrice returns the price after a percent or amount change, in whole rupiah. A percent that
// does not divide evenly rounds half away from zero. ok is false for a negative or too large result.
func adjustPrice(price int64, mode string, value int64) (int64, bool) {
	delta := value
	if mode == api.BulkPercent {
		prod := price * value // price <= MaxPrice (1e10) and |value| <= 1000: no overflow
		neg := prod < 0
		if neg {
			prod = -prod
		}
		d := prod / 100
		if prod%100 >= 50 {
			d++
		}
		if neg {
			d = -d
		}
		delta = d
	}
	next := price + delta
	if next < 0 || next > api.MaxPrice.Int64() {
		return 0, false
	}
	return next, true
}

func (p *bulkPlan) fail(id uuid.UUID, code, msg string) {
	p.items[id] = api.BulkItem{ID: id, Status: api.BulkFailed, Code: code, Message: msg}
}

type bulkPlan struct {
	items map[uuid.UUID]api.BulkItem
	// changed products with the op their change_log row carries.
	changed []uuid.UUID
	ops     []string
	// Writes.
	archive, restore []uuid.UUID
	categoryIDs      []uuid.UUID
	priceIDs         []uuid.UUID
	prices           []int64
	priceAudit       [][]byte
	minStockIDs      []uuid.UUID
}

func (p *bulkPlan) mark(id uuid.UUID, archived bool) {
	p.items[id] = api.BulkItem{ID: id, Status: api.BulkChanged}
	op := api.OpUpsert
	if archived {
		op = api.OpArchive
	}
	p.changed = append(p.changed, id)
	p.ops = append(p.ops, op)
}

// BulkProducts implements api.Service.
func (s *Service) BulkProducts(ctx context.Context, in api.BulkRequest) (api.BulkResult, error) {
	if len(in.IDs) == 0 {
		return api.BulkResult{}, fieldErr("ids", "required", "Pilih paling sedikit satu produk.")
	}
	if len(in.IDs) > api.MaxBulkIDs {
		return api.BulkResult{}, api.ErrBulkTooMany
	}
	pl := in.Payload
	var minStock *string
	switch in.Action {
	case api.BulkArchive, api.BulkRestore:
	case api.BulkSetCategory:
		if !pl.CategoryID.Set {
			return api.BulkResult{}, fieldErr("payload.category_id", "required", "Pilih kategori, atau kirim null untuk mengosongkan.")
		}
	case api.BulkPriceAdjust:
		if pl.Mode != api.BulkPercent && pl.Mode != api.BulkAmount {
			return api.BulkResult{}, fieldErr("payload.mode", "invalid", "Pilih percent atau amount.")
		}
		if pl.Value == 0 {
			return api.BulkResult{}, fieldErr("payload.value", "invalid", "Nilai tidak boleh nol.")
		}
		limit := api.MaxPrice.Int64()
		if pl.Mode == api.BulkPercent {
			limit = maxPercent
		}
		if pl.Value > limit || pl.Value < -limit {
			return api.BulkResult{}, fieldErr("payload.value", "out_of_range", "Di luar batas yang wajar.")
		}
	case api.BulkSetMinStock:
		if !pl.MinStock.Set {
			return api.BulkResult{}, fieldErr("payload.min_stock", "required", "Isi stok minimal, atau kirim null untuk mematikan peringatan.")
		}
		if pl.MinStock.Value != nil {
			q, ok := parseQty(*pl.MinStock.Value, true)
			if !ok {
				return api.BulkResult{}, fieldErr("payload.min_stock", "invalid", "Harus angka 0 atau lebih, paling banyak 3 angka di belakang titik.")
			}
			minStock = &q
		}
	default:
		return api.BulkResult{}, fieldErr("action", "invalid", "Aksi tidak dikenal.")
	}

	ids := make([]uuid.UUID, 0, len(in.IDs))
	seen := map[uuid.UUID]bool{}
	for _, id := range in.IDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}

	var out api.BulkResult
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		prods, err := q.ProductsForUpdate(ctx, store.ProductsForUpdateParams{BusinessID: biz, Ids: ids})
		if err != nil {
			return err
		}
		byID := make(map[uuid.UUID]store.Product, len(prods))
		for _, p := range prods {
			byID[p.ID] = p
		}
		variants, err := q.ListVariantsOfProducts(ctx, store.ListVariantsOfProductsParams{BusinessID: biz, ProductIds: ids})
		if err != nil {
			return err
		}
		vOf := map[uuid.UUID][]store.ProductVariant{}
		for _, v := range variants {
			vOf[v.ProductID] = append(vOf[v.ProductID], v)
		}
		if in.Action == api.BulkSetCategory && pl.CategoryID.Value != nil {
			if err := activeCategory(ctx, q, biz, *pl.CategoryID.Value); err != nil {
				return err
			}
		}

		plan := &bulkPlan{items: map[uuid.UUID]api.BulkItem{}}
		for _, id := range ids {
			p, ok := byID[id]
			if !ok {
				plan.fail(id, "not_found", "Produk tidak ditemukan.")
				continue
			}
			archived := p.ArchivedAt != nil
			switch in.Action {
			case api.BulkArchive:
				if archived {
					break
				}
				plan.archive = append(plan.archive, id)
				plan.mark(id, true)
			case api.BulkRestore:
				if !archived {
					break
				}
				active := 0
				for _, v := range vOf[id] {
					if v.ArchivedAt == nil {
						active++
					}
				}
				if active == 0 {
					plan.fail(id, api.ErrNoActiveVariant.Code(), "Produk tidak punya varian aktif. Pulihkan satu varian dulu.")
					break
				}
				plan.restore = append(plan.restore, id)
				plan.mark(id, false)
			case api.BulkSetCategory:
				var want uuid.NullUUID
				if pl.CategoryID.Value != nil {
					want = uuid.NullUUID{UUID: *pl.CategoryID.Value, Valid: true}
				}
				if p.CategoryID == want {
					break
				}
				plan.categoryIDs = append(plan.categoryIDs, id)
				plan.mark(id, archived)
			case api.BulkPriceAdjust:
				var ids2 []uuid.UUID
				var prices []int64
				var audits [][]byte
				bad := false
				for _, v := range vOf[id] {
					if v.ArchivedAt != nil {
						continue
					}
					next, ok := adjustPrice(v.Price, pl.Mode, pl.Value)
					if !ok {
						plan.fail(id, "invalid_price", "Harga baru akan negatif atau terlalu besar.")
						bad = true
						break
					}
					if next == v.Price {
						continue
					}
					ids2 = append(ids2, v.ID)
					prices = append(prices, next)
					raw, _ := json.Marshal(map[string]any{"product_id": id, "old": v.Price, "new": next, "source": "bulk"})
					audits = append(audits, raw)
				}
				if bad || len(ids2) == 0 {
					break
				}
				plan.priceIDs = append(plan.priceIDs, ids2...)
				plan.prices = append(plan.prices, prices...)
				plan.priceAudit = append(plan.priceAudit, audits...)
				plan.mark(id, archived)
			case api.BulkSetMinStock:
				if !p.TrackStock {
					plan.fail(id, "stock_untracked", "Stok produk ini tidak dilacak.")
					break
				}
				plan.minStockIDs = append(plan.minStockIDs, id)
				// The level is not sent to devices: no change_log row, and the product itself is unchanged.
				plan.items[id] = api.BulkItem{ID: id, Status: api.BulkChanged}
			}
			if _, set := plan.items[id]; !set {
				plan.items[id] = api.BulkItem{ID: id, Status: api.BulkUnchanged}
			}
		}

		if len(plan.archive) > 0 {
			if err := q.BulkSetProductsArchived(ctx, store.BulkSetProductsArchivedParams{BusinessID: biz, Archived: true, Ids: plan.archive}); err != nil {
				return err
			}
		}
		if len(plan.restore) > 0 {
			if err := q.BulkSetProductsArchived(ctx, store.BulkSetProductsArchivedParams{BusinessID: biz, Archived: false, Ids: plan.restore}); err != nil {
				return err
			}
		}
		if len(plan.categoryIDs) > 0 {
			p := store.BulkSetProductsCategoryParams{BusinessID: biz, Ids: plan.categoryIDs}
			if pl.CategoryID.Value != nil {
				p.CategoryID = uuid.NullUUID{UUID: *pl.CategoryID.Value, Valid: true}
			}
			if err := q.BulkSetProductsCategory(ctx, p); err != nil {
				return err
			}
		}
		if len(plan.priceIDs) > 0 {
			if err := q.BulkSetVariantPrices(ctx, store.BulkSetVariantPricesParams{BusinessID: biz, VariantIds: plan.priceIDs, Prices: plan.prices}); err != nil {
				return err
			}
			audit := store.BulkInsertPriceAuditsParams{BusinessID: biz, VariantIds: plan.priceIDs, Data: plan.priceAudit}
			if pr, ok := auth.PrincipalFrom(ctx); ok {
				audit.ActorMembershipID = uuid.NullUUID{UUID: pr.MembershipID, Valid: pr.MembershipID != uuid.Nil}
				audit.ActorUserID = uuid.NullUUID{UUID: pr.UserID, Valid: pr.UserID != uuid.Nil}
			}
			if err := q.BulkInsertPriceAudits(ctx, audit); err != nil {
				return err
			}
			// The price lives on the variant; the product carries the ETag and the sync entry.
			if err := q.BulkTouchProducts(ctx, store.BulkTouchProductsParams{BusinessID: biz, Ids: plan.changed}); err != nil {
				return err
			}
		}
		if len(plan.minStockIDs) > 0 {
			p := store.BulkSetMinStockParams{BusinessID: biz, ProductIds: plan.minStockIDs}
			if minStock != nil {
				p.MinStock = pgtype.Text{String: *minStock, Valid: true}
			}
			if err := q.BulkSetMinStock(ctx, p); err != nil {
				return err
			}
		}

		out = api.BulkResult{Action: in.Action, Requested: len(ids), Items: make([]api.BulkItem, 0, len(ids))}
		var touched []uuid.UUID
		for _, id := range ids {
			it := plan.items[id]
			out.Items = append(out.Items, it)
			switch it.Status {
			case api.BulkChanged:
				out.Changed++
				touched = append(touched, id)
			case api.BulkUnchanged:
				out.Unchanged++
			default:
				out.Failed++
			}
		}
		// change_log last: its insert holds a per-business lock until commit.
		if len(plan.changed) > 0 {
			if err := q.BulkInsertChanges(ctx, store.BulkInsertChangesParams{BusinessID: biz, Ids: plan.changed, Ops: plan.ops}); err != nil {
				return err
			}
		}
		if len(touched) > 0 {
			data := map[string]any{"action": in.Action, "requested": out.Requested, "changed": out.Changed, "failed": out.Failed, "product_ids": touched}
			switch in.Action {
			case api.BulkSetCategory:
				data["category_id"] = pl.CategoryID.Value
			case api.BulkPriceAdjust:
				data["mode"], data["value"] = pl.Mode, pl.Value
			case api.BulkSetMinStock:
				data["min_stock"] = minStock
			}
			return auditRow(ctx, q, biz, AuditBulkPrefix+in.Action, "", uuid.Nil, data)
		}
		return nil
	})
	return out, err
}

// auditRow writes one audit entry for the caller. target may be empty.
func auditRow(ctx context.Context, q *store.Queries, biz uuid.UUID, action, targetType string, target uuid.UUID, data map[string]any) error {
	raw, _ := json.Marshal(data)
	p := store.InsertCatalogAuditParams{
		BusinessID: biz, Action: action, TargetType: pgtype.Text{String: targetType, Valid: targetType != ""},
		TargetID: uuid.NullUUID{UUID: target, Valid: target != uuid.Nil}, Data: raw,
	}
	if pr, ok := auth.PrincipalFrom(ctx); ok {
		p.ActorMembershipID = uuid.NullUUID{UUID: pr.MembershipID, Valid: pr.MembershipID != uuid.Nil}
		p.ActorUserID = uuid.NullUUID{UUID: pr.UserID, Valid: pr.UserID != uuid.Nil}
	}
	return q.InsertCatalogAudit(ctx, p)
}
