package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Reasons of the movements of the module sales.marketplace (MOD-11): a sale on a marketplace takes stock like a
// till sale does, and a cancelled marketplace order puts it back. Both are new ledger rows (append only); a
// cancellation never edits the sale.
const (
	ReasonMarketplaceSale   = "marketplace_sale"
	ReasonMarketplaceReturn = "marketplace_return"
)

// ExternalSaleLine is one variant of a marketplace order. LineID is the id of the module's own order line: the
// movement it writes is keyed by it, so recording the same line twice writes one movement (idempotent). Qty is
// decimal text, more than zero.
type ExternalSaleLine struct {
	LineID    uuid.UUID
	VariantID uuid.UUID
	Qty       string
}

// ExternalSale is the stock side of a marketplace order (Return false) or of its cancellation (Return true).
// Number is the order's reference at the marketplace, shown in the movement's note.
type ExternalSale struct {
	OrderID  uuid.UUID
	Number   string
	OutletID uuid.UUID
	Lines    []ExternalSaleLine
	Return   bool
	At       time.Time
}

// ExternalSaleRecorder writes the stock movements of a marketplace order in the caller's transaction, so the
// order and its stock commit or fail together. A variant that is unknown, archived or whose stock is not tracked
// is skipped (a marketplace order is never refused for stock). It returns the lines it wrote a movement for (or
// found already written). Stock may go below zero, like a till sale.
type ExternalSaleRecorder interface {
	RecordExternalSale(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in ExternalSale) ([]uuid.UUID, error)
}
