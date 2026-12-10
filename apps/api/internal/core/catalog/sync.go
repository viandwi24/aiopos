package catalog

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	syncapi "pos/api/internal/core/sync/api"
)

// This file is how the catalog reaches the cashier: core/sync asks a Reader for the current state
// of an entity (a pull) or for a page of all of them (the first download of a new device).
//
// The JSON is the Category and Product schema of docs/architecture/openapi.yaml, with one
// difference: a variant's cost is left out. Devices sell; the cost price is for the back office
// (reports) and does not belong in the browser storage of a till.

// CategoryReader serves the "category" entity to sync.
func CategoryReader() syncapi.Reader { return categoryReader{} }

// ProductReader serves the "product" entity (with its variants and modifier links) to sync.
func ProductReader() syncapi.Reader { return productReader{} }

type categoryJSON struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Sort     int32     `json:"sort"`
	Archived bool      `json:"archived"`
}

type variantJSON struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	IsDefault bool      `json:"is_default"`
	SKU       string    `json:"sku"`
	Barcode   *string   `json:"barcode"`
	Price     int64     `json:"price"`
	Archived  bool      `json:"archived"`
}

type productJSON struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	CategoryID *uuid.UUID `json:"category_id"`
	Kind       string     `json:"kind"`
	TrackStock bool       `json:"track_stock"`
	TaxExempt  bool       `json:"tax_exempt"`
	FeeFlag    bool       `json:"fee_flag"`
	// ImageFileID is the photo; the device fetches GET /v1/files/{id}/thumb once and keeps it in the Cache API.
	ImageFileID      *uuid.UUID    `json:"image_file_id"`
	Variants         []variantJSON `json:"variants"`
	ModifierGroupIDs []uuid.UUID   `json:"modifier_group_ids"`
	Archived         bool          `json:"archived"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

type categoryReader struct{}

func (categoryReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).ListCategoriesByIDs(ctx, store.ListCategoriesByIDsParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, c := range rows {
		raw, err := encodeCategory(c)
		if err != nil {
			return nil, err
		}
		out[c.ID] = raw
	}
	return out, nil
}

func (categoryReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).SnapshotCategories(ctx, store.SnapshotCategoriesParams{BusinessID: d.BusinessID, After: after, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, c := range rows {
		raw, err := encodeCategory(c)
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: c.ID, Data: raw})
	}
	return items, nil
}

func encodeCategory(c store.Category) (json.RawMessage, error) {
	return json.Marshal(categoryJSON{ID: c.ID, Name: c.Name, Sort: c.Sort, Archived: c.ArchivedAt != nil})
}

type productReader struct{}

func (productReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.ListProductsByIDs(ctx, store.ListProductsByIDsParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	items, err := encodeProducts(ctx, q, d.BusinessID, d.OutletID, rows)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(items))
	for _, it := range items {
		out[it.ID] = it.Data
	}
	return out, nil
}

func (productReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	q := store.New(tx)
	rows, err := q.SnapshotProducts(ctx, store.SnapshotProductsParams{BusinessID: d.BusinessID, After: after, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	return encodeProducts(ctx, q, d.BusinessID, d.OutletID, rows)
}

// encodeProducts reuses assemble, so a device sees the same variants and modifier links as the
// catalog API, in the same order, with two queries for the whole page. The price of a variant is the
// one of the device's outlet: its override in variant_outlet_prices when there is one (PKG-01), else
// the variant's own price. A device never receives the prices of other outlets.
func encodeProducts(ctx context.Context, q *store.Queries, biz, outlet uuid.UUID, rows []store.Product) ([]syncapi.Item, error) {
	products, err := assemble(ctx, q, biz, rows)
	if err != nil {
		return nil, err
	}
	override, err := outletPrices(ctx, q, biz, outlet, products)
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(products))
	for _, p := range products {
		pj := productJSON{
			ID: p.ID, Name: p.Name, CategoryID: p.CategoryID, Kind: p.Kind, TrackStock: p.TrackStock,
			TaxExempt: p.TaxExempt, FeeFlag: p.FeeFlag, ImageFileID: p.ImageFileID, ModifierGroupIDs: p.ModifierGroupIDs, Archived: p.Archived,
			UpdatedAt: p.UpdatedAt, Variants: make([]variantJSON, 0, len(p.Variants)),
		}
		for _, v := range p.Variants {
			price := v.Price.Int64()
			if o, ok := override[v.ID]; ok {
				price = o
			}
			pj.Variants = append(pj.Variants, variantJSON{
				ID: v.ID, Name: v.Name, IsDefault: v.IsDefault, SKU: v.SKU, Barcode: v.Barcode,
				Price: price, Archived: v.Archived,
			})
		}
		raw, err := json.Marshal(pj)
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: p.ID, Data: raw})
	}
	return items, nil
}

// outletPrices reads the overrides of one outlet for the variants of a page of products.
func outletPrices(ctx context.Context, q *store.Queries, biz, outlet uuid.UUID, products []api.Product) (map[uuid.UUID]int64, error) {
	var ids []uuid.UUID
	for _, p := range products {
		for _, v := range p.Variants {
			ids = append(ids, v.ID)
		}
	}
	out := map[uuid.UUID]int64{}
	if len(ids) == 0 || outlet == uuid.Nil {
		return out, nil
	}
	rows, err := q.OutletPricesForVariants(ctx, store.OutletPricesForVariantsParams{BusinessID: biz, OutletID: outlet, VariantIds: ids})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.VariantID] = r.Price
	}
	return out, nil
}

// ModifierGroupReader serves the "modifier_group" entity: a live group with its active options.
func ModifierGroupReader() syncapi.Reader { return groupReader{} }

type optionJSON struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PriceDelta int64     `json:"price_delta"`
	Sort       int32     `json:"sort"`
}

// groupJSON is the ModifierGroup schema of openapi.yaml without archived options: a device only
// offers what can be chosen today; old orders keep the names and prices they copied.
type groupJSON struct {
	ID        uuid.UUID    `json:"id"`
	Name      string       `json:"name"`
	MinSelect int          `json:"min_select"`
	MaxSelect int          `json:"max_select"`
	Sort      int32        `json:"sort"`
	Archived  bool         `json:"archived"`
	Options   []optionJSON `json:"options"`
	UpdatedAt time.Time    `json:"updated_at"`
}

type groupReader struct{}

func (groupReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.ListLiveModifierGroupsByIDs(ctx, store.ListLiveModifierGroupsByIDsParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	items, err := encodeGroups(ctx, q, d.BusinessID, rows)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(items))
	for _, it := range items {
		out[it.ID] = it.Data
	}
	return out, nil
}

func (groupReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	q := store.New(tx)
	rows, err := q.SnapshotModifierGroups(ctx, store.SnapshotModifierGroupsParams{BusinessID: d.BusinessID, After: after, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	return encodeGroups(ctx, q, d.BusinessID, rows)
}

func encodeGroups(ctx context.Context, q *store.Queries, biz uuid.UUID, rows []store.ModifierGroup) ([]syncapi.Item, error) {
	groups, err := assembleGroups(ctx, q, biz, rows)
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(groups))
	for _, g := range groups {
		gj := groupJSON{
			ID: g.ID, Name: g.Name, MinSelect: g.MinSelect, MaxSelect: g.MaxSelect, Sort: g.Sort,
			Archived: g.Archived, UpdatedAt: g.UpdatedAt, Options: make([]optionJSON, 0, len(g.Options)),
		}
		for _, o := range g.Options {
			if o.Archived {
				continue
			}
			gj.Options = append(gj.Options, optionJSON{ID: o.ID, Name: o.Name, PriceDelta: o.PriceDelta.Int64(), Sort: o.Sort})
		}
		raw, err := json.Marshal(gj)
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: g.ID, Data: raw})
	}
	return items, nil
}
