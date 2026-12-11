// QRIS payment intents of a device (CORE-17, docs/specs/payments.md): create, read, cancel.
// The webhook path is webhook.go, the orphan screen (US-064) orphans.go.

package payments

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/secretbox"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

// maxAmount bounds one intent, like one payment of a sale (core/sales payload).
const maxAmount = 2_000_000_000

// chargeTimeout bounds the provider call that makes a charge (payments.md section 3 rule 7).
const chargeTimeout = 5 * time.Second

// IntentOptions configures the QRIS flow. Provider nil means QRIS is off (PAYMENT_PROVIDER=none):
// creating an intent answers 503 and webhooks 404.
type IntentOptions struct {
	// Provider is the server default (PAYMENT_PROVIDER): the provider of a method without a route.
	Provider provider.Provider
	// Providers are the other registered providers (PKG-03), reachable through routes and their webhook address.
	Providers   []provider.Provider
	TTL         time.Duration // intent lifetime; api.DefaultIntentTTL when zero
	OrphanAfter time.Duration // grace before captured, unused money is an orphan; api.DefaultOrphanAfter when zero
	// Simulator switches on POST /v1/payments/mock/simulate. Only with the Mock provider.
	Simulator bool
	Now       func() time.Time
	Log       *slog.Logger
	// Secrets seals and opens a business's own gateway keys (CORE-38); nil: own keys are off.
	Secrets *secretbox.Box
	// Modules answers whether the module of an own-keys provider is on for a business; nil: not checked (tests).
	Modules platformapi.Modules
	// PublicBaseURL is the public address of the API, for the webhook URL shown to the owner.
	PublicBaseURL string
	// Production refuses test-mode keys of a business (CORE-38); SkipWebhookCheck is the dev fake (PITI_FAKE), which has no
	// dashboard to set an address in.
	Production, SkipWebhookCheck bool
}

// IntentService implements api.Intents.
type IntentService struct {
	run *tenant.Runner
	opt IntentOptions
	reg *registry

	regLimit  registrationLimiter
	checkedAt sync.Map // intent id -> last time Piti was asked about it (1 check per 5 s per payment)
}

var (
	_ api.Intents        = (*IntentService)(nil)
	_ api.GuestCharges   = (*IntentService)(nil)
	_ api.Routing        = (*IntentService)(nil)
	_ api.Reconciliation = (*IntentService)(nil)
)

