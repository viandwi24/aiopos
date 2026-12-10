package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Reasons of the movements of the module retail.bundles (PAR-17). A bundle is sold as one product whose own stock is
// not tracked, so the core moves nothing for it; the module takes the components. Both are new ledger rows (append
// only); a refund never edits the sale.
const (
	ReasonBundleSale   = "bundle_sale"
	ReasonBundleReturn = "bundle_return"
)

// BundleStockLine is one component of one sold (or refunded) bundle line. LineID is a key of the module's own that is
// unique per component of a line: the movement is keyed by it, so recording it twice writes one movement
// (idempotent). QtyMilli is thousandths of the component's base unit, more than zero.
type BundleStockLine struct {
	LineID    uuid.UUID
	VariantID uuid.UUID
	QtyMilli  int64
}

// BundleStock is the stock side of a paid order with bundles (Return false) or of a refund of them (Return true).
// RefID is the order or the refund. ActorID and DeviceID may be Nil.
type BundleStock struct {
	RefID    uuid.UUID
	OutletID uuid.UUID
	Return   bool
	Lines    []BundleStockLine
	ActorID  uuid.NullUUID
	DeviceID uuid.NullUUID
	At       time.Time
}

// BundleStockRecorder writes the component movements in the caller's transaction. A variant that is unknown,
// archived or whose stock is not tracked is skipped, like in the core. Stock may go below zero.
type BundleStockRecorder interface {
	RecordBundleStock(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in BundleStock) error
}

// BundleComponent is one component of a bundle with its quantity per bundle.
type BundleComponent struct {
	VariantID uuid.UUID
	Qty       int32
}

// BundleComponentsFunc tells another module (the online shop reserving stock) what the bundle products among productIDs
// held at `at`, version-aware like a sale's copy; products that are no bundle (or were removed by then) have no entry.
// It reads in the caller's transaction. The module retail.bundles provides it (bundles.ComponentsAt); the wiring hands it on.
type BundleComponentsFunc func(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, productIDs []uuid.UUID, at time.Time) (map[uuid.UUID][]BundleComponent, error)

// BundleKey is the module key of retail.bundles, for callers that expand bundles only while it is on.
const BundleKey = "retail.bundles"
