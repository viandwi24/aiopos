package loyalty

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
)

// dateOnly is the layout of the starts_on and ends_on of a promo (business-local calendar dates).
const dateOnly = "2006-01-02"

func parseDate(field string, v *string) (pgtype.Date, error) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return pgtype.Date{}, nil
	}
	t, err := time.Parse(dateOnly, *v)
	if err != nil {
		return pgtype.Date{}, invalid(field, "Tanggal harus berbentuk TTTT-BB-HH.")
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func dateText(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := d.Time.Format(dateOnly)
	return &s
}

func int2Ptr(v pgtype.Int2) *int32 {
	if !v.Valid {
		return nil
	}
	x := int32(v.Int16)
	return &x
}

func nullUUIDPtr(v uuid.NullUUID) *uuid.UUID {
	if !v.Valid {
		return nil
	}
	return &v.UUID
}

// promoParams is a checked PromoInput in the shape the queries want.
type promoParams struct {
	name        string
	starts, end pgtype.Date
	startMin    pgtype.Int2
	endMin      pgtype.Int2
	category    uuid.NullUUID
	product     uuid.NullUUID
}

func checkPromo(in api.PromoInput) (promoParams, error) {
	var p promoParams
	p.name = strings.TrimSpace(in.Name)
	if n(p.name) < 1 || n(p.name) > 60 {
		return p, invalid("name", "Nama promo 1 sampai 60 karakter.")
	}
	var err error
	if p.starts, err = parseDate("starts_on", in.StartsOn); err != nil {
		return p, err
	}
	if p.end, err = parseDate("ends_on", in.EndsOn); err != nil {
		return p, err
	}
	if p.starts.Valid && p.end.Valid && p.starts.Time.After(p.end.Time) {
		return p, invalid("ends_on", "Tanggal selesai tidak boleh sebelum tanggal mulai.")
	}
	if in.DaysMask < 1 || in.DaysMask > 127 {
		return p, invalid("days_mask", "Pilih paling sedikit satu hari.")
	}
	if (in.StartMinute == nil) != (in.EndMinute == nil) {
		return p, invalid("start_minute", "Jam mulai dan jam selesai diisi bersama, atau dikosongkan bersama.")
	}
	if in.StartMinute != nil {
		if *in.StartMinute < 0 || *in.StartMinute > 1439 || *in.EndMinute < 1 || *in.EndMinute > 1440 || *in.StartMinute >= *in.EndMinute {
			return p, invalid("end_minute", "Jam selesai harus sesudah jam mulai (dalam satu hari).")
		}
		p.startMin = pgtype.Int2{Int16: int16(*in.StartMinute), Valid: true}
		p.endMin = pgtype.Int2{Int16: int16(*in.EndMinute), Valid: true}
	}
	if in.MinSubtotal < 0 || in.MinSubtotal > 2_000_000_000 {
		return p, invalid("min_subtotal", "Minimum belanja harus 0 sampai Rp2.000.000.000.")
	}
	switch in.Scope {
	case "order":
		if in.CategoryID != nil || in.ProductID != nil {
			return p, invalid("scope", "Promo untuk seluruh pesanan tidak memakai produk atau kategori.")
		}
	case "items":
		if in.CategoryID != nil && in.ProductID != nil {
			return p, invalid("product_id", "Pilih produk atau kategori, tidak keduanya.")
		}
		if in.CategoryID != nil {
			p.category = uuid.NullUUID{UUID: *in.CategoryID, Valid: true}
		}
		if in.ProductID != nil {
			p.product = uuid.NullUUID{UUID: *in.ProductID, Valid: true}
		}
	default:
		return p, invalid("scope", "Cakupan harus order atau items.")
	}
	switch in.RewardKind {
	case "percent":
		if in.RewardValue < 1 || in.RewardValue > 10_000 {
			return p, invalid("reward_value", "Persen diskon harus 0,01%% sampai 100%% (1 sampai 10.000 basis poin).")
		}
	case "amount":
		if in.RewardValue < 1 || in.RewardValue > 2_000_000_000 {
			return p, invalid("reward_value", "Nominal diskon harus Rp1 sampai Rp2.000.000.000.")
		}
	default:
		return p, invalid("reward_kind", "Jenis hadiah harus percent atau amount.")
	}
	return p, nil
}

type promoRow = store.GetPromoRow

func promoOf(r promoRow) api.Promo {
	return api.Promo{
		ID: r.ID, Name: r.Name, Active: r.Active, StartsOn: dateText(r.StartsOn), EndsOn: dateText(r.EndsOn),
		DaysMask: int32(r.DaysMask), StartMinute: int2Ptr(r.StartMinute), EndMinute: int2Ptr(r.EndMinute),
		MinSubtotal: r.MinSubtotal, MembersOnly: r.MembersOnly, Scope: r.Scope, CategoryID: nullUUIDPtr(r.CategoryID),
		ProductID: nullUUIDPtr(r.ProductID), RewardKind: r.RewardKind, RewardValue: r.RewardValue,
		Archived: r.ArchivedAt != nil, CreatedAt: r.CreatedAt,
	}
}

// ListPromos implements api.Service.
func (s *Service) ListPromos(ctx context.Context, businessID uuid.UUID) ([]api.Promo, error) {
	var out []api.Promo
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListPromos(ctx, businessID)
		if err != nil {
			return fmt.Errorf("promos: %w", err)
		}
		out = make([]api.Promo, 0, len(rows))
		for _, r := range rows {
			out = append(out, promoOf(promoRow(r)))
		}
		return nil
	})
	return out, err
}

