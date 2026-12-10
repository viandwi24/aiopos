package fnbqrorder

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	if err := s.on(ctx, tx); err != nil {
		return api.ErrNotActive.WithDetail("Nyalakan modul Pesan lewat QR (dan Meja) lebih dulu.")
	}
	return nil
}

func toTableQR(r store.ListQrTablesRow, ttl int, now time.Time) api.TableQR {
	t := api.TableQR{TableID: r.TableID, OutletID: r.OutletID, Name: r.Name, AreaName: textPtr(r.AreaName), Pending: int(r.Pending)}
	if r.Token.Valid {
		t.Token = r.Token.String
	}
	if r.RotatedAt != nil {
		t.RotatedAt = *r.RotatedAt
		if ttl > 0 {
			exp := r.RotatedAt.Add(time.Duration(ttl) * time.Hour)
			t.ExpiresAt = &exp
			t.Expired = ttlExpired(ttl, *r.RotatedAt, now)
		}
	}
	return t
}

// Overview implements api.Admin. It is a write transaction on purpose: the token of a table that has
// none yet is made now, so the owner needs no setup step.
func (s *Service) Overview(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) (api.Overview, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Overview
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		cfg, err := q.GetQrSettings(ctx, businessID)
		if err != nil {
			return err
		}
		out.Settings = api.Settings{
			Accepting: cfg.Accepting, TokenTTLHours: int(cfg.TokenTtlHours), PayMode: cfg.PayMode, CategoryFilter: cfg.CategoryFilter,
			CategoryIDs: []uuid.UUID{},
		}
		if out.Settings.CategoryIDs, err = q.QrCategoryIDs(ctx, businessID); err != nil {
			return err
		}
		if out.Settings.CategoryIDs == nil {
			out.Settings.CategoryIDs = []uuid.UUID{}
		}
		cats, err := q.AdminQrCategories(ctx, businessID)
		if err != nil {
			return err
		}
		out.Categories = make([]api.AdminCategory, 0, len(cats))
		for _, c := range cats {
			out.Categories = append(out.Categories, api.AdminCategory{ID: c.ID, Name: c.Name})
		}
		prods, err := q.AdminQrProducts(ctx, businessID)
		if err != nil {
			return err
		}
		out.Products = make([]api.AdminProduct, 0, len(prods))
		for _, pr := range prods {
			ap := api.AdminProduct{ID: pr.ID, Name: pr.Name, SoldOut: pr.SoldOut}
			if pr.CategoryID.Valid {
				id := pr.CategoryID.UUID
				ap.CategoryID = &id
			}
			out.Products = append(out.Products, ap)
		}
		if s.payNowReady() {
			if _, err := q.QrQuoteMethod(ctx, businessID); err == nil {
				out.PayNowAvailable = true
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		scopes := []uuid.NullUUID{{}} // nil: every outlet in one query
		if outlets != nil {
			scopes = scopes[:0]
			for _, o := range outlets {
				scopes = append(scopes, nullUUID(o))
			}
		}
		since := s.now().Add(-api.PendingWindow)
		out.Tables = []api.TableQR{}
		for _, o := range scopes {
			rows, err := q.ListQrTables(ctx, store.ListQrTablesParams{BusinessID: businessID, OutletID: o, Since: since})
			if err != nil {
				return err
			}
			for _, r := range rows {
				if !r.Token.Valid {
					if err := s.ensure(ctx, q, businessID, r.TableID); err != nil {
						return err
					}
				}
			}
			if len(rows) > 0 { // read again so the new tokens are in the answer
				if rows, err = q.ListQrTables(ctx, store.ListQrTablesParams{BusinessID: businessID, OutletID: o, Since: since}); err != nil {
					return err
				}
			}
			for _, r := range rows {
				out.Tables = append(out.Tables, toTableQR(r, out.Settings.TokenTTLHours, s.now()))
			}
		}
		return nil
	})
	if err == nil {
		s.reconcile(ctx, place{businessID: businessID}, uuid.Nil)
	}
	return out, err
}

func (s *Service) ensure(ctx context.Context, q *store.Queries, businessID, tableID uuid.UUID) error {
	token, err := NewToken()
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = q.EnsureQrTable(ctx, store.EnsureQrTableParams{ID: id, BusinessID: businessID, TableID: tableID, Token: token})
	return err
}

// SetAccepting implements api.Admin.
func (s *Service) SetAccepting(ctx context.Context, businessID uuid.UUID, accepting bool) error {
	return s.UpdateSettings(ctx, businessID, api.SettingsPatch{Accepting: &accepting})
}

