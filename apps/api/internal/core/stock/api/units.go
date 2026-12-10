package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Reasons of the extra movements of the module retail.units (PAR-06). The core takes the quantity of a line as it
// was sold (2 dus takes 2); the module adds what the unit converts to in the base unit (2 dus of 12 takes 22 more).
// Both are new ledger rows; the core's movement is never edited (ADR-0007, ADR-0008).
const (
	ReasonUnitSale   = "unit_sale"
	ReasonUnitReturn = "unit_return"
)

// UnitStockLine is one order or refund line. ExtraMilli is thousandths of the base unit, signed: positive is more
// than the core already moved (a dus of 12 sold once: 11000), negative is less (500 g of a kg base: -499500).
// LineID is the order line (sale) or the refund line (return): the movement is keyed by it, so recording it twice
// writes one movement (idempotent).
type UnitStockLine struct {
	LineID     uuid.UUID
	VariantID  uuid.UUID
	ExtraMilli int64
}

// UnitStock is the stock side of the units of a paid order (Return false) or of a refund (Return true). RefID is the
// order or the refund. ActorID and DeviceID may be Nil.
type UnitStock struct {
	RefID    uuid.UUID
	OutletID uuid.UUID
	Return   bool
	Lines    []UnitStockLine
	ActorID  uuid.NullUUID
	DeviceID uuid.NullUUID
	At       time.Time
}

// UnitStockRecorder writes the conversion movements in the caller's transaction. A variant that is unknown,
// archived or whose stock is not tracked is skipped, like in the core. Stock may go below zero.
type UnitStockRecorder interface {
	RecordUnitStock(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in UnitStock) error
}
