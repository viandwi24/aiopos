package loyalty

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module. It implements api.Service.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
}

var _ api.Service = (*Service)(nil)

// NewService returns the admin service. modules answers whether the module is on for a business.
func NewService(run *tenant.Runner, modules platform.Modules) *Service {
	return &Service{run: run, modules: modules}
}

// ProgramID is the id of the one "loyalty_program" record of a business in change_log.
func ProgramID(businessID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(businessID, []byte("loyalty_program"))
}

// Maximum page sizes of the lists.
const (
	maxMembers = 100
	maxLedger  = 100
)

// run opens a transaction and refuses it when the module is off. write=false uses a read transaction.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return err
		}
		if !on[api.Key] {
			return api.ErrNotActive.WithDetail("Nyalakan modul Loyalti dan promo lebih dulu.")
		}
		return fn(ctx, tx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func invalid(field, format string, args ...any) error {
	return api.ErrInvalid.WithDetail(format, args...).WithField(field, "invalid", fmt.Sprintf(format, args...))
}

func uniqueViolation(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && (constraint == "" || pg.ConstraintName == constraint)
}

func foreignKeyViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}

func (s *Service) audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgText("loyalty"), TargetID: uuid.NullUUID{UUID: target, Valid: target != uuid.Nil}, Data: raw,
	})
}

func (s *Service) programChanged(ctx context.Context, q *store.Queries, businessID uuid.UUID) error {
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: businessID, Entity: api.EntityProgram, EntityID: ProgramID(businessID), Op: "upsert",
	})
}

// GetSettings implements api.Service.
func (s *Service) GetSettings(ctx context.Context, businessID uuid.UUID) (api.Settings, error) {
	var out api.Settings
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		out, err = readSettings(ctx, q, businessID)
		return err
	})
	return out, err
}

func readSettings(ctx context.Context, q *store.Queries, businessID uuid.UUID) (api.Settings, error) {
	r, err := q.GetSettings(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		d := DefaultRules
		return api.Settings{
			EarnAmount: d.EarnAmount, EarnPoints: int32(d.EarnPoints), RedeemValue: d.RedeemValue,
			RedeemMinPoints: int32(d.RedeemMinPoints), RedeemMaxBP: int32(d.RedeemMaxBP), IsDefault: true,
		}, nil
	}
	if err != nil {
		return api.Settings{}, fmt.Errorf("settings: %w", err)
	}
	at := r.UpdatedAt
	return api.Settings{
		EarnAmount: r.EarnAmount, EarnPoints: r.EarnPoints, RedeemValue: r.RedeemValue,
		RedeemMinPoints: r.RedeemMinPoints, RedeemMaxBP: r.RedeemMaxBp, UpdatedAt: &at,
	}, nil
}

// SaveSettings implements api.Service.
func (s *Service) SaveSettings(ctx context.Context, businessID uuid.UUID, in api.Settings, by api.Actor) (api.Settings, error) {
	switch {
	case in.EarnAmount < 1 || in.EarnAmount > 1_000_000_000:
		return api.Settings{}, invalid("earn_amount", "Nilai belanja per kelipatan poin harus 1 sampai 1.000.000.000.")
	case in.EarnPoints < 1 || in.EarnPoints > 1_000_000:
		return api.Settings{}, invalid("earn_points", "Poin per kelipatan harus 1 sampai 1.000.000.")
	case in.RedeemValue < 1 || in.RedeemValue > 1_000_000:
		return api.Settings{}, invalid("redeem_value", "Nilai satu poin harus Rp1 sampai Rp1.000.000.")
	case in.RedeemMinPoints < 1 || in.RedeemMinPoints > 1_000_000:
		return api.Settings{}, invalid("redeem_min_points", "Minimum tukar poin harus 1 sampai 1.000.000.")
	case in.RedeemMaxBP < 0 || in.RedeemMaxBP > 10_000:
		return api.Settings{}, invalid("redeem_max_bp", "Batas tukar poin harus 0 sampai 10.000 basis poin.")
	}
	var out api.Settings
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		row, err := q.UpsertSettings(ctx, store.UpsertSettingsParams{
			BusinessID: businessID, EarnAmount: in.EarnAmount, EarnPoints: in.EarnPoints, RedeemValue: in.RedeemValue,
			RedeemMinPoints: in.RedeemMinPoints, RedeemMaxBp: in.RedeemMaxBP,
		})
		if err != nil {
			return fmt.Errorf("save settings: %w", err)
		}
		if err := s.programChanged(ctx, q, businessID); err != nil {
			return err
		}
		if err := s.audit(ctx, q, businessID, by, "loyalty.settings_saved", uuid.Nil, map[string]any{
			"earn_amount": in.EarnAmount, "earn_points": in.EarnPoints, "redeem_value": in.RedeemValue,
			"redeem_min_points": in.RedeemMinPoints, "redeem_max_bp": in.RedeemMaxBP,
		}); err != nil {
			return err
		}
		at := row.UpdatedAt
		out = api.Settings{
			EarnAmount: row.EarnAmount, EarnPoints: row.EarnPoints, RedeemValue: row.RedeemValue,
			RedeemMinPoints: row.RedeemMinPoints, RedeemMaxBP: row.RedeemMaxBp, UpdatedAt: &at,
		}
		return nil
	})
	return out, err
}

