package catalog

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/money"
)

// Price per outlet (PKG-01, docs/specs/catalog.md "Harga per outlet").
//
// An override is a row in variant_outlet_prices. Nothing else about money changes: the order math
// takes the line unit price as an input, and the cashier sends the price its outlet downloaded. The
// change_log entry of an override carries the outlet, so only devices of that outlet pull it; the
// product reader (sync.go) then answers with that outlet's price.
//
// Plan gating: an override only matters with a second outlet, and a second outlet is gated by the plan
// when it is created (docs/specs/tenancy.md, billing). core/billing.Limits
// (docs/specs/billing.md) limits counts only (outlets, users, devices, report months) and has no feature flag,
// so the gate is billing's ResourceOutlet check already made by tenancy; a second plan check here would
// refuse wrongly at the exact limit of a capped Tumbuh.

// Audit actions.
const (
	AuditOutletPriceSet     = "catalog.outlet_price_set"
	AuditOutletPriceCleared = "catalog.outlet_price_cleared"
)

func priceOf(r store.ListOutletPricesOfProductRow) api.OutletPrice {
	return api.OutletPrice{VariantID: r.VariantID, OutletID: r.OutletID, OutletName: r.OutletName, Price: money.IDR(r.Price), UpdatedAt: r.UpdatedAt}
}

// outletInScope checks the outlet against the caller's outlet scope: out of scope is 403, unknown 404.
func outletInScope(ctx context.Context, q *store.Queries, biz, outletID uuid.UUID) error {
	if p, ok := auth.PrincipalFrom(ctx); ok {
		if err := p.Scope.Check(outletID); err != nil {
			return err
		}
	}
	o, err := q.OutletForPrice(ctx, store.OutletForPriceParams{BusinessID: biz, ID: outletID})
	if err != nil {
		return notFound(err, "Outlet")
	}
	if o.Archived {
		return apperr.ErrNotFound.WithDetail("Outlet tidak ditemukan.")
	}
	return nil
}

// ListOutletPrices implements api.Service. Outlets outside the caller's scope are left out.
func (s *Service) ListOutletPrices(ctx context.Context, productID uuid.UUID) ([]api.OutletPrice, error) {
	var out []api.OutletPrice
	err := s.read(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		if _, err := q.GetProduct(ctx, store.GetProductParams{BusinessID: biz, ID: productID}); err != nil {
			return notFound(err, "Produk")
		}
		rows, err := q.ListOutletPricesOfProduct(ctx, store.ListOutletPricesOfProductParams{BusinessID: biz, ProductID: productID})
		if err != nil {
			return err
		}
		scope := auth.ScopeAll()
		if p, ok := auth.PrincipalFrom(ctx); ok {
			scope = p.Scope
		}
		out = make([]api.OutletPrice, 0, len(rows))
		for _, r := range rows {
			if scope.Check(r.OutletID) == nil {
				out = append(out, priceOf(r))
			}
		}
		return nil
	})
	return out, err
}

func auditPrice(ctx context.Context, q *store.Queries, biz uuid.UUID, action string, variantID uuid.UUID, data map[string]any) error {
	raw, _ := json.Marshal(data)
	p := store.InsertCatalogAuditParams{BusinessID: biz, Action: action, TargetType: pgtype.Text{String: "product_variant", Valid: true}, TargetID: uuid.NullUUID{UUID: variantID, Valid: true}, Data: raw}
	if pr, ok := auth.PrincipalFrom(ctx); ok {
		p.ActorMembershipID = uuid.NullUUID{UUID: pr.MembershipID, Valid: pr.MembershipID != uuid.Nil}
		p.ActorUserID = uuid.NullUUID{UUID: pr.UserID, Valid: pr.UserID != uuid.Nil}
	}
	return q.InsertCatalogAudit(ctx, p)
}

// touchOutlet records the product change for the devices of one outlet only.
func touchOutlet(ctx context.Context, q *store.Queries, biz, productID, outletID uuid.UUID) error {
	return q.InsertOutletChange(ctx, store.InsertOutletChangeParams{
		BusinessID: biz, OutletID: uuid.NullUUID{UUID: outletID, Valid: true}, Entity: "product", EntityID: productID, Op: api.OpUpsert,
	})
}

// SetOutletPrice implements api.Service. Setting the same price again changes nothing observable.
func (s *Service) SetOutletPrice(ctx context.Context, productID, variantID, outletID uuid.UUID, p money.IDR) (api.OutletPrice, error) {
	if err := price("price", p); err != nil {
		return api.OutletPrice{}, err
	}
	var out api.OutletPrice
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		if _, err := q.GetProductForUpdate(ctx, store.GetProductForUpdateParams{BusinessID: biz, ID: productID}); err != nil {
			return notFound(err, "Produk")
		}
		if _, err := q.VariantOfProduct(ctx, store.VariantOfProductParams{BusinessID: biz, ProductID: productID, ID: variantID}); err != nil {
			return notFound(err, "Varian")
		}
		if err := outletInScope(ctx, q, biz, outletID); err != nil {
			return err
		}
		var by uuid.NullUUID
		if pr, ok := auth.PrincipalFrom(ctx); ok && pr.MembershipID != uuid.Nil {
			by = uuid.NullUUID{UUID: pr.MembershipID, Valid: true}
		}
		if err := q.UpsertOutletPrice(ctx, store.UpsertOutletPriceParams{
			BusinessID: biz, OutletID: outletID, VariantID: variantID, Price: p.Int64(), UpdatedBy: by,
		}); err != nil {
			return err
		}
		if err := auditPrice(ctx, q, biz, AuditOutletPriceSet, variantID, map[string]any{"outlet_id": outletID, "price": p.Int64()}); err != nil {
			return err
		}
		// change_log last: its insert holds a per-business lock until commit.
		if err := touchOutlet(ctx, q, biz, productID, outletID); err != nil {
			return err
		}
		rows, err := q.ListOutletPricesOfProduct(ctx, store.ListOutletPricesOfProductParams{BusinessID: biz, ProductID: productID})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.VariantID == variantID && r.OutletID == outletID {
				out = priceOf(r)
			}
		}
		return nil
	})
	return out, err
}

// ClearOutletPrice implements api.Service. Clearing a price that is not set is a no-op.
func (s *Service) ClearOutletPrice(ctx context.Context, productID, variantID, outletID uuid.UUID) error {
	return s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		if _, err := q.GetProductForUpdate(ctx, store.GetProductForUpdateParams{BusinessID: biz, ID: productID}); err != nil {
			return notFound(err, "Produk")
		}
		if _, err := q.VariantOfProduct(ctx, store.VariantOfProductParams{BusinessID: biz, ProductID: productID, ID: variantID}); err != nil {
			return notFound(err, "Varian")
		}
		if err := outletInScope(ctx, q, biz, outletID); err != nil {
			return err
		}
		n, err := q.DeleteOutletPrice(ctx, store.DeleteOutletPriceParams{BusinessID: biz, OutletID: outletID, VariantID: variantID})
		if err != nil || n == 0 {
			return err
		}
		if err := auditPrice(ctx, q, biz, AuditOutletPriceCleared, variantID, map[string]any{"outlet_id": outletID}); err != nil {
			return err
		}
		return touchOutlet(ctx, q, biz, productID, outletID)
	})
}
