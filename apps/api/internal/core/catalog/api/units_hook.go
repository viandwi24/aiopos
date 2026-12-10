package api

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The product import and export may carry the unit columns of the module retail.units (PAR-06): the catalog reads and
// writes the cells, the module owns the rules and the tables. The module implements UnitsHook and main wires it
// (catalog.Service.WithUnits); without it the unit columns are ignored. Every call runs in the import's own
// transaction, so a file that fails changes no unit either.

// MaxImportUnits is how many extra units one row of the file can carry (columns "satuan 1" to "satuan 3").
const MaxImportUnits = 3

// ImportUnit is one extra unit of a row: its name, how many base units it holds (thousandths) and its price.
type ImportUnit struct {
	Name        string
	FactorMilli int64
	Price       int64
}

// ImportUnits is the unit setup of one variant as a file row says it. BaseUnit "" means the base unit is not
// changed; Units are only set or added by name, never removed (a blank cell never clears anything).
type ImportUnits struct {
	BaseUnit string
	Units    []ImportUnit
}

// Empty says the row has no unit cell at all (nothing to do).
func (u ImportUnits) Empty() bool { return u.BaseUnit == "" && len(u.Units) == 0 }

// UnitsPlan is what applying ImportUnits to an existing variant would do: Changed false means the file agrees with the
// variant already; Problem (Indonesian, for the owner) says why the row cannot be applied.
type UnitsPlan struct {
	Changed bool
	Problem string
}

// UnitsHook is the part of retail.units the product import and export use.
type UnitsHook interface {
	// Active says whether the module is on for the business of the transaction.
	Active(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) (bool, error)
	// Check validates the units of a row that creates a new variant (no earlier setup); "" when fine.
	Check(in ImportUnits) string
	// Plan judges the rows that match existing variants, by variant id.
	Plan(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, wanted map[uuid.UUID]ImportUnits) (map[uuid.UUID]UnitsPlan, error)
	// Apply writes one row's units for a variant (new or existing).
	Apply(ctx context.Context, tx pgx.Tx, businessID, variantID uuid.UUID, in ImportUnits) error
	// Export returns the setup of every variant that has one (at most MaxImportUnits extra units each).
	Export(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) (map[uuid.UUID]ImportUnits, error)
}
