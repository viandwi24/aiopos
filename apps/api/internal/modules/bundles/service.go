package bundles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/bundles/api"
	"pos/api/internal/modules/bundles/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module (api.Service).
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
}

var _ api.Service = (*Service)(nil)

// NewService returns the admin service. modules answers whether the module is on for a business.
func NewService(run *tenant.Runner, modules platform.Modules) *Service {
	return &Service{run: run, modules: modules}
}

// tx opens a transaction and refuses it when the module is off. write=false uses a read transaction.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return err
		}
		if !on[api.Key] {
			return api.ErrNotActive.WithDetail("Nyalakan modul Paket lebih dulu.")
		}
		return fn(ctx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func invalid(field, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return api.ErrInvalid.WithDetail("%s", msg).WithField(field, "invalid", msg)
}

// milli reads decimal text with at most three decimals ("12", "-0.002", "7.500") as thousandths.
func milli(s string) int64 {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	for len(frac) < 3 {
		frac += "0"
	}
	var w, f int64
	for _, c := range whole {
		w = w*10 + int64(c-'0')
	}
	for _, c := range frac[:3] {
		f = f*10 + int64(c-'0')
	}
	v := w*1000 + f
	if neg {
		return -v
	}
	return v
}

// Available is how many bundles the lowest tracked component can still make: whole bundles, never below zero, and nil
// when no component is tracked (nothing to say). Pure.
func Available(components []api.Component) *int64 {
	var out *int64
	for _, c := range components {
		if !c.TrackStock || c.Qty < 1 {
			continue
		}
		n := milli(c.OnHand) / (1000 * int64(c.Qty))
		if milli(c.OnHand) < 0 {
			n = 0
		}
		if out == nil || n < *out {
			v := n
			out = &v
		}
	}
	return out
}

// assemble builds a Bundle from its product row and component rows.
func assemble(productID uuid.UUID, name string, price int64, track bool, rows []store.ItemsOfBundlesRow) api.Bundle {
	b := api.Bundle{ProductID: productID, ProductName: name, Price: price, TrackStock: track, Components: []api.Component{}, CostComplete: true}
	for _, r := range rows {
		if r.ProductID != productID {
			continue
		}
		c := api.Component{
			VariantID: r.ComponentVariantID, Qty: r.Qty, ProductName: r.ProductName, VariantName: r.VariantName, SKU: r.Sku,
			TrackStock: r.TrackStock, OnHand: r.OnHand,
		}
		if !r.Cost.Valid {
			b.CostComplete = false
		} else {
			cost := r.Cost.Int64
			c.Cost = &cost
			b.CostTotal += int64(r.Qty) * cost
		}
		b.Components = append(b.Components, c)
	}
	b.Available = Available(b.Components)
	return b
}

// List implements api.Service.
func (s *Service) List(ctx context.Context, businessID uuid.UUID) ([]api.Bundle, error) {
	var out []api.Bundle
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		bs, err := q.ListBundles(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list bundles: %w", err)
		}
		ids := make([]uuid.UUID, 0, len(bs))
		for _, b := range bs {
			ids = append(ids, b.ProductID)
		}
		rows, err := q.ItemsOfBundles(ctx, store.ItemsOfBundlesParams{BusinessID: businessID, Ids: ids})
		if err != nil {
			return fmt.Errorf("bundle items: %w", err)
		}
		out = make([]api.Bundle, 0, len(bs))
		for _, b := range bs {
			out = append(out, assemble(b.ProductID, b.ProductName, b.Price, b.TrackStock, rows))
		}
		return nil
	})
	return out, err
}

// Get implements api.Service.
func (s *Service) Get(ctx context.Context, businessID, productID uuid.UUID) (api.Bundle, error) {
	var out api.Bundle
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		var err error
		out, err = read(ctx, q, businessID, productID)
		return err
	})
	return out, err
}