// NewIntents returns the QRIS intent service.
func NewIntents(run *tenant.Runner, opt IntentOptions) *IntentService {
	if opt.TTL <= 0 {
		opt.TTL = api.DefaultIntentTTL
	}
	if opt.OrphanAfter <= 0 {
		opt.OrphanAfter = api.DefaultOrphanAfter
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	return &IntentService{run: run, opt: opt, reg: newRegistry(opt.Provider, opt.Providers)}
}

func toIntent(r store.PaymentIntent) api.Intent {
	it := api.Intent{
		ID: r.ID, BusinessID: r.BusinessID, OutletID: r.OutletID, DeviceID: r.DeviceID, OrderID: r.OrderID.UUID,
		MethodCode: r.MethodCode, ProviderCode: r.ProviderCode, ProviderRef: r.ProviderRef.String, Amount: r.Amount,
		Status: r.Status, QRPayload: r.QrPayload.String, LateCapture: r.LateCapture, ExpiresAt: r.ExpiresAt,
		CreatedAt: r.CreatedAt, CapturedAt: r.CapturedAt, ClosedAt: r.ClosedAt, QRExpiresAt: r.QrExpiresAt,
	}
	if r.CapturedAmount.Valid {
		v := r.CapturedAmount.Int64
		it.CapturedAmount = &v
	}
	if r.PaymentID.Valid {
		v := r.PaymentID.UUID
		it.PaymentID = &v
	}
	return it
}

// notify tells the creating device that the status changed (SSE payment_intent.status), when tx commits.
func notify(ctx context.Context, tx pgx.Tx, r store.PaymentIntent) error {
	data, err := json.Marshal(map[string]any{"intent_id": r.ID, "status": r.Status})
	if err != nil {
		return err
	}
	outlet, device := r.OutletID, r.DeviceID
	if err := stream.Notify(ctx, tx, stream.Event{
		Type: stream.TypePaymentIntentStatus, BusinessID: r.BusinessID, OutletID: &outlet, DeviceID: &device, Data: data,
	}); err != nil {
		return err
	}
	return publishIntent(ctx, tx, r)
}

// Domain events of an intent that reached an end state (docs/architecture/events.md): modules that wait for the money
// (fnb.qr_order, sales.storefront) move their order on without anyone polling, so a guest who paid and closed the page
// still reaches the till. The payload names the intent and the bill it was made for, never the QR content.
const (
	EventIntentCaptured = "payment_intent.captured"
	EventIntentClosed   = "payment_intent.closed"
)

func publishIntent(ctx context.Context, tx pgx.Tx, r store.PaymentIntent) error {
	var typ string
	switch r.Status {
	case api.IntentCaptured:
		typ = EventIntentCaptured
	case api.IntentExpired, api.IntentCancelled, api.IntentFailed:
		typ = EventIntentClosed
	default:
		return nil
	}
	payload := map[string]any{
		"intent_id": r.ID, "bill_id": r.OrderID.UUID, "status": r.Status, "amount": r.Amount,
		"method_code": r.MethodCode, "provider_code": r.ProviderCode,
	}
	if r.CapturedAmount.Valid {
		payload["captured_amount"] = r.CapturedAmount.Int64
	}
	ev, err := events.New(typ, r.BusinessID, payload)
	if err != nil {
		return err
	}
	ev.OutletID = uuid.NullUUID{UUID: r.OutletID, Valid: true}
	return events.Publish(ctx, tx, ev)
}

// expireIfDue closes a pending intent past its expiry, inside tx. The row must be locked or fresh.
func (s *IntentService) expireIfDue(ctx context.Context, tx pgx.Tx, r store.PaymentIntent) (store.PaymentIntent, error) {
	if r.Status != api.IntentPending || s.opt.Now().Before(r.ExpiresAt) {
		return r, nil
	}
	nr, err := store.New(tx).CloseIntent(ctx, store.CloseIntentParams{Status: api.IntentExpired, BusinessID: r.BusinessID, ID: r.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, fmt.Errorf("expire intent %s: %w", r.ID, err)
	}
	return nr, notify(ctx, tx, nr)
}

// Create implements api.Intents.
func (s *IntentService) Create(ctx context.Context, d api.Device, in api.CreateIntent) (api.Intent, bool, error) {
	return s.create(ctx, d, in, false)
}

// Enabled implements api.GuestCharges: a provider is configured, so a QRIS charge can be made.
func (s *IntentService) Enabled() bool { return s.opt.Provider != nil }

// Simulator implements api.GuestCharges.
func (s *IntentService) Simulator() bool { return s.opt.Simulator }

// CreateGuest implements api.GuestCharges: the intent of a customer who has no device and no cashier (a QR order
// paid on the guest's phone, PAR-11). The device and the creator are the zero id: the intent belongs to the outlet,
// and the till that accepts the order claims it with the ordinary QRIS payment (core/sales/qris.go).
func (s *IntentService) CreateGuest(ctx context.Context, in api.CreateGuestIntent) (api.Intent, error) {
	it, _, err := s.create(ctx, api.Device{BusinessID: in.BusinessID, OutletID: in.OutletID}, api.CreateIntent{
		ID: in.ID, OrderID: in.OrderID, Amount: in.Amount, MethodCode: in.MethodCode,
	}, true)
	return it, err
}

// guestActor is created_by of an intent no cashier made. It is not a member: nothing joins on it.
var guestActor = uuid.MustParse("00000000-0000-0000-0000-00000000fffe")

func (s *IntentService) create(ctx context.Context, d api.Device, in api.CreateIntent, guest bool) (api.Intent, bool, error) {
	if guest && in.ActorID == uuid.Nil {
		in.ActorID = guestActor
	}
	if in.ID == uuid.Nil || in.OrderID == uuid.Nil || in.ActorID == uuid.Nil {
		return api.Intent{}, false, apperr.ErrValidation.WithDetail("id, order_id dan actor_id wajib.")
	}
	if in.Amount <= 0 || in.Amount > maxAmount {
		return api.Intent{}, false, apperr.ErrValidation.WithDetail("Nominal tagihan di luar batas.").
			WithField("amount", "out_of_range", "Nominal harus lebih dari 0.")
	}
	in.MethodCode = strings.TrimSpace(in.MethodCode)
	if in.MethodCode == "" || len(in.MethodCode) > 32 {
		return api.Intent{}, false, apperr.ErrValidation.WithDetail("method_code wajib.")
	}

	var (
		row        store.PaymentIntent
		created    bool
		charge     bool // the provider still has to make the charge
		cands      []candidate
		fallbackOn = api.FallbackOnFailure
	)
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: d.BusinessID, ID: in.ID})
		if err == nil {
			if cur.OrderID.UUID != in.OrderID || cur.Amount != in.Amount || cur.MethodCode != in.MethodCode || cur.DeviceID != d.DeviceID {
				return api.ErrIntentConflict
			}
			if row, err = s.expireIfDue(ctx, tx, cur); err != nil {
				return err
			}
			charge = row.Status == api.IntentPending && !row.ProviderRef.Valid
			if charge {
				// Resume where the intent is: a resend never goes back to an earlier provider.
				pl, perr := s.planFor(ctx, tx, d.BusinessID, row.MethodCode)
				if perr != nil && !errors.Is(perr, api.ErrProviderUnavailable) {
					return perr
				}
				fallbackOn, cands = pl.fallbackOn, pl.startAt(ctx, tx, s, d.BusinessID, row.ProviderCode)
				if perr != nil {
					fallbackOn = api.FallbackOnFailure
				}
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read intent: %w", err)
		}
		if !guest {
			status, err := q.GetMemberStatus(ctx, store.GetMemberStatusParams{BusinessID: d.BusinessID, ID: in.ActorID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
				return api.ErrUnknownActor
			}
			if err != nil {
				return fmt.Errorf("read actor: %w", err)
			}
		}
		m, err := q.GetMethodKind(ctx, store.GetMethodKindParams{BusinessID: d.BusinessID, Code: in.MethodCode})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (m.Kind != api.KindQRIS || !m.Enabled)) {
			return api.ErrMethodUnsupported.WithDetail("Metode %q bukan QRIS yang aktif di usaha ini.", in.MethodCode)
		}
		if err != nil {
			return fmt.Errorf("read method: %w", err)
		}
		pl, err := s.planFor(ctx, tx, d.BusinessID, in.MethodCode)
		if err != nil {
			return err
		}
		first := firstUsable(pl.cands)
		n, err := q.InsertIntent(ctx, store.InsertIntentParams{
			ID: in.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: d.DeviceID,
			OrderID: uuid.NullUUID{UUID: in.OrderID, Valid: true}, MethodCode: in.MethodCode,
			ProviderCode: pl.cands[first].code, Amount: in.Amount, ExpiresAt: s.opt.Now().Add(s.opt.TTL).UTC(),
			CreatedBy: in.ActorID,
		})
		if err != nil {
			return fmt.Errorf("insert intent: %w", err)
		}
		if n == 0 {
			// The id exists in another business (RLS hides it) or a concurrent create won.
			return api.ErrIntentConflict
		}
		if row, err = q.GetIntent(ctx, store.GetIntentParams{BusinessID: d.BusinessID, ID: in.ID}); err != nil {
			return err
		}
		for _, c := range pl.cands[:first] { // a configured provider this server cannot serve
			if err := recordAttempt(ctx, q, d.BusinessID, in.ID, c, api.AttemptFailed, "penyedia tidak terdaftar atau tidak mendukung QRIS"); err != nil {
				return err
			}
		}
		fallbackOn, cands = pl.fallbackOn, pl.cands[first:]
		created, charge = true, true
		return nil
	})
	if err != nil || !charge {
		return toIntent(row), created, err
	}

	// The provider call runs outside any transaction (it may take seconds); the intent is already
	// stored, so a crash here leaves a pending intent that a resend charges again (same reference).
	row, err = s.runCharge(ctx, row, cands, fallbackOn)
	return toIntent(row), created, err
}

