// Package tenant is the only way business data is read or written.
//
// Every table of a business is protected by row level security on app.business_id
// (docs/architecture/multitenancy.md section 2). Tx opens a transaction, sets that value for the
// transaction only (set_config(..., true)), runs your function and commits or rolls back. The value
// disappears with the transaction, so a pooled connection never carries one business into the next
// request. Without it a query sees no rows: the failure mode is "nothing", never "everything".
//
// Domain packages never hold a *pgxpool.Pool (scripts/check-boundaries.ts rejects the import); they
// receive a *Runner and call Tx, ReadTx or GlobalTx.
package tenant

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	// ErrMissingBusiness: Tx was called without a business. A bug in the caller, never a client error.
	ErrMissingBusiness = errors.New("tenant: business id is required")
	// ErrNested: Tx was called inside another Tx. One request, one transaction, one business;
	// pass the pgx.Tx you were given down instead.
	ErrNested = errors.New("tenant: transactions cannot be nested; pass the tx down")
)

// Starter is what Runner needs from the pool (satisfied by *pgxpool.Pool and pgx.Tx-less fakes).
type Starter interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Runner opens tenant-scoped transactions.
type Runner struct {
	pool Starter
}

// New returns a Runner over the application pool (role pos_app, db.Open).
func New(pool Starter) *Runner { return &Runner{pool: pool} }

type ctxKey int

const (
	keyBusiness ctxKey = iota // business resolved for the request by auth
	keyActive                 // a transaction is open in this context
)

// WithBusiness records the business a request acts for. Auth sets it from the session or device
// token (never from a request body); domains read it back with BusinessID or call TxCtx.
func WithBusiness(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, keyBusiness, id)
}

// BusinessID returns the business set by WithBusiness.
func BusinessID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(keyBusiness).(uuid.UUID)
	return id, ok && id != uuid.Nil
}

// Func is the body of a transaction. Use the given ctx for every call inside it.
type Func func(ctx context.Context, tx pgx.Tx) error

// Tx runs fn in a read-write transaction scoped to businessID.
func (r *Runner) Tx(ctx context.Context, businessID uuid.UUID, fn Func) error {
	return r.run(ctx, businessID, pgx.TxOptions{}, fn)
}

// TxWithUser is Tx for one business that also switches on the lookup policies of one account
// (db/migrations/0004_auth.sql), so the same transaction can count what the account already owns
// before it writes the new business. The lookup policies grant SELECT only; the write rules of
// the business (RLS on app.business_id) are unchanged.
func (r *Runner) TxWithUser(ctx context.Context, businessID, userID uuid.UUID, fn Func) error {
	return r.run(ctx, businessID, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('app.user_id', $1, true)", userID.String()); err != nil {
			return fmt.Errorf("set user context: %w", err)
		}
		return fn(ctx, tx)
	})
}

// ReadTx is Tx for reads: the database refuses writes, and reports can later be pointed at a replica.
func (r *Runner) ReadTx(ctx context.Context, businessID uuid.UUID, fn Func) error {
	return r.run(ctx, businessID, pgx.TxOptions{AccessMode: pgx.ReadOnly}, fn)
}

// TxCtx is Tx for the business recorded in ctx by WithBusiness.
func (r *Runner) TxCtx(ctx context.Context, fn Func) error {
	id, ok := BusinessID(ctx)
	if !ok {
		return ErrMissingBusiness
	}
	return r.Tx(ctx, id, fn)
}

// GlobalTx runs fn without a business: only tables without row level security are usable
// (users, sessions, ...) plus SECURITY DEFINER functions. Used by auth and webhooks before the
// business is known. Tenant tables look empty here; LookupTx opens the read-only lookups.
func (r *Runner) GlobalTx(ctx context.Context, fn Func) error {
	return r.run(ctx, uuid.Nil, pgx.TxOptions{}, fn, global)
}

// Lookup is the proof a caller holds before its business is known. Each field switches on one
// read-only lookup policy (db/migrations/0004_auth.sql): rows are visible only for the user the
// server just authenticated, or for the device whose token hash it just computed.
type Lookup struct {
	UserID          uuid.UUID // memberships and businesses of this user
	DeviceTokenHash string    // the device holding this token (devices.token_hash)
	ScanOutbox      bool      // unpublished outbox rows of every business (ScanTx only)
	// ReceiptTokenHash: the digital receipt link with this token hash (receipt_links.token_hash,
	// 0022_receipt_links.sql). Shows that one row only, read only; the receipt itself is read in Tx.
	ReceiptTokenHash string
	// PaymentProvider and PaymentProviderRef: the payment intent of this provider charge
	// (payment_intents, policy payment_intent_provider_lookup of 0026_qris_intents_orphans.sql), for a
	// webhook whose signature was verified. Both are needed; the row is read only.
	PaymentProvider    string
	PaymentProviderRef string
	// QRToken: the table whose QR token this is (fnb_qr_tables, policy qr_token_lookup of
	// 0031_fnb_qr_order.sql), for the public order page of module fnb.qr_order. Shows that one row only.
	QRToken string
	// StoreSlug: the online shop with this slug (storefront_settings, policy storefront_slug_lookup of
	// 0055_storefront.sql), for the public shop page of module sales.storefront. Shows that one row only.
	StoreSlug string
	// StoreOrderTokenHash: the online order whose tracking token has this SHA-256 hash (storefront_orders, policy
	// storefront_order_token_lookup of 0055). Shows that one row only.
	StoreOrderTokenHash string
	// ShipmentRef: the shipment a signed courier notification names (storefront_shipments, policy
	// storefront_shipment_lookup of 0056_storefront_shipping.sql). Shows that one row only.
	ShipmentRef string
	// PaymentAccountID: the payment provider account whose own-keys webhook arrived (payment_provider_accounts,
	// policy payment_account_webhook_lookup of 0071_piti_gateway.sql), to read its encrypted secret and business.
	// Shows that one row only, read only.
	PaymentAccountID string
}