func read(ctx context.Context, q *store.Queries, businessID, productID uuid.UUID) (api.Bundle, error) {
	cfg, err := q.GetBundle(ctx, store.GetBundleParams{BusinessID: businessID, ProductID: productID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ArchivedAt != nil) {
		return api.Bundle{}, api.ErrNotFound.WithDetail("Produk %s belum jadi paket.", productID)
	}
	if err != nil {
		return api.Bundle{}, fmt.Errorf("bundle: %w", err)
	}
	p, err := q.ProductForBundle(ctx, store.ProductForBundleParams{BusinessID: businessID, ID: productID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Bundle{}, api.ErrNotFound.WithDetail("Produk %s tidak ada di katalog.", productID)
	}
	if err != nil {
		return api.Bundle{}, fmt.Errorf("product: %w", err)
	}
	rows, err := q.ItemsOfBundles(ctx, store.ItemsOfBundlesParams{BusinessID: businessID, Ids: []uuid.UUID{productID}})
	if err != nil {
		return api.Bundle{}, fmt.Errorf("bundle items: %w", err)
	}
	return assemble(productID, p.Name, p.Price, p.TrackStock, rows), nil
}

func validate(components []api.ComponentInput) error {
	if len(components) < 1 || len(components) > api.MaxComponents {
		return invalid("components", "Paket butuh 1 sampai %d isi.", api.MaxComponents)
	}
	seen := map[uuid.UUID]bool{}
	for _, c := range components {
		switch {
		case c.VariantID == uuid.Nil:
			return invalid("components", "Setiap isi butuh varian.")
		case seen[c.VariantID]:
			return invalid("components", "Satu varian hanya boleh sekali di satu paket; naikkan jumlahnya.")
		case c.Qty < 1 || c.Qty > api.MaxQty:
			return invalid("components", "Jumlah tiap isi harus 1 sampai %d.", api.MaxQty)
		}
		seen[c.VariantID] = true
	}
	return nil
}

// Put implements api.Service: the whole set of components of a product replaced in one transaction.
func (s *Service) Put(ctx context.Context, businessID, productID uuid.UUID, components []api.ComponentInput, by api.Actor) (api.Bundle, error) {
	if err := validate(components); err != nil {
		return api.Bundle{}, err
	}
	var out api.Bundle
	err := s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		// Saves of one business run one after the other: the nesting checks below read other bundles' rows.
		if err := lockBundles(ctx, q, businessID); err != nil {
			return err
		}
		p, err := q.ProductForBundle(ctx, store.ProductForBundleParams{BusinessID: businessID, ID: productID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Produk %s tidak ada di katalog.", productID)
		}
		if err != nil {
			return fmt.Errorf("product: %w", err)
		}
		if p.TrackStock {
			return invalid("product", "Matikan \"Lacak stok\" pada produk paket; stok yang berkurang adalah stok isinya, bukan paketnya.")
		}
		if is, err := q.ProductIsComponent(ctx, store.ProductIsComponentParams{BusinessID: businessID, ProductID: productID}); err != nil {
			return fmt.Errorf("is component: %w", err)
		} else if is {
			return invalid("product", "Produk ini sudah menjadi isi paket lain; paket tidak boleh berisi paket.")
		}
		ids := make([]uuid.UUID, 0, len(components))
		for _, c := range components {
			ids = append(ids, c.VariantID)
		}
		vs, err := q.ComponentVariants(ctx, store.ComponentVariantsParams{BusinessID: businessID, Ids: ids})
		if err != nil {
			return fmt.Errorf("component variants: %w", err)
		}
		if len(vs) != len(ids) {
			return invalid("components", "Ada isi yang tidak ada di katalog atau sudah diarsipkan.")
		}
		for _, v := range vs {
			if v.ProductID == productID {
				return invalid("components", "Paket tidak boleh berisi produknya sendiri.")
			}
			if v.HasRecipe {
				return invalid("components", "%s punya resep (bahan baku); paket belum bisa berisi menu beresep.", v.ProductName)
			}
			if is, err := q.IsBundleProduct(ctx, store.IsBundleProductParams{BusinessID: businessID, ProductID: v.ProductID}); err != nil {
				return fmt.Errorf("is bundle: %w", err)
			} else if is {
				return invalid("components", "%s adalah paket; paket tidak boleh berisi paket.", v.ProductName)
			}
		}
		if err := q.UpsertBundle(ctx, store.UpsertBundleParams{BusinessID: businessID, ProductID: productID}); err != nil {
			return fmt.Errorf("upsert bundle: %w", err)
		}
		if err := q.DeleteItemsOfBundle(ctx, store.DeleteItemsOfBundleParams{BusinessID: businessID, ProductID: productID}); err != nil {
			return fmt.Errorf("clear items: %w", err)
		}
		if err := writeVersion(ctx, q, businessID, productID, components, by); err != nil {
			return err
		}
		for i, c := range components {
			if err := q.InsertItem(ctx, store.InsertItemParams{
				BusinessID: businessID, ProductID: productID, ComponentVariantID: c.VariantID, Qty: c.Qty, Sort: int32(i),
			}); err != nil {
				return fmt.Errorf("insert item: %w", err)
			}
		}
		if err := changed(ctx, q, businessID, productID, "upsert"); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, "bundles.saved", productID, map[string]any{"components": len(components)}); err != nil {
			return err
		}
		out, err = read(ctx, q, businessID, productID)
		return err
	})
	return out, err
}

