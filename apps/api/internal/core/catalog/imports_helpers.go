package catalog

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
)

// Helpers of ImportProducts (imports.go): matching, the stock outlet, opening stock, the report.

// changed reports whether an update row would change the variant it matched.
func changed(l *importLine, v *store.ImportTargetsRow) bool {
	if l.price != v.Price {
		return true
	}
	if l.cost != nil && (!v.Cost.Valid || v.Cost.Int64 != *l.cost) {
		return true
	}
	return l.barcode != "" && (!v.Barcode.Valid || v.Barcode.String != l.barcode)
}

// importOutlet is the outlet that receives opening stock: the one given (active, in the business)
// or the only active outlet.
func importOutlet(ctx context.Context, q *store.Queries, biz uuid.UUID, given *uuid.UUID) (uuid.UUID, error) {
	if given != nil {
		ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: biz, ID: *given})
		if err != nil {
			return uuid.Nil, err
		}
		if !ok {
			return uuid.Nil, fieldErr("outlet_id", "not_found", "Outlet tidak ditemukan atau sudah diarsipkan.")
		}
		return *given, nil
	}
	ids, err := q.ActiveOutletIDs(ctx, biz)
	if err != nil {
		return uuid.Nil, err
	}
	if len(ids) != 1 {
		return uuid.Nil, api.ErrImportOutletRequired
	}
	return ids[0], nil
}

func initialStock(ctx context.Context, q *store.Queries, biz, outlet, variant, importID uuid.UUID, qty string, actor uuid.NullUUID) error {
	var n pgtype.Numeric
	if err := n.Scan(qty); err != nil {
		return err
	}
	if err := q.InsertInitialStock(ctx, store.InsertInitialStockParams{
		ID: uuid.Must(uuid.NewV7()), BusinessID: biz, OutletID: outlet, VariantID: variant, Qty: n,
		ImportID: uuid.NullUUID{UUID: importID, Valid: true}, CreatedBy: actor,
	}); err != nil {
		return err
	}
	return q.AddStockBalance(ctx, store.AddStockBalanceParams{BusinessID: biz, OutletID: outlet, VariantID: variant, Qty: n})
}

func fillRows(res *api.ImportResult, lines []*importLine) {
	for _, l := range lines {
		r := api.ImportRow{Row: l.num, Action: l.action, Name: l.name, SKU: l.sku}
		if l.productID != uuid.Nil {
			id := l.productID
			r.ProductID = &id
		}
		res.Rows = append(res.Rows, r)
	}
}

// ImportTemplate implements api.Service.
func (s *Service) ImportTemplate(format string) ([]byte, string, string, error) {
	return importTemplate(format)
}