// Get implements api.Intents.
func (s *IntentService) Get(ctx context.Context, d api.Device, id uuid.UUID) (api.Intent, error) {
	// The till polls this while the customer pays ("Cek pembayaran"): a charge still pending at a real provider is asked
	// about first (at most once per 5 seconds per payment), so a lost webhook does not leave the sale waiting.
	if err := s.checkIntent(ctx, d.BusinessID, id); err != nil {
		s.opt.Log.Warn("payment status check failed", "intent_id", id, "err", err)
	}
	var out store.PaymentIntent
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		r, err := store.New(tx).GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: d.BusinessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrIntentNotFound
		}
		if err != nil {
			return err
		}
		out, err = s.expireIfDue(ctx, tx, r)
		return err
	})
	return toIntent(out), err
}

// Cancel implements api.Intents.
func (s *IntentService) Cancel(ctx context.Context, d api.Device, id uuid.UUID) (api.Intent, error) {
	var out store.PaymentIntent
	cancelled := false
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		r, err := q.GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: d.BusinessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrIntentNotFound
		}
		if err != nil {
			return err
		}
		if r, err = s.expireIfDue(ctx, tx, r); err != nil {
			return err
		}
		out = r
		if r.Status != api.IntentPending {
			return nil // captured, expired or already closed: answered as it is
		}
		if out, err = q.CloseIntent(ctx, store.CloseIntentParams{Status: api.IntentCancelled, BusinessID: d.BusinessID, ID: id}); err != nil {
			return fmt.Errorf("cancel intent %s: %w", id, err)
		}
		cancelled = true
		return notify(ctx, tx, out)
	})
	if p := s.reg.get(out.ProviderCode); err == nil && cancelled && out.ProviderRef.Valid && p != nil && p.Capabilities().Cancel {
		// Best effort: money that still arrives becomes an orphan payment, never lost.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chargeTimeout)
		if cerr := p.CancelCharge(cctx, out.ProviderRef.String); cerr != nil {
			s.opt.Log.Warn("payment provider cancel failed", "provider", out.ProviderCode, "intent_id", id, "err", cerr)
		}
		cancel()
	}
	return toIntent(out), err
}

