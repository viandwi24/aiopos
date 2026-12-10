package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	recipes "pos/api/internal/modules/recipes/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// recipesHandlers serves the module fnb.recipes (docs/specs/modules/fnb-recipes.md). Who may call is
// the route policy's; the service refuses everything while the module is off.
type recipesHandlers struct {
	svc recipes.Service
}

// apiWithRecipes puts the recipe handlers over the rest of the API (see apiWithAuth).
type apiWithRecipes struct {
	gen.ServerInterface
	*recipesHandlers
}

func recipesCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, false
	}
	return p, true
}

func recipesWrite(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, v)
}

func toGenIngredient(i recipes.Ingredient) gen.FnbIngredient {
	out := gen.FnbIngredient{
		Id: i.ID, Name: i.Name, Unit: gen.FnbUnit(i.Unit), MinQty: i.MinQty, OnHand: i.OnHand,
		Low: i.Low, Negative: i.Negative, Archived: i.Archived, UpdatedAt: i.Updated,
	}
	if i.HasCost {
		c := i.CostPerK
		out.CostPerK = &c
	}
	return out
}

func toGenFnbMovement(m recipes.Movement) gen.FnbMovement {
	out := gen.FnbMovement{
		Id: m.ID, IngredientId: m.IngredientID, IngredientName: m.IngredientName, Unit: gen.FnbUnit(m.Unit),
		QtyDelta: m.QtyDelta, Reason: gen.FnbMovementReason(m.Reason), CreatedAt: m.CreatedAt,
	}
	if m.OutletID.Valid {
		id := openapi_types.UUID(m.OutletID.UUID)
		out.OutletId = &id
	}
	if m.RefType != "" {
		t := gen.FnbMovementRefType(m.RefType)
		out.RefType = &t
	}
	if m.RefID.Valid {
		id := openapi_types.UUID(m.RefID.UUID)
		out.RefId = &id
	}
	if m.Note != "" {
		n := m.Note
		out.Note = &n
	}
	if m.CreatedBy.Valid {
		id := openapi_types.UUID(m.CreatedBy.UUID)
		out.CreatedBy = &id
	}
	return out
}

func (a apiWithRecipes) GetFnbIngredients(w http.ResponseWriter, r *http.Request, q gen.GetFnbIngredientsParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	items, err := a.svc.Ingredients(r.Context(), p.BusinessID, recipes.IngredientFilter{
		LowOnly: q.LowOnly != nil && *q.LowOnly, IncludeArchived: q.IncludeArchived != nil && *q.IncludeArchived,
		ShowCost: p.Can(auth.RecipesManage),
	})
	out := make([]gen.FnbIngredient, 0, len(items))
	for _, i := range items {
		out = append(out, toGenIngredient(i))
	}
	recipesWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithRecipes) PostFnbIngredients(w http.ResponseWriter, r *http.Request, _ gen.PostFnbIngredientsParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostFnbIngredientsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	i, err := a.svc.CreateIngredient(r.Context(), p.BusinessID, recipesActor(p), recipes.NewIngredient{
		ID: in.Id, Name: in.Name, Unit: string(in.Unit), CostPerK: zero(in.CostPerK), MinQty: zero(in.MinQty), InitialQty: zero(in.InitialQty),
	})
	recipesWrite(w, r, http.StatusCreated, toGenIngredient(i), err)
}

func (a apiWithRecipes) PatchFnbIngredientsIngredientId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchFnbIngredientsIngredientIdParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	var in gen.PatchFnbIngredientsIngredientIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	i, err := a.svc.UpdateIngredient(r.Context(), p.BusinessID, id, recipes.IngredientPatch{
		Name: in.Name, CostPerK: in.CostPerK, MinQty: in.MinQty, Archived: in.Archived,
	}, p.Can(auth.RecipesManage))
	recipesWrite(w, r, http.StatusOK, toGenIngredient(i), err)
}

func (a apiWithRecipes) GetFnbIngredientMovements(w http.ResponseWriter, r *http.Request, q gen.GetFnbIngredientMovementsParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	var ing *uuid.UUID
	if q.IngredientId != nil {
		v := uuid.UUID(*q.IngredientId)
		ing = &v
	}
	items, err := a.svc.Movements(r.Context(), p.BusinessID, ing, stockInt(q.Limit), stockInt(q.Offset))
	out := make([]gen.FnbMovement, 0, len(items))
	for _, m := range items {
		out = append(out, toGenFnbMovement(m))
	}
	recipesWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithRecipes) PostFnbIngredientMovements(w http.ResponseWriter, r *http.Request, _ gen.PostFnbIngredientMovementsParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostFnbIngredientMovementsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m, err := a.svc.Record(r.Context(), p.BusinessID, recipesActor(p), recipes.MovementInput{
		ID: in.Id, IngredientID: in.IngredientId, Kind: string(in.Kind), Qty: in.Qty, Note: stockStr(in.Note),
	})
	recipesWrite(w, r, http.StatusCreated, toGenFnbMovement(m), err)
}

func (a apiWithRecipes) GetFnbRecipesVariantId(w http.ResponseWriter, r *http.Request, variantID openapi_types.UUID, _ gen.GetFnbRecipesVariantIdParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	lines, err := a.svc.Recipe(r.Context(), p.BusinessID, variantID)
	recipesWrite(w, r, http.StatusOK, recipeBody(variantID, lines), err)
}

func (a apiWithRecipes) PutFnbRecipesVariantId(w http.ResponseWriter, r *http.Request, variantID openapi_types.UUID, _ gen.PutFnbRecipesVariantIdParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutFnbRecipesVariantIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	lines := make([]recipes.RecipeLine, 0, len(in.Lines))
	for _, l := range in.Lines {
		lines = append(lines, recipes.RecipeLine{IngredientID: l.IngredientId, Qty: l.Qty})
	}
	saved, err := a.svc.SetRecipe(r.Context(), p.BusinessID, variantID, lines)
	recipesWrite(w, r, http.StatusOK, recipeBody(variantID, saved), err)
}

func (a apiWithRecipes) GetFnbHpp(w http.ResponseWriter, r *http.Request, _ gen.GetFnbHppParams) {
	p, ok := recipesCaller(w, r)
	if !ok {
		return
	}
	rows, err := a.svc.Hpp(r.Context(), p.BusinessID)
	out := make([]gen.FnbHppRow, 0, len(rows))
	for _, h := range rows {
		row := gen.FnbHppRow{
			VariantId: h.VariantID, ProductId: h.ProductID, ProductName: h.ProductName, VariantName: h.VariantName,
			Sku: h.SKU, Price: h.Price, IngredientCount: h.IngredientCount, MarginBp: h.MarginBP,
		}
		if h.HasRecipe {
			hpp, margin := h.Hpp, h.Margin
			row.Hpp, row.Margin = &hpp, &margin
		}
		out = append(out, row)
	}
	recipesWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func recipeBody(variantID uuid.UUID, lines []recipes.RecipeLine) map[string]any {
	out := make([]map[string]any, 0, len(lines))
	for _, l := range lines {
		out = append(out, map[string]any{"ingredient_id": l.IngredientID, "name": l.Name, "unit": l.Unit, "qty": l.Qty})
	}
	return map[string]any{"variant_id": variantID, "lines": out}
}

func recipesActor(p auth.Principal) recipes.Actor {
	return recipes.Actor{MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil}}
}

func zero(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