// ListTiers implements api.Service.
func (s *Service) ListTiers(ctx context.Context, businessID uuid.UUID) ([]api.Tier, error) {
	var out []api.Tier
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListTiers(ctx, businessID)
		if err != nil {
			return fmt.Errorf("tiers: %w", err)
		}
		out = make([]api.Tier, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.Tier{ID: r.ID, Name: r.Name, MinPoints: r.MinPoints, MultiplierBP: r.EarnMultiplierBp})
		}
		return nil
	})
	return out, err
}

func checkTier(in api.TierInput) error {
	name := strings.TrimSpace(in.Name)
	switch {
	case n(name) < 1 || n(name) > 40:
		return invalid("name", "Nama tingkat 1 sampai 40 karakter.")
	case in.MinPoints < 0 || in.MinPoints > MaxPoints:
		return invalid("min_points", "Batas poin tingkat harus 0 sampai %d.", MaxPoints)
	case in.MultiplierBP < 10_000 || in.MultiplierBP > 100_000:
		return invalid("earn_multiplier_bp", "Pengali poin harus 10.000 (1x) sampai 100.000 (10x).")
	}
	return nil
}

func n(s string) int { return utf8.RuneCountInString(s) }

// CreateTier implements api.Service.
func (s *Service) CreateTier(ctx context.Context, businessID, id uuid.UUID, in api.TierInput, by api.Actor) (api.Tier, error) {
	if err := checkTier(in); err != nil {
		return api.Tier{}, err
	}
	if id == uuid.Nil {
		return api.Tier{}, invalid("id", "id wajib (UUID).")
	}
	in.Name = strings.TrimSpace(in.Name)
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if err := q.InsertTier(ctx, store.InsertTierParams{
			ID: id, BusinessID: businessID, Name: in.Name, MinPoints: in.MinPoints, EarnMultiplierBp: in.MultiplierBP,
		}); err != nil {
			if uniqueViolation(err, "loyalty_tiers_min") {
				return api.ErrTierTaken
			}
			if uniqueViolation(err, "") {
				return nil // the same id again: a resend of the same create
			}
			return fmt.Errorf("insert tier: %w", err)
		}
		if err := s.programChanged(ctx, q, businessID); err != nil {
			return err
		}
		return s.audit(ctx, q, businessID, by, "loyalty.tier_created", id, map[string]any{"name": in.Name, "min_points": in.MinPoints})
	})
	if err != nil {
		return api.Tier{}, err
	}
	return api.Tier{ID: id, Name: in.Name, MinPoints: in.MinPoints, MultiplierBP: in.MultiplierBP}, nil
}

// UpdateTier implements api.Service.
func (s *Service) UpdateTier(ctx context.Context, businessID, id uuid.UUID, in api.TierInput, by api.Actor) (api.Tier, error) {
	if err := checkTier(in); err != nil {
		return api.Tier{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.UpdateTier(ctx, store.UpdateTierParams{
			BusinessID: businessID, ID: id, Name: in.Name, MinPoints: in.MinPoints, EarnMultiplierBp: in.MultiplierBP, Archived: in.Archived,
		})
		if err != nil {
			if uniqueViolation(err, "loyalty_tiers_min") {
				return api.ErrTierTaken
			}
			return fmt.Errorf("update tier: %w", err)
		}
		if rows == 0 {
			return api.ErrNotFound
		}
		if err := s.programChanged(ctx, q, businessID); err != nil {
			return err
		}
		return s.audit(ctx, q, businessID, by, "loyalty.tier_changed", id, map[string]any{"name": in.Name, "min_points": in.MinPoints, "archived": in.Archived})
	})
	if err != nil {
		return api.Tier{}, err
	}
	return api.Tier{ID: id, Name: in.Name, MinPoints: in.MinPoints, MultiplierBP: in.MultiplierBP}, nil
}

// ListMembers implements api.Service.
func (s *Service) ListMembers(ctx context.Context, businessID uuid.UUID, qtext string, limit int) ([]api.Member, error) {
	if limit < 1 || limit > maxMembers {
		limit = 50
	}
	var out []api.Member
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		tiers, err := loadTiers(ctx, q, businessID)
		if err != nil {
			return err
		}
		rows, err := q.ListMembers(ctx, store.ListMembersParams{BusinessID: businessID, Q: strings.TrimSpace(qtext), MaxRows: int32(limit)})
		if err != nil {
			return fmt.Errorf("members: %w", err)
		}
		out = make([]api.Member, 0, len(rows))
		for _, r := range rows {
			out = append(out, member(r.CustomerID, r.Name, r.Phone.String, r.Phone.Valid, r.Points, r.LifetimePoints, r.UpdatedAt, r.Active, tiers))
		}
		return nil
	})
	return out, err
}

