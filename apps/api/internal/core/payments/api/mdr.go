package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Limits of the MDR table. The percent is in basis points (100 = 1%).
const (
	MaxMdrPctBP     = 10000
	MaxMdrFixed     = 1_000_000_000
	MaxMdrNoteRunes = 200
)

// Problem codes of the MDR table.
var (
	ErrMdrInvalid = apperr.New(apperr.KindUnprocessable, "mdr_invalid", "Isian MDR tidak valid")
)

// MdrRate is one row of the owner's MDR table: from EffectiveFrom (a local date) a transaction of the method
// costs PctBP basis points of its amount plus FixedAmount rupiah. Rows are never changed: a new rate is a new
// row with a later EffectiveFrom; the latest row not after a day is the rate of that day.
type MdrRate struct {
	ID            uuid.UUID
	MethodCode    string
	MethodName    string
	PctBP         int32
	FixedAmount   int64
	EffectiveFrom string // YYYY-MM-DD
	Note          string
	CreatedAt     time.Time
}

// MdrInput adds a row; ID is optional (client UUID, a resend returns the row already made).
type MdrInput struct {
	ID            uuid.UUID
	MethodCode    string
	PctBP         int32
	FixedAmount   int64
	EffectiveFrom string
	Note          string
}

// Mdr is the owner's manual MDR table. It is empty until the owner types a rate; nothing is prefilled.
type Mdr interface {
	ListMdr(ctx context.Context, businessID uuid.UUID) ([]MdrRate, error)
	AddMdr(ctx context.Context, businessID uuid.UUID, in MdrInput, by Actor) (MdrRate, error)
}
