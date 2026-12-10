package recipes

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/recipes/api"
	"pos/api/internal/modules/recipes/store"
)

const refTypePurchaseReceipt = "purchase_receipt"

// Purchases lets the module inventory.purchasing receive ingredients (api.PurchaseReceiver).
type Purchases struct{}

var _ api.PurchaseReceiver = Purchases{}

// IngredientInfo implements api.PurchaseReceiver.
func (Purchases) IngredientInfo(ctx context.Context, tx pgx.Tx, businessID, id uuid.UUID) (api.IngredientInfo, error) {
	ing, err := store.New(tx).GetIngredient(ctx, store.GetIngredientParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.IngredientInfo{}, api.ErrNotFound.WithDetail("Bahan %s tidak ada.", id)
	}
	if err != nil {
		return api.IngredientInfo{}, fmt.Errorf("recipes: ingredient %s: %w", id, err)
	}
	return api.IngredientInfo{ID: ing.ID, Name: ing.Name, Unit: ing.Unit, Archived: ing.ArchivedAt != nil}, nil
}

// ReceivePurchase implements api.PurchaseReceiver. The movement id is the receipt line id, and
// "on conflict do nothing" makes a second delivery of the same line a no-op (balance untouched).
func (Purchases) ReceivePurchase(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in api.PurchaseReceive) error {
	if in.Qty < 1 || in.Qty > api.MaxQty {
		return api.ErrInvalidMovement
	}
	q := store.New(tx)
	ing, err := q.LockIngredient(ctx, store.LockIngredientParams{BusinessID: businessID, ID: in.IngredientID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrNotFound.WithDetail("Bahan %s tidak ada.", in.IngredientID)
	}
	if err != nil {
		return fmt.Errorf("recipes: ingredient %s: %w", in.IngredientID, err)
	}
	if ing.ArchivedAt != nil {
		return api.ErrArchived
	}
	_, err = q.InsertMovement(ctx, store.InsertMovementParams{
		ID: in.LineID, BusinessID: businessID, IngredientID: in.IngredientID, QtyDelta: in.Qty, Reason: api.ReasonReceive,
		RefType: pgtype.Text{String: refTypePurchaseReceipt, Valid: true}, RefID: uuid.NullUUID{UUID: in.ReceiptID, Valid: true},
		Note: pgtype.Text{String: "Pembelian " + in.Number, Valid: true}, CreatedBy: in.CreatedBy, CreatedAt: in.At.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) { // the same line again
		return nil
	}
	if err != nil {
		return fmt.Errorf("recipes: purchase movement: %w", err)
	}
	if err := q.AddOnHand(ctx, store.AddOnHandParams{BusinessID: businessID, ID: in.IngredientID, Delta: in.Qty}); err != nil {
		return fmt.Errorf("recipes: balance of %s: %w", in.IngredientID, err)
	}
	if k := in.UnitCost * 1000; in.UpdateCost && in.UnitCost > 0 && k <= api.MaxCostPerK {
		if _, err := q.UpdateIngredient(ctx, store.UpdateIngredientParams{
			BusinessID: businessID, ID: in.IngredientID, CostPerK: pgtype.Int8{Int64: k, Valid: true},
		}); err != nil {
			return fmt.Errorf("recipes: cost of %s: %w", in.IngredientID, err)
		}
	}
	return nil
}
