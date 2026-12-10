package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// ReasonPurchaseReturn is stock sent back to a supplier (module inventory.purchasing, PAR-13). It is a new ledger
// row with a negative quantity; ref_type "purchase_return", ref_id the return, ref_line_id the return line.
const ReasonPurchaseReturn = "purchase_return"

// ErrInsufficientStock refuses a return of more than is on the shelf of the outlet.
var ErrInsufficientStock = apperr.New(apperr.KindUnprocessable, "insufficient_stock", "Stok di outlet tidak cukup")

// PurchaseReturnLine is one variant sent back. Qty is decimal text, more than zero. LineID is the id of the
// return line: the movement it writes is keyed by it (idempotent).
type PurchaseReturnLine struct {
	LineID    uuid.UUID
	VariantID uuid.UUID
	Qty       string
}

// PurchaseReturn is the stock side of a return to a supplier.
type PurchaseReturn struct {
	ReturnID  uuid.UUID
	Number    string
	OutletID  uuid.UUID
	Lines     []PurchaseReturnLine
	CreatedBy uuid.NullUUID
	At        time.Time
}

// PurchaseReturner writes the stock OUT movements of a return in the caller's transaction. A variant whose stock
// is not tracked is ErrNotTracked, an unknown one ErrNotFound, one with less on hand than returned
// ErrInsufficientStock. Lines are applied in the order of the variant id, so two returns cannot lock crosswise.
type PurchaseReturner interface {
	ReturnPurchase(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in PurchaseReturn) error
}

// CostBasis is what a moving average starts from: the cost now (nil when none) and the quantity on hand in all
// outlets, in thousandths (may be negative).
type CostBasis struct {
	Cost        *int64
	OnHandMilli int64
}

// PurchaseCostReader reads the basis of a moving average cost in the caller's transaction.
type PurchaseCostReader interface {
	CostBasis(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, variantIDs []uuid.UUID) (map[uuid.UUID]CostBasis, error)
}

// PurchaseStock is everything the purchasing module asks of stock.
type PurchaseStock interface {
	PurchaseReceiver
	PurchaseReturner
	PurchaseCostReader
}