func (s *Service) promoChanged(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, archived bool) error {
	op := "upsert"
	if archived {
		op = "archive"
	}
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: api.EntityPromo, EntityID: id, Op: op})
}

// CreatePromo implements api.Service.
func (s *Service) CreatePromo(ctx context.Context, businessID, id uuid.UUID, in api.PromoInput, by api.Actor) (api.Promo, error) {
	p, err := checkPromo(in)
	if err != nil {
		return api.Promo{}, err
	}
	if id == uuid.Nil {
		return api.Promo{}, invalid("id", "id wajib (UUID).")
	}
	var out api.Promo
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if err := q.InsertPromo(ctx, store.InsertPromoParams{
			ID: id, BusinessID: businessID, Name: p.name, Active: in.Active, StartsOn: p.starts, EndsOn: p.end,
			DaysMask: int16(in.DaysMask), StartMinute: p.startMin, EndMinute: p.endMin, MinSubtotal: in.MinSubtotal,
			MembersOnly: in.MembersOnly, Scope: in.Scope, CategoryID: p.category, ProductID: p.product,
			RewardKind: in.RewardKind, RewardValue: in.RewardValue,
		}); err != nil {
			if foreignKeyViolation(err) {
				return invalid("product_id", "Produk atau kategori tidak ditemukan.")
			}
			if uniqueViolation(err, "") {
				return nil // the same id again: a resend of the same create
			}
			return fmt.Errorf("insert promo: %w", err)
		}
		if err := s.promoChanged(ctx, q, businessID, id, false); err != nil {
			return err
		}
		if err := s.audit(ctx, q, businessID, by, "loyalty.promo_created", id, map[string]any{"name": p.name}); err != nil {
			return err
		}
		row, err := q.GetPromo(ctx, store.GetPromoParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		out = promoOf(row)
		return nil
	})
	return out, err
}

// UpdatePromo implements api.Service.
func (s *Service) UpdatePromo(ctx context.Context, businessID, id uuid.UUID, in api.PromoInput, by api.Actor) (api.Promo, error) {
	p, err := checkPromo(in)
	if err != nil {
		return api.Promo{}, err
	}
	var out api.Promo
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.UpdatePromo(ctx, store.UpdatePromoParams{
			BusinessID: businessID, ID: id, Name: p.name, Active: in.Active, StartsOn: p.starts, EndsOn: p.end,
			DaysMask: int16(in.DaysMask), StartMinute: p.startMin, EndMinute: p.endMin, MinSubtotal: in.MinSubtotal,
			MembersOnly: in.MembersOnly, Scope: in.Scope, CategoryID: p.category, ProductID: p.product,
			RewardKind: in.RewardKind, RewardValue: in.RewardValue, Archived: in.Archived,
		})
		if err != nil {
			if foreignKeyViolation(err) {
				return invalid("product_id", "Produk atau kategori tidak ditemukan.")
			}
			return fmt.Errorf("update promo: %w", err)
		}
		if rows == 0 {
			return api.ErrNotFound
		}
		if err := s.promoChanged(ctx, q, businessID, id, in.Archived); err != nil {
			return err
		}
		if err := s.audit(ctx, q, businessID, by, "loyalty.promo_changed", id, map[string]any{"name": p.name, "active": in.Active, "archived": in.Archived}); err != nil {
			return err
		}
		row, err := q.GetPromo(ctx, store.GetPromoParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		out = promoOf(row)
		return nil
	})
	return out, err
}
