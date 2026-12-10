package catalog

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
)

func optText(v *string) pgtype.Text {
	if v == nil || *v == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}

// AddVariant adds a named variant (Large, Less sugar...) to a product.
func (s *Service) AddVariant(ctx context.Context, productID uuid.UUID, in api.CreateVariant) (api.Product, error) {
	if in.ID == uuid.Nil {
		return api.Product{}, fieldErr("id", "required", "Wajib diisi.")
	}
	name, err := text("name", in.Name, api.MaxVariantLen, true)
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
	var out api.Product
	err = s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		if _, err := q.GetProductForUpdate(ctx, store.GetProductForUpdateParams{BusinessID: biz, ID: productID}); err != nil {
			return notFound(err, "Produk")
		}
		sku, err := resolveSKU(ctx, q, biz, sku, uuid.Nil)
		if err != nil {
			return err
		}
		sort, err := q.NextVariantSort(ctx, store.NextVariantSortParams{BusinessID: biz, ProductID: productID})
		if err != nil {
			return err
		}
		v := store.InsertVariantParams{
			ID: in.ID, BusinessID: biz, ProductID: productID, Name: name, Sku: sku,
			Barcode: pgtype.Text{String: barcode, Valid: barcode != ""}, Price: in.Price.Int64(), Sort: sort,
		}
		if in.Cost != nil {
			v.Cost = pgtype.Int8{Int64: in.Cost.Int64(), Valid: true}
		}
		if _, err := q.InsertVariant(ctx, v); err != nil {
			return mapWrite(err)
		}
		if _, err := q.TouchProduct(ctx, store.TouchProductParams{BusinessID: biz, ID: productID}); err != nil {
			return err
		}
		out, err = s.productChange(ctx, q, biz, productID)
		return err
	})
	return out, err
}

// UpdateVariant changes the fields that are set, or archives and restores the variant. The last
// active variant of an active product cannot be archived: archive the product instead.
func (s *Service) UpdateVariant(ctx context.Context, productID, variantID uuid.UUID, ifMatch string, in api.UpdateVariant) (api.Product, error) {
	p := store.UpdateVariantParams{ProductID: productID, ID: variantID}
	if in.Price.Set {
		if err := price("price", in.Price.Value); err != nil {
			return api.Product{}, err
		}
		p.Price = pgtype.Int8{Int64: in.Price.Value.Int64(), Valid: true}
	}
	if in.Cost.Set {
		if err := optPrice("cost", in.Cost.Value); err != nil {
			return api.Product{}, err
		}
		p.SetCost = true
		if in.Cost.Value != nil {
			p.Cost = pgtype.Int8{Int64: in.Cost.Value.Int64(), Valid: true}
		}
	}
	var sku, name string
	if in.SKU.Set {
		var err error
		if sku, err = text("sku", in.SKU.Value, api.MaxSKULen, true); err != nil {
			return api.Product{}, err
		}
		p.Sku = pgtype.Text{String: sku, Valid: true}
	}
	if in.Name.Set {
		var err error
		if name, err = text("name", in.Name.Value, api.MaxVariantLen, false); err != nil {
			return api.Product{}, err
		}
	}
	if in.Barcode.Set {
		barcode := ""
		if in.Barcode.Value != nil {
			var err error
			if barcode, err = text("barcode", *in.Barcode.Value, api.MaxBarcodeLen, false); err != nil {
				return api.Product{}, err
			}
		}
		p.SetBarcode, p.Barcode = true, optText(&barcode)
	}
	if in.Archived.Set {
		p.Archived = pgtype.Bool{Bool: in.Archived.Value, Valid: true}
	}

	var out api.Product
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		p.BusinessID = biz
		prod, err := q.GetProductForUpdate(ctx, store.GetProductForUpdateParams{BusinessID: biz, ID: productID})
		if err != nil {
			return notFound(err, "Produk")
		}
		if err := checkIfMatch(ifMatch, prod); err != nil {
			return err
		}
		cur, err := q.GetVariantForUpdate(ctx, store.GetVariantForUpdateParams{BusinessID: biz, ProductID: productID, ID: variantID})
		if err != nil {
			return notFound(err, "Varian")
		}
		if in.Name.Set {
			if name == "" && !cur.IsDefault {
				return fieldErr("name", "required", "Wajib diisi.")
			}
			p.Name = pgtype.Text{String: name, Valid: true}
		}
		if in.SKU.Set && sku != cur.Sku {
			if _, err := resolveSKU(ctx, q, biz, sku, variantID); err != nil {
				return err
			}
		}
		if in.Archived.Set && in.Archived.Value && cur.ArchivedAt == nil && prod.ArchivedAt == nil {
			n, err := q.CountActiveVariants(ctx, store.CountActiveVariantsParams{BusinessID: biz, ProductID: productID})
			if err != nil {
				return err
			}
			if n <= 1 {
				return api.ErrLastActiveVariant
			}
		}
		if _, err := q.UpdateVariant(ctx, p); err != nil {
			return mapWrite(err)
		}
		if _, err := q.TouchProduct(ctx, store.TouchProductParams{BusinessID: biz, ID: productID}); err != nil {
			return err
		}
		out, err = s.productChange(ctx, q, biz, productID)
		return err
	})
	return out, err
}
