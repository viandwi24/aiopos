package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// SupportOptions are the tunables of support access (docs/PROJECT.md assumptions).
type SupportOptions struct {
	// MaxHours is the longest grant an owner can give (default 72, at most 168: the database
	// refuses longer).
	MaxHours int
	Now      func() time.Time
}

// Support is the implementation of api.SupportAccess (US-152, multitenancy.md section 4).
type Support struct {
	run *tenant.Runner
	opt SupportOptions
}

var _ api.SupportAccess = (*Support)(nil)

// DefaultSupportMaxHours is the longest grant unless configured otherwise.
const DefaultSupportMaxHours = 72

// NewSupport returns the support access service.
func NewSupport(run *tenant.Runner, opt SupportOptions) *Support {
	if opt.MaxHours <= 0 {
		opt.MaxHours = DefaultSupportMaxHours
	}
	opt.MaxHours = min(opt.MaxHours, 168)
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Support{run: run, opt: opt}
}

const supportListLimit = 20

// List implements api.SupportAccess.
func (s *Support) List(ctx context.Context, businessID uuid.UUID) ([]api.SupportGrant, error) {
	var out []api.SupportGrant
	now := s.opt.Now()
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListSupportGrants(ctx, store.ListSupportGrantsParams{BusinessID: businessID, RowLimit: supportListLimit})
		if err != nil {
			return fmt.Errorf("list support grants: %w", err)
		}
		out = make([]api.SupportGrant, 0, len(rows))
		for _, r := range rows {
			g := grantOf(store.GetSupportGrantForUpdateRow{
				ID: r.ID, GrantedBy: r.GrantedBy, Access: r.Access, Note: r.Note, StartsAt: r.StartsAt,
				ExpiresAt: r.ExpiresAt, RevokedAt: r.RevokedAt, RevokedBy: r.RevokedBy, CreatedAt: r.CreatedAt,
			}, now)
			g.GrantedByName, g.RevokedByName = r.GrantedByName.String, r.RevokedByName.String
			out = append(out, g)
		}
		return nil
	})
	return out, err
}

// Grant implements api.SupportAccess.
func (s *Support) Grant(ctx context.Context, businessID, id uuid.UUID, hours int, note string, by api.Actor) (api.SupportGrant, error) {
	if !by.MembershipID.Valid {
		return api.SupportGrant{}, fmt.Errorf("support grant: a membership is required")
	}
	if hours < 1 || hours > s.opt.MaxHours {
		return api.SupportGrant{}, apperr.ErrValidation.WithField("hours", "out_of_range",
			fmt.Sprintf("Lama akses 1 sampai %d jam", s.opt.MaxHours))
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 500 {
		return api.SupportGrant{}, apperr.ErrValidation.WithField("note", "too_long", "Catatan paling banyak 500 karakter")
	}
	now := s.opt.Now().UTC()
	var out api.SupportGrant
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended('support_access:' || $1::text, 0))", businessID); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		active, err := q.ActiveSupportGrants(ctx, store.ActiveSupportGrantsParams{BusinessID: businessID, At: now})
		if err != nil {
			return fmt.Errorf("active grants: %w", err)
		}
		if len(active) > 0 {
			return api.ErrSupportActive
		}
		row, err := q.InsertSupportGrant(ctx, store.InsertSupportGrantParams{
			ID: id, BusinessID: businessID, GrantedBy: by.MembershipID.UUID, GrantedByUser: by.UserID,
			Note: pgtype.Text{String: note, Valid: note != ""}, StartsAt: now, ExpiresAt: now.Add(time.Duration(hours) * time.Hour),
		})
		if err != nil {
			if uniqueViolation(err) {
				return apperr.ErrConflict
			}
			return fmt.Errorf("insert support grant: %w", err)
		}
		if err := writeAudit(ctx, q, businessID, by, api.ActionSupportGranted, api.AuditTargetSupportAccess, id,
			map[string]any{"hours": hours, "expires_at": row.ExpiresAt, "note": note}); err != nil {
			return err
		}
		out = grantOf(store.GetSupportGrantForUpdateRow(row), now)
		return nil
	})
	return out, err
}

// Revoke implements api.SupportAccess.
func (s *Support) Revoke(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.SupportGrant, error) {
	now := s.opt.Now().UTC()
	var out api.SupportGrant
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetSupportGrantForUpdate(ctx, store.GetSupportGrantForUpdateParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrSupportNotFound
		}
		if err != nil {
			return fmt.Errorf("read support grant: %w", err)
		}
		if grantOf(row, now).Status != api.SupportActive {
			out = grantOf(row, now) // already over: nothing to do
			return nil
		}
		if err := q.RevokeSupportGrant(ctx, store.RevokeSupportGrantParams{
			BusinessID: businessID, ID: id, RevokedAt: &now, RevokedBy: by.MembershipID,
		}); err != nil {
			return fmt.Errorf("revoke support grant: %w", err)
		}
		if err := writeAudit(ctx, q, businessID, by, api.ActionSupportRevoked, api.AuditTargetSupportAccess, id, map[string]any{}); err != nil {
			return err
		}
		row.RevokedAt, row.RevokedBy = &now, by.MembershipID
		out = grantOf(row, now)
		return nil
	})
	return out, err
}

// Use implements api.SupportAccess.
func (s *Support) Use(ctx context.Context, businessID uuid.UUID, staffRef, what string) (api.SupportGrant, error) {
	now := s.opt.Now().UTC()
	var out api.SupportGrant
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		active, err := q.ActiveSupportGrants(ctx, store.ActiveSupportGrantsParams{BusinessID: businessID, At: now})
		if err != nil {
			return fmt.Errorf("active grants: %w", err)
		}
		if len(active) == 0 {
			return api.ErrSupportNoGrant
		}
		g := store.GetSupportGrantForUpdateRow(active[0])
		if err := writeAudit(ctx, q, businessID, api.Actor{}, api.ActionSupportUsed, api.AuditTargetSupportAccess, g.ID,
			map[string]any{"support_staff": staffRef, "what": what}); err != nil {
			return err
		}
		out = grantOf(g, now)
		return nil
	})
	return out, err
}

func grantOf(r store.GetSupportGrantForUpdateRow, now time.Time) api.SupportGrant {
	g := api.SupportGrant{
		ID: r.ID, Access: r.Access, Note: r.Note.String, StartsAt: r.StartsAt, ExpiresAt: r.ExpiresAt,
		RevokedAt: r.RevokedAt, CreatedAt: r.CreatedAt, Status: api.SupportActive,
	}
	switch {
	case r.RevokedAt != nil:
		g.Status = api.SupportRevoked
	case !now.Before(r.ExpiresAt) || now.Before(r.StartsAt):
		g.Status = api.SupportExpired
	}
	return g
}
