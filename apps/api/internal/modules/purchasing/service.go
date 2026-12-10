package purchasing

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module. It implements api.Service.
type Service struct {
	run         *tenant.Runner
	modules     platform.Modules
	business    platform.Business
	stock       stockapi.PurchaseStock
	ingredients api.Ingredients // nil: ingredients cannot be bought
	now         func() time.Time
	invoice     invoiceDeps // set by WithInvoiceAI; the zero value refuses uploads
}

var _ api.Service = (*Service)(nil)

// NewService returns the service. ingredients may be nil (the module fnb.recipes is optional); now is
// time.Now in production, tests pass a fixed clock.
func NewService(run *tenant.Runner, modules platform.Modules, business platform.Business,
	stock stockapi.PurchaseStock, ingredients api.Ingredients, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{run: run, modules: modules, business: business, stock: stock, ingredients: ingredients, now: now}
}

// active refuses the call when the module is off, inside the caller's transaction. It returns the
// active module keys so a caller can ask whether fnb.recipes is on too.
func (s *Service) active(ctx context.Context, tx pgx.Tx) (map[string]bool, error) {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("purchasing: active modules: %w", err)
	}
	if !keys[api.Key] {
		return nil, api.ErrNotActive.WithDetail("Nyalakan modul Pembelian dan supplier lebih dulu.")
	}
	return keys, nil
}

func (s *Service) read(ctx context.Context, businessID uuid.UUID, fn func(tx pgx.Tx, q *store.Queries, keys map[string]bool) error) error {
	return s.run.ReadTx(tenant.WithBusiness(ctx, businessID), businessID, func(ctx context.Context, tx pgx.Tx) error {
		keys, err := s.active(ctx, tx)
		if err != nil {
			return err
		}
		return fn(tx, store.New(tx), keys)
	})
}

func (s *Service) write(ctx context.Context, businessID uuid.UUID, fn func(tx pgx.Tx, q *store.Queries, keys map[string]bool) error) error {
	return s.run.Tx(tenant.WithBusiness(ctx, businessID), businessID, func(ctx context.Context, tx pgx.Tx) error {
		keys, err := s.active(ctx, tx)
		if err != nil {
			return err
		}
		return fn(tx, store.New(tx), keys)
	})
}

// today is the date in the time zone of the business, as a UTC midnight (what a date column holds).
func (s *Service) today(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) (time.Time, error) {
	name, err := s.business.Timezone(tenant.WithBusiness(ctx, businessID), tx)
	if err != nil {
		return time.Time{}, fmt.Errorf("purchasing: timezone: %w", err)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	y, m, d := s.now().In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), nil
}

// inScope reports whether an outlet is in the caller's scope (nil means every outlet).
func inScope(outlets []uuid.UUID, id uuid.UUID) bool {
	return outlets == nil || slices.Contains(outlets, id)
}

// scopeArgs turns a scope into the (all, list) pair the queries take.
func scopeArgs(outlets []uuid.UUID) (bool, []uuid.UUID) {
	if outlets == nil {
		return true, []uuid.UUID{}
	}
	return false, outlets
}

func text(v string) pgtype.Text { return pgtype.Text{String: v, Valid: v != ""} }

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func limitOf(n int) int32 {
	if n < 1 || n > 200 {
		return 50
	}
	return int32(n)
}

func offsetOf(n int) int32 {
	if n < 0 {
		return 0
	}
	return int32(n)
}

// idSpace derives ids the server writes for a source (receipt line, bill): same source, same id,
// so a retried request cannot write a second row.
var idSpace = uuid.MustParse("3b7d0c52-8a41-4e7e-9a53-7f0e6b1d9c64")

func derivedID(parts ...string) uuid.UUID {
	key := ""
	for _, p := range parts {
		key += p + "/"
	}
	return uuid.NewSHA1(idSpace, []byte(key))
}

// nextNumber draws the next document number of a kind ("PO", "GR") for the business. The advisory
// lock makes the count safe: documents are never deleted, so count + 1 is unique.
func nextNumber(ctx context.Context, q *store.Queries, businessID uuid.UUID, kind string) (string, error) {
	if err := q.LockNumbers(ctx, store.LockNumbersParams{BusinessID: businessID.String(), Kind: kind}); err != nil {
		return "", fmt.Errorf("purchasing: lock %s numbers: %w", kind, err)
	}
	var n int64
	var err error
	switch kind {
	case "GR":
		n, err = q.CountReceipts(ctx, businessID)
	case "PR":
		n, err = q.CountReturns(ctx, businessID)
	default:
		n, err = q.CountOrders(ctx, businessID)
	}
	if err != nil {
		return "", fmt.Errorf("purchasing: count %s: %w", kind, err)
	}
	return fmt.Sprintf("%s-%05d", kind, n+1), nil
}

// publish writes an event in the caller's transaction.
func publish(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, typ string, outlet uuid.UUID, actor uuid.NullUUID, at time.Time, payload map[string]any) error {
	ev, err := events.New(typ, businessID, payload)
	if err != nil {
		return err
	}
	ev.OutletID, ev.ActorID = nullID(outlet), actor
	if !at.IsZero() {
		ev.OccurredAt = at.UTC()
	}
	return events.Publish(ctx, tx, ev)
}