// UpdateSettings implements api.Admin: the switches are read, the patch merged in and the whole row written.
func (s *Service) UpdateSettings(ctx context.Context, businessID uuid.UUID, patch api.SettingsPatch) error {
	if patch.TokenTTLHours != nil && !slices.Contains(api.TokenTTLHours, *patch.TokenTTLHours) {
		return api.ErrInvalidSetting.WithDetail("Masa aktif QR: tanpa batas, 3, 6, 12 atau 24 jam.")
	}
	if patch.PayMode != nil && *patch.PayMode != api.PayLater && *patch.PayMode != api.PayNow {
		return api.ErrInvalidSetting.WithDetail("Mode bayar: later atau now.")
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		cur, err := q.GetQrSettings(ctx, businessID)
		if err != nil {
			return err
		}
		if patch.Accepting != nil {
			cur.Accepting = *patch.Accepting
		}
		if patch.TokenTTLHours != nil {
			cur.TokenTtlHours = int32(*patch.TokenTTLHours)
		}
		if patch.CategoryFilter != nil {
			cur.CategoryFilter = *patch.CategoryFilter
		}
		if patch.PayMode != nil {
			if *patch.PayMode == api.PayNow && cur.PayMode != api.PayNow {
				if !s.payNowReady() {
					return api.ErrPayUnavailable.WithDetail("Penyedia pembayaran QRIS belum menyala.")
				}
				if _, err := q.QrQuoteMethod(ctx, businessID); errors.Is(err, pgx.ErrNoRows) {
					return api.ErrPayUnavailable.WithDetail("Tidak ada metode QRIS yang aktif.")
				} else if err != nil {
					return err
				}
			}
			cur.PayMode = *patch.PayMode
		}
		if patch.CategoryIDs != nil {
			if len(*patch.CategoryIDs) > 500 {
				return api.ErrInvalidSetting.WithDetail("Terlalu banyak kategori.")
			}
			if err := q.ClearQrCategories(ctx, businessID); err != nil {
				return err
			}
			for _, id := range *patch.CategoryIDs {
				n, err := q.AddQrCategory(ctx, store.AddQrCategoryParams{BusinessID: businessID, CategoryID: id})
				if err != nil {
					return err
				}
				if n == 0 {
					return api.ErrInvalidSetting.WithDetail("Kategori %s tidak ada atau sudah diarsipkan.", id)
				}
			}
		}
		if cur.CategoryFilter {
			chosen, err := q.QrCategoryIDs(ctx, businessID)
			if err != nil {
				return err
			}
			if len(chosen) == 0 {
				return api.ErrInvalidSetting.WithDetail("Pilih paling sedikit satu kategori untuk menu QR.")
			}
		}
		ttl := pgtype.Int4{Int32: cur.TokenTtlHours, Valid: cur.TokenTtlHours > 0}
		return q.UpsertQrSettings(ctx, store.UpsertQrSettingsParams{
			BusinessID: businessID, Accepting: cur.Accepting, TokenTtlHours: ttl, PayMode: cur.PayMode, CategoryFilter: cur.CategoryFilter,
		})
	})
}

// SetAvailable implements api.Admin: the quick "Habis" switch. A row means sold out; the catalog and stock are untouched.
func (s *Service) SetAvailable(ctx context.Context, businessID, actorID, productID uuid.UUID, available bool) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		if _, err := q.GetActiveProduct(ctx, store.GetActiveProductParams{BusinessID: businessID, ID: productID}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrProductNotFound
		} else if err != nil {
			return err
		}
		if available {
			_, err := q.ClearSoldOut(ctx, store.ClearSoldOutParams{BusinessID: businessID, ProductID: productID})
			return err
		}
		_, err := q.MarkSoldOut(ctx, store.MarkSoldOutParams{BusinessID: businessID, ProductID: productID, MarkedBy: nullUUID(actorID)})
		return err
	})
}

// Rotate implements api.Admin.
func (s *Service) Rotate(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, tableID uuid.UUID) (api.TableQR, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.TableQR
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		t, err := q.GetTable(ctx, store.GetTableParams{BusinessID: businessID, ID: tableID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.ArchivedAt != nil) {
			return api.ErrTableNotFound
		}
		if err != nil {
			return err
		}
		if err := scope.Check(t.OutletID); err != nil {
			return err
		}
		if err := s.ensure(ctx, q, businessID, tableID); err != nil {
			return err
		}
		token, err := NewToken()
		if err != nil {
			return err
		}
		if _, err := q.RotateQrTable(ctx, store.RotateQrTableParams{BusinessID: businessID, TableID: tableID, Token: token}); err != nil {
			return err
		}
		cfg, err := q.GetQrSettings(ctx, businessID)
		if err != nil {
			return err
		}
		rows, err := q.ListQrTables(ctx, store.ListQrTablesParams{BusinessID: businessID, OutletID: nullUUID(t.OutletID), Since: s.now().Add(-api.PendingWindow)})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.TableID == tableID {
				out = toTableQR(r, int(cfg.TokenTtlHours), s.now())
			}
		}
		return nil
	})
	return out, err
}