// LookupTx is GlobalTx plus the lookup settings of l, transaction-local like app.business_id.
// Used by auth, public receipts and payment webhooks. The transaction is read-write because sessions and counters live beside the
// lookups, but the lookup policies themselves grant SELECT only: no business row can be changed here.
func (r *Runner) LookupTx(ctx context.Context, l Lookup, fn Func) error {
	return r.run(ctx, uuid.Nil, pgx.TxOptions{}, fn, lookupMode(l))
}

// ScanTx is a read-only lookup of unpublished outbox events across businesses, for the dispatcher
// to learn which businesses have work. It sees nothing else; the work itself runs in Tx.
func (r *Runner) ScanTx(ctx context.Context, fn Func) error {
	return r.run(ctx, uuid.Nil, pgx.TxOptions{AccessMode: pgx.ReadOnly}, fn, lookupMode(Lookup{ScanOutbox: true}))
}

// ScanBusinessesTx is a read-only transaction without a business, for background checks that visit
// every business (the daily stock balance check, ADR-0008). RLS shows it no tenant row; it can learn
// business ids only through scan_business_ids() (0025_business_scan.sql). The check of each
// business runs in Tx.
func (r *Runner) ScanBusinessesTx(ctx context.Context, fn Func) error {
	return r.run(ctx, uuid.Nil, pgx.TxOptions{AccessMode: pgx.ReadOnly}, fn, global)
}

type mode struct {
	kind   int
	lookup Lookup
}

var global = mode{kind: 1}

func lookupMode(l Lookup) mode { return mode{kind: 1, lookup: l} }

func (r *Runner) run(ctx context.Context, businessID uuid.UUID, opts pgx.TxOptions, fn Func, m ...mode) (err error) {
	isGlobal := len(m) > 0 && m[0].kind == 1
	if !isGlobal && businessID == uuid.Nil {
		return ErrMissingBusiness
	}
	if ctx.Value(keyActive) != nil {
		return ErrNested
	}

	tx, err := r.pool.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("begin tenant tx: %w", err)
	}
	// Rollback must work even when ctx was cancelled, or the connection returns dirty.
	rollback := func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }
	defer func() {
		if p := recover(); p != nil {
			rollback()
			panic(p)
		}
	}()

	if !isGlobal {
		// $1 is passed as text: the policy casts it, and a malformed value fails loudly there.
		if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", businessID.String()); err != nil {
			rollback()
			return fmt.Errorf("set business context: %w", err)
		}
	}

	if isGlobal {
		if l := m[0].lookup; l.UserID != uuid.Nil {
			if _, err := tx.Exec(ctx, "select set_config('app.user_id', $1, true)", l.UserID.String()); err != nil {
				rollback()
				return fmt.Errorf("set user context: %w", err)
			}
		}
		if l := m[0].lookup; l.DeviceTokenHash != "" {
			if _, err := tx.Exec(ctx, "select set_config('app.device_token_hash', $1, true)", l.DeviceTokenHash); err != nil {
				rollback()
				return fmt.Errorf("set device context: %w", err)
			}
		}
		if l := m[0].lookup; l.ReceiptTokenHash != "" {
			if _, err := tx.Exec(ctx, "select set_config('app.receipt_token_hash', $1, true)", l.ReceiptTokenHash); err != nil {
				rollback()
				return fmt.Errorf("set receipt context: %w", err)
			}
		}
		if l := m[0].lookup; l.PaymentProvider != "" && l.PaymentProviderRef != "" {
			if _, err := tx.Exec(ctx, "select set_config('app.payment_provider', $1, true), set_config('app.payment_provider_ref', $2, true)",
				l.PaymentProvider, l.PaymentProviderRef); err != nil {
				rollback()
				return fmt.Errorf("set payment provider context: %w", err)
			}
		}
		if l := m[0].lookup; l.QRToken != "" {
			if _, err := tx.Exec(ctx, "select set_config('app.qr_token', $1, true)", l.QRToken); err != nil {
				rollback()
				return fmt.Errorf("set qr token context: %w", err)
			}
		}
		for _, kv := range [][2]string{
			{"app.store_slug", m[0].lookup.StoreSlug},
			{"app.store_order_token_hash", m[0].lookup.StoreOrderTokenHash},
			{"app.shipment_ref", m[0].lookup.ShipmentRef},
			{"app.payment_account_id", m[0].lookup.PaymentAccountID},
		} {
			if kv[1] == "" {
				continue
			}
			if _, err := tx.Exec(ctx, "select set_config($1, $2, true)", kv[0], kv[1]); err != nil {
				rollback()
				return fmt.Errorf("set storefront lookup context: %w", err)
			}
		}
		if m[0].lookup.ScanOutbox {
			if _, err := tx.Exec(ctx, "select set_config('app.scan_outbox', 'on', true)"); err != nil {
				rollback()
				return fmt.Errorf("set outbox scan: %w", err)
			}
		}
	}

	if err := fn(context.WithValue(ctx, keyActive, true), tx); err != nil {
		rollback()
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tenant tx: %w", err)
	}
	return nil
}
