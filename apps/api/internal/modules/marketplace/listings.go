package marketplace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/marketplace/api"
	"pos/api/internal/modules/marketplace/provider"
	"pos/api/internal/modules/marketplace/store"
)

func variantRef(id uuid.UUID, product, variant, sku string, track bool) *api.VariantRef {
	if id == uuid.Nil {
		return nil
	}
	return &api.VariantRef{ID: id, ProductName: product, VariantName: variant, SKU: sku, TrackStock: track}
}

func toListing(r store.ListListingsRow) api.Listing {
	l := api.Listing{
		ID: r.ID, ShopID: r.ShopID, ListingRef: r.ListingRef, Title: r.Title, SKU: textPtr(r.Sku), SyncEnabled: r.SyncEnabled,
		PushStatus: r.PushStatus, LastPushAt: r.LastPushAt, LastError: textPtr(r.LastPushError),
		Pending: r.PushPending, Dead: r.PushDead, Attempts: int(r.PushAttempts),
	}
	if r.LastPushedQty.Valid {
		q := int(r.LastPushedQty.Int32)
		l.LastQty = &q
	}
	if r.VariantID.Valid {
		l.Variant = variantRef(r.VariantID.UUID, r.ProductName, r.VariantName, r.VariantSku, r.TrackStock)
	} else {
		l.Suggestion = variantRef(r.SuggestedVariantID, r.SuggestedProductName, r.SuggestedVariantName, "", true)
		if l.Suggestion != nil && l.SKU != nil {
			l.Suggestion.SKU = *l.SKU // equal by definition (any letter case)
		}
	}
	return l
}

func (s *Service) listings(ctx context.Context, q *store.Queries, businessID, shopID uuid.UUID) ([]api.Listing, error) {
	rows, err := q.ListListings(ctx, store.ListListingsParams{BusinessID: businessID, ShopID: shopID})
	if err != nil {
		return nil, fmt.Errorf("list marketplace listings: %w", err)
	}
	out := make([]api.Listing, 0, len(rows))
	for _, r := range rows {
		out = append(out, toListing(r))
	}
	return out, nil
}

// oneListing reads a listing with its status through the shop's list (one query shape for the admin).
func (s *Service) oneListing(ctx context.Context, q *store.Queries, businessID, listingID uuid.UUID) (api.Listing, error) {
	g, err := q.GetListing(ctx, store.GetListingParams{BusinessID: businessID, ID: listingID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Listing{}, api.ErrListingNF
	}
	if err != nil {
		return api.Listing{}, fmt.Errorf("get marketplace listing: %w", err)
	}
	all, err := s.listings(ctx, q, businessID, g.ShopID)
	if err != nil {
		return api.Listing{}, err
	}
	for _, l := range all {
		if l.ID == listingID {
			return l, nil
		}
	}
	return api.Listing{}, api.ErrListingNF
}

// ListingShop implements api.Service: the shop a listing belongs to (for the outlet scope of the caller).
func (s *Service) ListingShop(ctx context.Context, businessID, listingID uuid.UUID) (uuid.UUID, error) {
	var shop uuid.UUID
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		g, err := q.GetListing(ctx, store.GetListingParams{BusinessID: businessID, ID: listingID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrListingNF
		}
		if err != nil {
			return fmt.Errorf("get marketplace listing: %w", err)
		}
		shop = g.ShopID
		return nil
	})
	return shop, err
}

// Listings implements api.Service.
func (s *Service) Listings(ctx context.Context, businessID, shopID uuid.UUID) ([]api.Listing, error) {
	var out []api.Listing
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := s.readShop(ctx, q, businessID, shopID); err != nil {
			return err
		}
		var err error
		out, err = s.listings(ctx, q, businessID, shopID)
		return err
	})
	return out, err
}

