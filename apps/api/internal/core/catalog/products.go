package catalog

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/apperr"
)

// checkIfMatch refuses an edit made from an out-of-date read. An empty header skips the check.
func checkIfMatch(ifMatch string, current store.Product) error {
	v := strings.TrimSpace(ifMatch)
	if v == "" || v == "*" {
		return nil
	}
	v = strings.TrimPrefix(v, "W/")
	if v != (api.Product{UpdatedAt: current.UpdatedAt}).ETag() {
		return apperr.ErrPrecondition.WithDetail("Produk ini sudah diubah orang lain. Muat ulang lalu coba lagi.")
	}
	return nil
}

// activeCategory checks that a category exists in the business and is not archived.
func activeCategory(ctx context.Context, q *store.Queries, biz, id uuid.UUID) error {
	c, err := q.GetCategory(ctx, store.GetCategoryParams{BusinessID: biz, ID: id})
	if err != nil {
		if notFound(err, "") != err {
			return fieldErr("category_id", "not_found", "Kategori tidak ditemukan.")
		}
		return err
	}
	if c.ArchivedAt != nil {
		return fieldErr("category_id", "archived", "Kategori sudah diarsipkan.")
	}
	return nil
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func (s *Service) productChange(ctx context.Context, q *store.Queries, biz, id uuid.UUID) (api.Product, error) {
	p, err := loadOne(ctx, q, biz, id)
	if err != nil {
		return p, err
	}
	return p, change(ctx, q, biz, api.EntityProduct, id, p.Archived)
}

// ListProducts returns a page of products ordered by name.
func (s *Service) ListProducts(ctx context.Context, f api.ListFilter) (api.ProductPage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, api.MaxPage)
	p := store.ListProductsParams{
		IncludeArchived: f.IncludeArchived,
		CategoryID:      nullUUID(f.CategoryID),
		RowLimit:        int32(limit + 1),
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p.Q = pgtype.Text{String: likePattern(q), Valid: true}
	}
	if sku := strings.TrimSpace(f.SKU); sku != "" {
		p.Sku = pgtype.Text{String: sku, Valid: true}
	}
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil {
			return api.ProductPage{}, err
		}
		p.AfterName = pgtype.Text{String: c.N, Valid: true}
		p.AfterID = uuid.NullUUID{UUID: c.I, Valid: true}
	}
	var out api.ProductPage
	err := s.read(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		p.BusinessID = biz
		rows, err := q.ListProducts(ctx, p)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			out.NextCursor = encodeCursor(cursor{N: last.NameKey, I: last.Product.ID})
		}
		ps := make([]store.Product, len(rows))
		for i, r := range rows {
			ps[i] = r.Product
		}
		out.Items, err = assemble(ctx, q, biz, ps)
		return err
	})
	return out, err
}

// GetProduct returns one product with its variants.
func (s *Service) GetProduct(ctx context.Context, id uuid.UUID) (api.Product, error) {
	var out api.Product
	err := s.read(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) (err error) {
		out, err = loadOne(ctx, q, biz, id)
		return err
	})
	return out, err
}

// CreateProduct adds a product with one default variant holding the price.
func (s *Service) CreateProduct(ctx context.Context, in api.CreateProduct) (api.Product, error) {
	if in.ID == uuid.Nil {
		return api.Product{}, fieldErr("id", "required", "Wajib diisi.")
	}
	name, err := text("name", in.Name, api.MaxNameLen, true)
	if err != nil {
		return api.Product{}, err
	}
	if err := price("price", in.Price); err != nil {
		return api.Product{}, err
	}
	if err := optPrice("cost", in.Cost); err != nil {
		return api.Product{}, err
	}
	sku, err := text("sku", in.SKU, api.MaxSKULen, false)
	if err != nil {
		return api.Product{}, err
	}
	barcode, err := text("barcode", in.Barcode, api.MaxBarcodeLen, false)
	if err != nil {
		return api.Product{}, err
	}
	kd := in.Kind
	if kd == "" {
		kd = api.KindItem
	}
	if kd, err = kind(kd); err != nil {
		return api.Product{}, err
	}
	track := kd == api.KindItem
	if in.TrackStock != nil {
		track = *in.TrackStock
	}

	var out api.Product
	err = s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		if in.CategoryID != nil {
			if err := activeCategory(ctx, q, biz, *in.CategoryID); err != nil {
				return err
			}
		}
		sku, err := resolveSKU(ctx, q, biz, sku, uuid.Nil)
		if err != nil {
			return err
		}
		if _, err := q.InsertProduct(ctx, store.InsertProductParams{
			ID: in.ID, BusinessID: biz, CategoryID: nullUUID(in.CategoryID), Name: name,
			Kind: kd, TrackStock: track, TaxExempt: in.TaxExempt, FeeFlag: in.FeeFlag,
		}); err != nil {
			return mapWrite(err)
		}
		v := store.InsertVariantParams{
			ID: uuid.New(), BusinessID: biz, ProductID: in.ID, IsDefault: true, Sku: sku,
			Barcode: pgtype.Text{String: barcode, Valid: barcode != ""}, Price: in.Price.Int64(),
		}
		if in.Cost != nil {
			v.Cost = pgtype.Int8{Int64: in.Cost.Int64(), Valid: true}
		}
		if _, err := q.InsertVariant(ctx, v); err != nil {
			return mapWrite(err)
		}
		out, err = s.productChange(ctx, q, biz, in.ID)
		return err
	})
	return out, err
}

