package broadcast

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
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/provider"
	"pos/api/internal/modules/broadcast/store"
	"pos/api/internal/platform/tenant"
)

// SendPerRun is how many recipients one campaign sends in one pass of the worker (every WorkerEvery). It is our own
// rate limit, not a provider's: 20 per 10 seconds is 120 a minute per campaign (assumption, docs/PROJECT.md).
const SendPerRun = 20

// WorkerEvery is the interval of the job that makes scheduled campaigns' recipients and sends in mock mode.
const WorkerEvery = 10 * time.Second

// Options configure the service. Provider nil leaves the mock mode and the webhook off (manual mode still works).
type Options struct {
	Provider   provider.Provider
	LinkKeys   KeyRing // the consent link keys (BROADCAST_TOKEN_SECRET and retired ones), not SESSION_SECRET
	WebBaseURL string  // where the public pages live, no trailing slash
	Now        func() time.Time
}

// Service implements api.Service.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
	opt     Options
}

var _ api.Service = (*Service)(nil)

// NewService returns the service. modules answers whether the module is on for a business.
func NewService(run *tenant.Runner, modules platform.Modules, opt Options) *Service {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Service{run: run, modules: modules, opt: opt}
}

func (s *Service) now() time.Time { return s.opt.Now().UTC() }

// tx opens a transaction and refuses it when the module is off.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, q *store.Queries) error) error {
	if s.opt.LinkKeys.CurrentID == "" {
		return api.ErrNotConfigured
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return err
		}
		if !on[api.Key] {
			return api.ErrNotActive.WithDetail("Nyalakan modul Broadcast WhatsApp lebih dulu.")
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

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func isPgCode(err error, code string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == code
}

func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgText("broadcast"), TargetID: nullUUID(target), Data: raw,
	})
}

// GetSettings implements api.Service.
func (s *Service) GetSettings(ctx context.Context, businessID uuid.UUID) (api.Settings, error) {
	var out api.Settings
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		var err error
		out, err = readSettings(ctx, q, businessID)
		return err
	})
	return out, err
}

func readSettings(ctx context.Context, q *store.Queries, businessID uuid.UUID) (api.Settings, error) {
	r, err := q.GetSettings(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Settings{ConsentWording: api.DefaultConsentWording, Footer: api.DefaultFooter, IsDefault: true}, nil
	}
	if err != nil {
		return api.Settings{}, fmt.Errorf("broadcast settings: %w", err)
	}
	at := r.UpdatedAt
	return api.Settings{ConsentWording: r.ConsentWording, Footer: r.Footer, UpdatedAt: &at}, nil
}

// SaveSettings implements api.Service.
func (s *Service) SaveSettings(ctx context.Context, businessID uuid.UUID, in api.Settings, by api.Actor) (api.Settings, error) {
	wording, footer := strings.TrimSpace(in.ConsentWording), strings.TrimSpace(in.Footer)
	if n := utf8.RuneCountInString(wording); n < 1 || n > api.MaxWordingLen {
		return api.Settings{}, invalid("consent_wording", "Kalimat persetujuan 1 sampai %d karakter.", api.MaxWordingLen)
	}
	if n := utf8.RuneCountInString(footer); n < 1 || n > api.MaxFooterLen {
		return api.Settings{}, invalid("footer", "Baris kaki 1 sampai %d karakter.", api.MaxFooterLen)
	}
	if !strings.Contains(footer, api.PlaceholderURL) {
		return api.Settings{}, invalid("footer", "Baris kaki harus memuat %s supaya pelanggan bisa berhenti.", api.PlaceholderURL)
	}
	if hasControl(wording) || hasControl(footer) {
		return api.Settings{}, invalid("consent_wording", "Teks memuat karakter yang tidak diizinkan.")
	}
	var out api.Settings
	err := s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		r, err := q.UpsertSettings(ctx, store.UpsertSettingsParams{BusinessID: businessID, ConsentWording: wording, Footer: footer})
		if err != nil {
			return fmt.Errorf("save broadcast settings: %w", err)
		}
		at := r.UpdatedAt
		out = api.Settings{ConsentWording: r.ConsentWording, Footer: r.Footer, UpdatedAt: &at}
		return audit(ctx, q, businessID, by, "broadcast.settings_saved", uuid.Nil, map[string]any{})
	})
	return out, err
}

// Summary implements api.Service.
func (s *Service) Summary(ctx context.Context, businessID uuid.UUID) (api.Summary, error) {
	out := api.Summary{ProviderReady: s.opt.Provider != nil}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		c, err := q.ConsentSummary(ctx, businessID)
		if err != nil {
			return err
		}
		out.OptedIn, out.OptedOut = c.OptedIn, c.OptedOut
		out.WithPhone, err = q.CustomersWithPhone(ctx, businessID)
		return err
	})
	return out, err
}