// Remove implements api.Service: the product is plain again; the components of sales already made stay on record.
func (s *Service) Remove(ctx context.Context, businessID, productID uuid.UUID, by api.Actor) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		if err := lockBundles(ctx, q, businessID); err != nil {
			return err
		}
		cfg, err := q.GetBundle(ctx, store.GetBundleParams{BusinessID: businessID, ProductID: productID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ArchivedAt != nil) {
			return api.ErrNotFound.WithDetail("Produk %s belum jadi paket.", productID)
		}
		if err != nil {
			return fmt.Errorf("bundle: %w", err)
		}
		if err := writeVersion(ctx, q, businessID, productID, nil, by); err != nil {
			return err
		}
		if _, err := q.ArchiveBundle(ctx, store.ArchiveBundleParams{BusinessID: businessID, ProductID: productID}); err != nil {
			return fmt.Errorf("archive bundle: %w", err)
		}
		if err := changed(ctx, q, businessID, productID, "archive"); err != nil {
			return err
		}
		return audit(ctx, q, businessID, by, "bundles.removed", productID, map[string]any{})
	})
}

// writeVersion appends the next immutable version of a bundle: its components after this save, or none (components nil)
// for a removal. Stock for a sale is taken under the version valid at the sale's time, never under a later edit.
// Callers hold the business lock (lockBundles for a save; a removal runs alone per product row).
func writeVersion(ctx context.Context, q *store.Queries, businessID, productID uuid.UUID, components []api.ComponentInput, by api.Actor) error {
	next, err := q.NextVersion(ctx, store.NextVersionParams{BusinessID: businessID, ProductID: productID})
	if err != nil {
		return fmt.Errorf("next version: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := q.InsertVersion(ctx, store.InsertVersionParams{
		ID: id, BusinessID: businessID, ProductID: productID, Version: next.NextVersion, Removed: components == nil,
		ValidFrom: next.ValidFrom, CreatedBy: by.MembershipID,
	}); err != nil {
		return fmt.Errorf("insert version: %w", err)
	}
	for i, c := range components {
		if err := q.InsertVersionItem(ctx, store.InsertVersionItemParams{
			BusinessID: businessID, VersionID: id, ComponentVariantID: c.VariantID, Qty: c.Qty, Sort: int32(i),
		}); err != nil {
			return fmt.Errorf("insert version item: %w", err)
		}
	}
	return nil
}

func lockBundles(ctx context.Context, q *store.Queries, businessID uuid.UUID) error {
	if err := q.LockBundles(ctx, businessID); err != nil {
		return fmt.Errorf("lock bundles: %w", err)
	}
	if _, err := q.LockedBundleRows(ctx, businessID); err != nil {
		return fmt.Errorf("lock bundle rows: %w", err)
	}
	return nil
}

func changed(ctx context.Context, q *store.Queries, businessID, productID uuid.UUID, op string) error {
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: api.EntityBundle, EntityID: productID, Op: op})
}

func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: "bundles", Valid: true}, TargetID: uuid.NullUUID{UUID: target, Valid: true}, Data: raw,
	})
}
