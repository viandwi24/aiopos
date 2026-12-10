package main

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	purchasingapi "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/recipes"
	recipesapi "pos/api/internal/modules/recipes/api"
)

// recipesIngredients lets the module inventory.purchasing buy ingredients of the module fnb.recipes
// (MOD-07, optional). Modules never import each other, so main joins them: the purchasing port on one
// side, the public recipes.PurchaseReceiver on the other.
type recipesIngredients struct {
	r recipesapi.PurchaseReceiver
}

var _ purchasingapi.Ingredients = recipesIngredients{}

func newRecipesIngredients() recipesIngredients { return recipesIngredients{r: recipes.Purchases{}} }

func (p recipesIngredients) Info(ctx context.Context, tx pgx.Tx, businessID, id uuid.UUID) (purchasingapi.IngredientInfo, error) {
	i, err := p.r.IngredientInfo(ctx, tx, businessID, id)
	if err != nil {
		return purchasingapi.IngredientInfo{}, err
	}
	return purchasingapi.IngredientInfo{ID: i.ID, Name: i.Name, Unit: i.Unit, Archived: i.Archived}, nil
}

func (p recipesIngredients) Receive(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in purchasingapi.IngredientReceive) error {
	return p.r.ReceivePurchase(ctx, tx, businessID, recipesapi.PurchaseReceive{
		LineID: in.LineID, ReceiptID: in.ReceiptID, Number: in.Number, IngredientID: in.IngredientID, Qty: in.Qty,
		UnitCost: in.UnitCost, UpdateCost: in.UpdateCost, CreatedBy: in.CreatedBy, At: in.At,
	})
}