// AddListing implements api.Service: a listing typed by hand. The same reference again returns the one that exists.
func (s *Service) AddListing(ctx context.Context, businessID, shopID uuid.UUID, in api.ListingInput) (api.Listing, error) {
	ref, title, sku := strings.TrimSpace(in.ListingRef), strings.TrimSpace(in.Title), strings.TrimSpace(in.SKU)
	if ref == "" || len(ref) > api.MaxRefLen {
		return api.Listing{}, invalid("listing_ref", "Kode listing wajib, paling panjang %d karakter.", api.MaxRefLen)
	}
	if title == "" || utf8.RuneCountInString(title) > api.MaxTitleLen {
		return api.Listing{}, invalid("title", "Judul listing wajib, paling panjang %d karakter.", api.MaxTitleLen)
	}
	if len(sku) > api.MaxRefLen {
		return api.Listing{}, invalid("sku", "SKU paling panjang %d karakter.", api.MaxRefLen)
	}
	if in.ID == uuid.Nil {
		return api.Listing{}, invalid("id", "Id listing wajib (UUIDv7 dari klien).")
	}
	var out api.Listing
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := s.readShop(ctx, q, businessID, shopID); err != nil {
			return err
		}
		n, err := q.InsertListing(ctx, store.InsertListingParams{
			ID: in.ID, BusinessID: businessID, ShopID: shopID, ListingRef: ref, Title: title, Sku: text(sku),
		})
		if err != nil {
			if _, dup := isUnique(err); dup {
				return invalid("id", "Id listing sudah dipakai.")
			}
			return fmt.Errorf("insert marketplace listing: %w", err)
		}
		id := in.ID
		if n == 0 {
			r, err := q.ListingByRef(ctx, store.ListingByRefParams{BusinessID: businessID, ShopID: shopID, ListingRef: ref})
			if err != nil {
				return fmt.Errorf("existing marketplace listing: %w", err)
			}
			id = r.ID
		}
		out, err = s.oneListing(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// ImportListings implements api.Service: the mock marketplace "has" a listing for each tracked variant of the
// business (reference MP-<sku>, same title and SKU), so the equal-SKU suggestion can be tried end to end.
// Listings already there are left alone; the new ones are mapped by SKU at once.
func (s *Service) ImportListings(ctx context.Context, businessID, shopID uuid.UUID) (api.ImportResult, error) {
	var res api.ImportResult
	if s.mock == nil {
		return res, api.ErrProviderOff
	}
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		shop, err := s.readShop(ctx, q, businessID, shopID)
		if err != nil {
			return err
		}
		if shop.ProviderCode != provider.MockCode {
			return api.ErrProviderOff
		}
		items, err := q.CatalogForImport(ctx, store.CatalogForImportParams{BusinessID: businessID, Lim: api.ImportLimit})
		if err != nil {
			return fmt.Errorf("catalog for import: %w", err)
		}
		for _, it := range items {
			title := it.ProductName
			if it.VariantName != "" {
				title += " - " + it.VariantName
			}
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			n, err := q.InsertListing(ctx, store.InsertListingParams{
				ID: id, BusinessID: businessID, ShopID: shopID, ListingRef: "MP-" + it.Sku, Title: title, Sku: text(it.Sku),
			})
			if err != nil {
				return fmt.Errorf("import marketplace listing: %w", err)
			}
			res.Added += int(n)
		}
		mapped, err := s.autoMap(ctx, q, businessID, shopID)
		res.Mapped = mapped
		return err
	})
	return res, err
}

func (s *Service) autoMap(ctx context.Context, q *store.Queries, businessID, shopID uuid.UUID) (int, error) {
	ids, err := q.AutoMapListings(ctx, store.AutoMapListingsParams{BusinessID: businessID, ShopID: shopID})
	if err != nil {
		return 0, fmt.Errorf("auto map listings: %w", err)
	}
	for _, id := range ids {
		if err := s.enqueueListing(ctx, q, businessID, id, false); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// AutoMap implements api.Service.
func (s *Service) AutoMap(ctx context.Context, businessID, shopID uuid.UUID) (int, error) {
	n := 0
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := s.readShop(ctx, q, businessID, shopID); err != nil {
			return err
		}
		var err error
		n, err = s.autoMap(ctx, q, businessID, shopID)
		return err
	})
	return n, err
}