// UpdateProduct changes the fields that are set, or archives and restores the product.
func (s *Service) UpdateProduct(ctx context.Context, id uuid.UUID, ifMatch string, in api.UpdateProduct) (api.Product, error) {
	p := store.UpdateProductParams{ID: id}
	changed := false
	if in.Name.Set {
		name, err := text("name", in.Name.Value, api.MaxNameLen, true)
		if err != nil {
			return api.Product{}, err
		}
		p.Name, changed = pgtype.Text{String: name, Valid: true}, true
	}
	if in.Kind.Set {
		k, err := kind(in.Kind.Value)
		if err != nil {
			return api.Product{}, err
		}
		p.Kind, changed = pgtype.Text{String: k, Valid: true}, true
	}
	if in.TrackStock.Set {
		p.TrackStock, changed = pgtype.Bool{Bool: in.TrackStock.Value, Valid: true}, true
	}
	if in.TaxExempt.Set {
		p.TaxExempt, changed = pgtype.Bool{Bool: in.TaxExempt.Value, Valid: true}, true
	}
	if in.FeeFlag.Set {
		p.FeeFlag, changed = pgtype.Bool{Bool: in.FeeFlag.Value, Valid: true}, true
	}
	if in.Archived.Set {
		p.Archived, changed = pgtype.Bool{Bool: in.Archived.Value, Valid: true}, true
	}
	if in.CategoryID.Set {
		p.SetCategory, p.CategoryID, changed = true, nullUUID(in.CategoryID.Value), true
	}
	if in.ImageFileID.Set {
		p.SetImage, p.ImageFileID, changed = true, nullUUID(in.ImageFileID.Value), true
	}

	var out api.Product
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		p.BusinessID = biz
		cur, err := q.GetProductForUpdate(ctx, store.GetProductForUpdateParams{BusinessID: biz, ID: id})
		if err != nil {
			return notFound(err, "Produk")
		}
		if err := checkIfMatch(ifMatch, cur); err != nil {
			return err
		}
		if !changed {
			out, err = loadOne(ctx, q, biz, id)
			return err
		}
		if in.TrackStock.Set && in.TrackStock.Value && !cur.TrackStock {
			isBundle, err := q.ProductIsActiveBundle(ctx, store.ProductIsActiveBundleParams{BusinessID: biz, ProductID: id})
			if err != nil {
				return err
			}
			if isBundle {
				return api.ErrBundleTracksStock
			}
		}
		if in.CategoryID.Set && in.CategoryID.Value != nil {
			if err := activeCategory(ctx, q, biz, *in.CategoryID.Value); err != nil {
				return err
			}
		}
		// Variants may be archived while the product is archived. Restoring it then would put a
		// product on the cashier's grid that cannot be sold.
		if in.Archived.Set && !in.Archived.Value && cur.ArchivedAt != nil {
			n, err := q.CountActiveVariants(ctx, store.CountActiveVariantsParams{BusinessID: biz, ProductID: id})
			if err != nil {
				return err
			}
			if n == 0 {
				return api.ErrNoActiveVariant
			}
		}
		if _, err := q.UpdateProduct(ctx, p); err != nil {
			return mapImageErr(err)
		}
		out, err = s.productChange(ctx, q, biz, id)
		return err
	})
	return out, err
}

// mapImageErr turns the database refusing a photo (another business's file, a logo, an archived file) into
// a 422 on image_file_id instead of a 500.
func mapImageErr(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	if (pg.Code == "23503" && strings.Contains(pg.ConstraintName, "image_file")) ||
		(pg.Code == "P0001" && strings.Contains(pg.Message, "image_file_id")) {
		return fieldErr("image_file_id", "invalid", "Berkas foto tidak ditemukan. Unggah fotonya lagi.")
	}
	return err
}