func member(id uuid.UUID, name, phone string, hasPhone bool, points, lifetime int64, at time.Time, active bool, tiers []Tier) api.Member {
	m := api.Member{CustomerID: id, Name: name, Points: points, LifetimePoints: lifetime, UpdatedAt: at, Active: active}
	if hasPhone {
		m.Phone = &phone
	}
	if t, ok := TierFor(tiers, lifetime); ok {
		tid, _ := uuid.Parse(t.ID)
		m.Tier = &api.Tier{ID: tid, Name: t.Name, MinPoints: t.MinPoints, MultiplierBP: int32(t.MultiplierBP)}
	}
	return m
}

// Member implements api.Service.
func (s *Service) Member(ctx context.Context, businessID, customerID uuid.UUID, before *time.Time, limit int) (api.MemberDetail, error) {
	if limit < 1 || limit > maxLedger {
		limit = 50
	}
	var out api.MemberDetail
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		c, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: businessID, ID: customerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return err
		}
		tiers, err := loadTiers(ctx, q, businessID)
		if err != nil {
			return err
		}
		var points, lifetime int64
		at := time.Time{}
		active := true
		if b, err := q.GetBalance(ctx, store.GetBalanceParams{BusinessID: businessID, CustomerID: customerID}); err == nil {
			points, lifetime, at, active = b.Points, b.LifetimePoints, b.UpdatedAt, b.Active
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		out.Member = member(customerID, c.Name, "", false, points, lifetime, at, active, tiers)
		rows, err := q.LedgerOfCustomer(ctx, store.LedgerOfCustomerParams{
			BusinessID: businessID, CustomerID: customerID, Before: before, MaxRows: int32(limit),
		})
		if err != nil {
			return fmt.Errorf("history: %w", err)
		}
		out.Entries = make([]api.LedgerEntry, 0, len(rows))
		for _, r := range rows {
			e := api.LedgerEntry{ID: r.ID, Kind: r.Kind, Points: r.Points, CreatedAt: r.CreatedAt}
			if r.OrderID.Valid {
				e.OrderID = &r.OrderID.UUID
			}
			if r.RefundID.Valid {
				e.RefundID = &r.RefundID.UUID
			}
			if r.Note.Valid {
				e.Note = &r.Note.String
			}
			out.Entries = append(out.Entries, e)
		}
		if len(rows) == limit {
			next := rows[len(rows)-1].CreatedAt
			out.NextBefore = &next
		}
		return nil
	})
	return out, err
}

// Adjust implements api.Service.
func (s *Service) Adjust(ctx context.Context, businessID, customerID, id uuid.UUID, points int32, note string, by api.Actor) (api.Member, error) {
	note = strings.TrimSpace(note)
	switch {
	case points == 0 || int64(points) > MaxPoints || int64(points) < -MaxPoints:
		return api.Member{}, invalid("points", "Jumlah poin tidak boleh nol dan paling banyak %d.", MaxPoints)
	case n(note) < 1 || n(note) > 200:
		return api.Member{}, invalid("note", "Catatan koreksi wajib diisi (paling banyak 200 karakter).")
	}
	var out api.Member
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		c, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: businessID, ID: customerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return err
		}
		// The id is the client's: the same call sent again (a dropped connection) finds the entry and changes
		// nothing, and answers with the balance as it is.
		applied, after, err := post(ctx, q, businessID, posting{
			Customer: customerID, Kind: kindAdjust, Points: int64(points), Key: "adjust:" + id.String(), ID: id,
			Note: &note, By: by.MembershipID,
		})
		if errors.Is(err, errInsufficient) {
			return invalid("points", "Poin pelanggan tidak cukup untuk dikurangi sebanyak itu.")
		}
		if err != nil {
			return err
		}
		if applied {
			if err := s.audit(ctx, q, businessID, by, "loyalty.points_adjusted", customerID, map[string]any{"points": points, "note": note}); err != nil {
				return err
			}
		}
		tiers, err := loadTiers(ctx, q, businessID)
		if err != nil {
			return err
		}
		active := true
		if b, err := q.GetBalance(ctx, store.GetBalanceParams{BusinessID: businessID, CustomerID: customerID}); err == nil {
			active = b.Active
		}
		out = member(customerID, c.Name, "", false, after.Points, after.Lifetime, time.Now().UTC(), active, tiers)
		return nil
	})
	return out, err
}