// MapListing implements api.Service.
func (s *Service) MapListing(ctx context.Context, businessID, listingID uuid.UUID, variantID *uuid.UUID) (api.Listing, error) {
	var out api.Listing
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetListing(ctx, store.GetListingParams{BusinessID: businessID, ID: listingID}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrListingNF
		} else if err != nil {
			return err
		}
		var v uuid.NullUUID
		if variantID != nil {
			vr, err := q.VariantForMapping(ctx, store.VariantForMappingParams{BusinessID: businessID, ID: *variantID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (vr.Archived || vr.ProductArchived)) {
				return invalid("variant_id", "Produk tidak ditemukan.")
			}
			if err != nil {
				return err
			}
			v = nullUUID(*variantID)
		}
		if err := q.SetListingMapping(ctx, store.SetListingMappingParams{BusinessID: businessID, ID: listingID, VariantID: v}); err != nil {
			if c, dup := isUnique(err); dup && c == "marketplace_listings_variant" {
				return api.ErrVariantTaken
			}
			return fmt.Errorf("map marketplace listing: %w", err)
		}
		if v.Valid {
			if err := s.enqueueListing(ctx, q, businessID, listingID, false); err != nil {
				return err
			}
		}
		var err error
		out, err = s.oneListing(ctx, q, businessID, listingID)
		return err
	})
	return out, err
}

// SetSync implements api.Service.
func (s *Service) SetSync(ctx context.Context, businessID, listingID uuid.UUID, enabled bool) (api.Listing, error) {
	var out api.Listing
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetListing(ctx, store.GetListingParams{BusinessID: businessID, ID: listingID}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrListingNF
		} else if err != nil {
			return err
		}
		if err := q.SetListingSync(ctx, store.SetListingSyncParams{BusinessID: businessID, ID: listingID, SyncEnabled: enabled}); err != nil {
			return err
		}
		if enabled {
			if err := s.enqueueListing(ctx, q, businessID, listingID, false); err != nil {
				return err
			}
		} else if err := q.DeletePushJobByListing(ctx, store.DeletePushJobByListingParams{BusinessID: businessID, ListingID: listingID}); err != nil {
			return err
		}
		var err error
		out, err = s.oneListing(ctx, q, businessID, listingID)
		return err
	})
	return out, err
}

// PushNow implements api.Service.
func (s *Service) PushNow(ctx context.Context, businessID, listingID uuid.UUID) (api.Listing, error) {
	var out api.Listing
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		l, err := q.GetListing(ctx, store.GetListingParams{BusinessID: businessID, ID: listingID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrListingNF
		}
		if err != nil {
			return err
		}
		if !l.VariantID.Valid {
			return invalid("listing", "Hubungkan listing ke produk dulu.")
		}
		if err := s.enqueueListing(ctx, q, businessID, listingID, true); err != nil {
			return err
		}
		out, err = s.oneListing(ctx, q, businessID, listingID)
		return err
	})
	return out, err
}

// PushLog implements api.Service.
func (s *Service) PushLog(ctx context.Context, businessID, listingID uuid.UUID, limit int) ([]api.PushLogEntry, error) {
	if limit <= 0 || limit > api.MaxPushLogLimit {
		limit = api.MaxPushLogLimit
	}
	var out []api.PushLogEntry
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetListing(ctx, store.GetListingParams{BusinessID: businessID, ID: listingID}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrListingNF
		} else if err != nil {
			return err
		}
		rows, err := q.ListPushLog(ctx, store.ListPushLogParams{BusinessID: businessID, ListingID: listingID, Lim: int32(limit)})
		if err != nil {
			return fmt.Errorf("marketplace push log: %w", err)
		}
		out = make([]api.PushLogEntry, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.PushLogEntry{
				ID: r.ID, IdempotencyKey: r.IdempotencyKey, Qty: int(r.Qty), Status: r.Status, Attempt: int(r.Attempt),
				Error: textPtr(r.Error), At: r.CreatedAt,
			})
		}
		return nil
	})
	return out, err
}

// Variants implements api.Service: the picker of the mapping table.
func (s *Service) Variants(ctx context.Context, businessID uuid.UUID, search string) ([]api.VariantRef, error) {
	var out []api.VariantRef
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.SearchVariants(ctx, store.SearchVariantsParams{BusinessID: businessID, Search: strings.TrimSpace(search), Lim: 30})
		if err != nil {
			return fmt.Errorf("search variants: %w", err)
		}
		out = make([]api.VariantRef, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.VariantRef{ID: r.ID, ProductName: r.ProductName, VariantName: r.VariantName, SKU: r.Sku, TrackStock: r.TrackStock})
		}
		return nil
	})
	return out, err
}
