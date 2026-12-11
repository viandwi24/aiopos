// The provider registry and the routing of QRIS charges (PKG-03). More than one provider sits behind
// the same adapter interface; a business routes its QRIS method to a primary and an optional fallback.
// Rules that prevent a double charge: docs/architecture/payments.md section 6.

package payments

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/tenant"
)

// registry holds the adapters compiled in and configured, by code. def is the server default
// (PAYMENT_PROVIDER): the provider of a method without a route.
type registry struct {
	byCode map[string]provider.Provider
	def    provider.Provider
}

func newRegistry(def provider.Provider, extra []provider.Provider) *registry {
	r := &registry{byCode: map[string]provider.Provider{}, def: def}
	if def != nil {
		r.byCode[def.Code()] = def
	}
	for _, p := range extra {
		if p != nil {
			r.byCode[p.Code()] = p
		}
	}
	return r
}

func (r *registry) get(code string) provider.Provider { return r.byCode[code] }

func (r *registry) codes() []string {
	out := make([]string, 0, len(r.byCode))
	for c := range r.byCode {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// InboxLedger is the "settlement API" of the mock providers: the processed notifications of one
// business and provider in the webhook inbox. It reads the global inbox, so the business filter in the
// query is the only fence between tenants.
func InboxLedger(run *tenant.Runner, providerCode string) provider.Ledger {
	return func(ctx context.Context, businessID uuid.UUID) ([][]byte, error) {
		var out [][]byte
		err := run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			out, err = store.New(tx).ListInboxPayloads(ctx, store.ListInboxPayloadsParams{
				BusinessID: uuid.NullUUID{UUID: businessID, Valid: true}, ProviderCode: providerCode})
			return err
		})
		return out, err
	}
}

// candidate is one provider a charge may be tried on, in order. p is nil when the code is not
// registered in this server (a configuration left behind): it counts as a surely failed attempt.
type candidate struct {
	code string
	p    provider.Provider
	role string
	err  error // why an account-bound provider could not be bound (shown to the owner when nothing else is usable)
}

// plan is the ordered providers for one intent and the fallback rule.
type plan struct {
	cands      []candidate
	fallbackOn string
}

func (c candidate) usable() bool { return c.p != nil && c.p.Capabilities().QRISDynamic }

// planFor reads the route of the method. No route row: the server default alone. A provider that is bound to
// the business's account (Piti) is bound here, inside the transaction: without an active account it is not a
// usable candidate, and when nothing else is usable the owner is told why.
func (s *IntentService) planFor(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, method string) (plan, error) {
	q := store.New(tx)
	rows, err := q.ListRoutesForMethod(ctx, store.ListRoutesForMethodParams{BusinessID: businessID, MethodCode: method})
	if err != nil {
		return plan{}, fmt.Errorf("read routes: %w", err)
	}
	pl := plan{fallbackOn: api.FallbackOnFailure}
	if len(rows) == 0 {
		if s.reg.def != nil {
			pl.cands = []candidate{s.candidate(ctx, tx, businessID, s.reg.def.Code(), "primary")}
		}
	}
	for i, r := range rows {
		if i > 1 {
			break
		}
		role := "primary"
		if r.Priority > 1 {
			role = "fallback"
		} else {
			pl.fallbackOn = r.FallbackOn
		}
		pl.cands = append(pl.cands, s.candidate(ctx, tx, businessID, r.ProviderCode, role))
	}
	var notReady error
	for _, c := range pl.cands {
		if c.usable() {
			return pl, nil
		}
		if c.err != nil && notReady == nil {
			notReady = c.err
		}
	}
	if notReady != nil {
		return plan{}, notReady
	}
	return plan{}, api.ErrProviderUnavailable.WithDetail("Belum ada penyedia QRIS yang aktif. Pakai metode lain.")
}

// candidate builds one candidate; an account-bound provider is bound to the business's account (p nil and err
// set when the business has none that works).
func (s *IntentService) candidate(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, code, role string) candidate {
	p, err := s.bind(ctx, tx, businessID, code)
	return candidate{code: code, p: p, role: role, err: err}
}

// startAt is where a charge resumes: at the provider the intent already names (a resend never goes back
// to an earlier provider), or, when the route changed since, at that provider alone.
func (pl plan) startAt(ctx context.Context, tx pgx.Tx, s *IntentService, businessID uuid.UUID, code string) []candidate {
	for i, c := range pl.cands {
		if c.code == code {
			return pl.cands[i:]
		}
	}
	return []candidate{s.candidate(ctx, tx, businessID, code, "primary")}
}

// firstUsable is the index of the first usable candidate (the provider a new intent is stored with).
func firstUsable(cands []candidate) int {
	for i, c := range cands {
		if c.usable() {
			return i
		}
	}
	return -1
}

// recordAttempt appends one attempt row, inside tx.
func recordAttempt(ctx context.Context, q *store.Queries, businessID, intentID uuid.UUID, c candidate, outcome, detail string) error {
	// The intent row serialises attempts of one intent: two callers never read the same last seq.
	if _, err := q.GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: businessID, ID: intentID}); err != nil {
		return fmt.Errorf("lock intent for attempt: %w", err)
	}
	seq, err := q.LastAttemptSeq(ctx, store.LastAttemptSeqParams{BusinessID: businessID, IntentID: intentID})
	if err != nil {
		return fmt.Errorf("attempt seq: %w", err)
	}
	if seq >= 20 {
		return nil // a runaway resend loop: the audit trail is capped, the flow is not
	}
	id, _ := uuid.NewV7()
	p := store.InsertAttemptParams{ID: id, BusinessID: businessID, IntentID: intentID, Seq: int16(seq + 1),
		ProviderCode: c.code, Role: c.role, Outcome: outcome}
	if detail != "" {
		p.Detail = pgtype.Text{String: truncate(detail, 200), Valid: true}
	}
	if err := q.InsertAttempt(ctx, p); err != nil {
		return fmt.Errorf("insert attempt: %w", err)
	}
	return nil
}

// Attempts implements api.Routing.
func (s *IntentService) Attempts(ctx context.Context, businessID, intentID uuid.UUID) ([]api.Attempt, error) {
	var out []api.Attempt
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListAttempts(ctx, store.ListAttemptsParams{BusinessID: businessID, IntentID: intentID})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, api.Attempt{Seq: int(r.Seq), ProviderCode: r.ProviderCode, Role: r.Role, Outcome: r.Outcome, Detail: r.Detail.String})
		}
		return nil
	})
	return out, err
}
