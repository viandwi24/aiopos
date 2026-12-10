package main

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	catalog "pos/api/internal/core/catalog/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/money"
)

type catalogResult struct{ categories, products int }

func isNotFound(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind() == apperr.KindNotFound
}

// ensureCatalog creates the categories and products that are missing, through the catalog
// service: validation, the default variant and the change_log entry are the application's own.
// ctx carries the business (tenant.WithBusiness).
func (s *Seeder) ensureCatalog(ctx context.Context, b business) (catalogResult, error) {
	var res catalogResult
	existing, err := s.Catalog.ListCategories(ctx, true)
	if err != nil {
		return res, err
	}
	have := map[uuid.UUID]bool{}
	for _, c := range existing {
		have[c.ID] = true
	}
	for i, c := range b.categories {
		id := sid(b.key, "category", c.key)
		if have[id] {
			continue
		}
		if _, err := s.Catalog.CreateCategory(ctx, catalog.CreateCategory{ID: id, Name: c.name, Sort: int32(i)}); err != nil {
			return res, fmt.Errorf("category %s: %w", c.key, err)
		}
		res.categories++
	}

	for _, it := range b.items {
		id := sid(b.key, "product", it.key)
		if _, err := s.Catalog.GetProduct(ctx, id); err == nil {
			continue
		} else if !isNotFound(err) {
			return res, fmt.Errorf("product %s: %w", it.key, err)
		}
		cat := sid(b.key, "category", it.category)
		cost := money.IDR(it.cost)
		track := it.track
		in := catalog.CreateProduct{
			ID: id, Name: it.name, Price: money.IDR(it.price), CategoryID: &cat, Cost: &cost,
			SKU: it.sku, Barcode: it.barcode, TrackStock: &track, TaxExempt: it.taxExempt,
		}
		if it.noCost {
			in.Cost = nil
		}
		if it.service {
			in.Kind = catalog.KindService
		}
		if _, err := s.Catalog.CreateProduct(ctx, in); err != nil {
			return res, fmt.Errorf("product %s: %w", it.key, err)
		}
		res.products++
	}
	return res, nil
}

// ensureModifierGroups creates the missing option groups through the catalog service (so devices
// receive them as "modifier_group" changes) and links them to products that have no groups yet.
func (s *Seeder) ensureModifierGroups(ctx context.Context, b business) error {
	for gi, g := range b.groups {
		gid := sid(b.key, "modgroup", g.key)
		if _, err := s.Catalog.GetModifierGroup(ctx, gid); err == nil {
			continue
		} else if !isNotFound(err) {
			return fmt.Errorf("option group %s: %w", g.key, err)
		}
		in := catalog.CreateModifierGroup{ID: gid, Name: g.name, MinSelect: g.minSel, MaxSelect: g.maxSel, Sort: int32(gi)}
		for _, o := range g.options {
			in.Options = append(in.Options, catalog.CreateModifierOption{
				ID: sid(b.key, "modifier", g.key, o.name), Name: o.name, PriceDelta: money.IDR(o.delta),
			})
		}
		if _, err := s.Catalog.CreateModifierGroup(ctx, in); err != nil {
			return fmt.Errorf("option group %s: %w", g.key, err)
		}
	}
	for _, it := range b.items {
		if len(it.groups) == 0 {
			continue
		}
		pid := sid(b.key, "product", it.key)
		p, err := s.Catalog.GetProduct(ctx, pid)
		if err != nil {
			return fmt.Errorf("product %s: %w", it.key, err)
		}
		if len(p.ModifierGroupIDs) > 0 {
			continue
		}
		ids := make([]uuid.UUID, len(it.groups))
		for i, g := range it.groups {
			ids[i] = sid(b.key, "modgroup", g)
		}
		if _, err := s.Catalog.SetProductModifierGroups(ctx, pid, "", ids); err != nil {
			return fmt.Errorf("option groups of %s: %w", it.key, err)
		}
	}
	return nil
}

// ensureCatalogExtras writes what the catalog service does not own yet: warning levels and the
// opening stock. It returns the products whose levels were just written, so the caller can
// announce them to the devices.
func (s *Seeder) ensureCatalogExtras(ctx context.Context, tx pgx.Tx, b business, biz uuid.UUID) ([]uuid.UUID, error) {
	var outletID uuid.UUID
	for _, o := range b.outlets {
		if !o.archived {
			outletID = sid(b.key, "outlet", o.code)
			break
		}
	}

	var touched []uuid.UUID
	for _, it := range b.items {
		pid := sid(b.key, "product", it.key)
		changed := false
		if it.track {
			vid, err := variantOf(ctx, tx, biz, pid)
			if err != nil {
				return nil, err
			}
			tag, err := tx.Exec(ctx, `update product_variants set min_stock = $3::numeric where business_id = $1 and id = $2 and min_stock is null`,
				biz, vid, it.minStock)
			if err != nil {
				return nil, err
			}
			changed = changed || tag.RowsAffected() > 0
			tag, err = tx.Exec(ctx, `
				insert into stock_balances (business_id, outlet_id, variant_id, on_hand) values ($1, $2, $3, $4::numeric)
				on conflict do nothing`, biz, outletID, vid, it.stock)
			if err != nil {
				return nil, err
			}
			if tag.RowsAffected() > 0 && it.stock != "0" { // a zero opening balance has no movement
				if _, err := tx.Exec(ctx, `
					insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, note, created_at)
					values ($1, $2, $3, $4, $5::numeric, 'initial', 'Stok awal seed demo', now())`,
					sid(b.key, "stock", it.key), biz, outletID, vid, it.stock); err != nil {
					return nil, err
				}
			}
		}
		if changed {
			touched = append(touched, pid)
		}
	}
	return touched, nil
}

// variantOf returns the default variant of a product.
func variantOf(ctx context.Context, tx pgx.Tx, biz, product uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `select id from product_variants where business_id = $1 and product_id = $2 and is_default`, biz, product).Scan(&id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("default variant of %s: %w", product, err)
	}
	return id, nil
}

// touchProducts records a change_log entry for each product by saving it again with its own name:
// the catalog service bumps the product's version and logs it, so devices pull the new links.
func (s *Seeder) touchProducts(ctx context.Context, ids []uuid.UUID) error {
	for _, id := range ids {
		p, err := s.Catalog.GetProduct(ctx, id)
		if err != nil {
			return fmt.Errorf("product %s: %w", id, err)
		}
		if _, err := s.Catalog.UpdateProduct(ctx, id, "", catalog.UpdateProduct{Name: catalog.Some(p.Name)}); err != nil {
			return fmt.Errorf("product %s: %w", id, err)
		}
	}
	return nil
}