// HandleWebhook implements api.Intents. Steps (payments.md section 3): store in the inbox first
// (unique per provider event, so a duplicate is a no-op), verify, find the business through the
// intent the provider names (never from the body's own claims), then apply in that business.
// apply moves the intent for one verified notification. Every branch is idempotent.
// List implements api.Intents.
func (s *IntentService) List(ctx context.Context, businessID uuid.UUID, f api.IntentFilter) ([]api.Intent, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	params := store.ListIntentsParams{BusinessID: businessID, OutletIds: f.Outlets, Lim: int32(limit + 1)}
	if f.Status != "" {
		switch f.Status {
		case api.IntentPending, api.IntentCaptured, api.IntentExpired, api.IntentCancelled, api.IntentFailed:
		default:
			return nil, "", apperr.ErrValidation.WithField("status", "invalid", "Status tidak dikenal.")
		}
		params.Status = pgtype.Text{String: f.Status, Valid: true}
	}
	if f.Cursor != "" {
		at, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, "", apperr.ErrValidation.WithField("cursor", "invalid", "Cursor tidak valid.")
		}
		params.BeforeAt, params.BeforeID = &at, uuid.NullUUID{UUID: id, Valid: true}
	}
	var out []api.Intent
	next := ""
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		expired, err := q.ExpireDueIntents(ctx, businessID)
		if err != nil {
			return fmt.Errorf("expire intents: %w", err)
		}
		for _, r := range expired {
			if err := notify(ctx, tx, r); err != nil {
				return err
			}
		}
		rows, err := q.ListIntents(ctx, params)
		if err != nil {
			return fmt.Errorf("list intents: %w", err)
		}
		if len(rows) > limit {
			last := rows[limit-1]
			next = encodeCursor(last.CreatedAt, last.ID)
			rows = rows[:limit]
		}
		out = make([]api.Intent, 0, len(rows))
		for _, r := range rows {
			out = append(out, toIntent(r))
		}
		return nil
	})
	return out, next, err
}

func encodeCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

func decodeCursor(c string) (time.Time, uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	ts, ids, ok := strings.Cut(string(raw), "|")
	if !ok {
		return time.Time{}, uuid.Nil, errors.New("cursor")
	}
	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	id, err := uuid.Parse(ids)
	return at, id, err
}

// isOrphan: captured money no sale uses, either by its nature or after the grace period.
// Orphans implements api.Intents.
// lockOrphan reads and locks an unresolved orphan of the business that the scope may touch.
// Link implements api.Intents: the money becomes a QRIS payment of the chosen order.
// RefundedOutside implements api.Intents: no money is recorded; the owner gave it back elsewhere.
// Simulate implements api.Intents through the real webhook path: sign, then HandleWebhook.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
