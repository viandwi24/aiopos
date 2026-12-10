package catalog

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/money"
)

func toVariant(v store.ProductVariant) api.Variant {
	out := api.Variant{
		ID: v.ID, Name: v.Name, IsDefault: v.IsDefault, SKU: v.Sku,
		Price: money.IDR(v.Price), Archived: v.ArchivedAt != nil,
	}
	if v.Barcode.Valid {
		b := v.Barcode.String
		out.Barcode = &b
	}
	if v.Cost.Valid {
		c := money.IDR(v.Cost.Int64)
		out.Cost = &c
	}
	return out
}

// assemble attaches variants and modifier links to products with two queries, however many
// products there are.
func assemble(ctx context.Context, q *store.Queries, biz uuid.UUID, rows []store.Product) ([]api.Product, error) {
	out := make([]api.Product, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, p := range rows {
		ids[i] = p.ID
	}
	variants, err := q.ListVariantsOfProducts(ctx, store.ListVariantsOfProductsParams{BusinessID: biz, ProductIds: ids})
	if err != nil {
		return nil, err
	}
	links, err := q.ListModifierGroupLinks(ctx, store.ListModifierGroupLinksParams{BusinessID: biz, ProductIds: ids})
	if err != nil {
		return nil, err
	}
	vByProduct := map[uuid.UUID][]api.Variant{}
	for _, v := range variants {
		vByProduct[v.ProductID] = append(vByProduct[v.ProductID], toVariant(v))
	}
	gByProduct := map[uuid.UUID][]uuid.UUID{}
	for _, l := range links {
		gByProduct[l.ProductID] = append(gByProduct[l.ProductID], l.GroupID)
	}
	for _, p := range rows {
		ap := api.Product{
			ID: p.ID, Name: p.Name, Kind: p.Kind, TrackStock: p.TrackStock, TaxExempt: p.TaxExempt, FeeFlag: p.FeeFlag,
			Variants: vByProduct[p.ID], ModifierGroupIDs: gByProduct[p.ID],
			Archived: p.ArchivedAt != nil, UpdatedAt: p.UpdatedAt,
		}
		if ap.Variants == nil {
			ap.Variants = []api.Variant{}
		}
		if ap.ModifierGroupIDs == nil {
			ap.ModifierGroupIDs = []uuid.UUID{}
		}
		if p.CategoryID.Valid {
			c := p.CategoryID.UUID
			ap.CategoryID = &c
		}
		if p.ImageFileID.Valid {
			f := p.ImageFileID.UUID
			ap.ImageFileID = &f
		}
		out = append(out, ap)
	}
	return out, nil
}

// loadOne reads a product back after a write, in the same transaction.
func loadOne(ctx context.Context, q *store.Queries, biz, id uuid.UUID) (api.Product, error) {
	p, err := q.GetProduct(ctx, store.GetProductParams{BusinessID: biz, ID: id})
	if err != nil {
		return api.Product{}, notFound(err, "Produk")
	}
	ps, err := assemble(ctx, q, biz, []store.Product{p})
	if err != nil {
		return api.Product{}, err
	}
	return ps[0], nil
}

// cursor is the position after the last product of a page: the lowercase name used for ordering
// and the id that breaks ties.
type cursor struct {
	N string    `json:"n"`
	I uuid.UUID `json:"i"`
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil || c.I == uuid.Nil {
		return cursor{}, apperr.ErrBadRequest.WithDetail("Kursor tidak valid.")
	}
	return c, nil
}

// skuAlphabet leaves out 0/O and 1/I so a generated SKU can be read out loud.
const skuAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomSKU() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("SKU-")
	for _, x := range b {
		sb.WriteByte(skuAlphabet[int(x)%len(skuAlphabet)])
	}
	return sb.String(), nil
}

// resolveSKU validates a typed SKU or generates a free one. exclude is the variant being edited.
func resolveSKU(ctx context.Context, q *store.Queries, biz uuid.UUID, typed string, exclude uuid.UUID) (string, error) {
	if typed != "" {
		used, err := q.SkuInUse(ctx, store.SkuInUseParams{BusinessID: biz, Sku: typed, ExcludeID: exclude})
		if err != nil {
			return "", err
		}
		if used {
			return "", api.ErrSKUTaken
		}
		return typed, nil
	}
	for range 8 {
		sku, err := randomSKU()
		if err != nil {
			return "", err
		}
		used, err := q.SkuInUse(ctx, store.SkuInUseParams{BusinessID: biz, Sku: sku, ExcludeID: exclude})
		if err != nil {
			return "", err
		}
		if !used {
			return sku, nil
		}
	}
	return "", apperr.ErrInternal.WithDetail("Gagal membuat SKU otomatis.")
}
