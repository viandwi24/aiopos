package recipes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/recipes/api"
	"pos/api/internal/modules/recipes/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module. It implements api.Service.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
	now     func() time.Time
}

var _ api.Service = (*Service)(nil)

// NewService returns the service. now is time.Now in production; tests pass a fixed clock.
func NewService(run *tenant.Runner, modules platform.Modules, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{run: run, modules: modules, now: now}
}

// active refuses the call when the module is off, inside the caller's transaction.
func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return fmt.Errorf("recipes: active modules: %w", err)
	}
	if !keys[api.Key] {
		return api.ErrNotActive.WithDetail("Nyalakan modul Resep dan bahan baku lebih dulu.")
	}
	return nil
}

func (s *Service) read(ctx context.Context, businessID uuid.UUID, fn func(q *store.Queries) error) error {
	return s.run.ReadTx(tenant.WithBusiness(ctx, businessID), businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		return fn(store.New(tx))
	})
}

func (s *Service) write(ctx context.Context, businessID uuid.UUID, fn func(q *store.Queries) error) error {
	return s.run.Tx(tenant.WithBusiness(ctx, businessID), businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		return fn(store.New(tx))
	})
}

func view(i store.FnbIngredient, showCost bool) api.Ingredient {
	out := api.Ingredient{
		ID: i.ID, Name: i.Name, Unit: i.Unit, MinQty: i.MinQty, OnHand: i.OnHand,
		Negative: i.OnHand < 0, Archived: i.ArchivedAt != nil, Updated: i.UpdatedAt,
	}
	out.Low = i.OnHand < 0 || (i.MinQty > 0 && i.OnHand <= i.MinQty)
	if showCost {
		out.CostPerK, out.HasCost = i.CostPerK, true
	}
	return out
}

func isNameTaken(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "fnb_ingredients_name"
}

func validName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	return name, n >= 1 && n <= 80
}

// Ingredients implements api.Service.
func (s *Service) Ingredients(ctx context.Context, businessID uuid.UUID, f api.IngredientFilter) ([]api.Ingredient, error) {
	out := []api.Ingredient{}
	err := s.read(ctx, businessID, func(q *store.Queries) error {
		rows, err := q.ListIngredients(ctx, store.ListIngredientsParams{BusinessID: businessID, IncludeArchived: f.IncludeArchived})
		if err != nil {
			return fmt.Errorf("recipes: list ingredients: %w", err)
		}
		for _, r := range rows {
			v := view(r, f.ShowCost)
			if f.LowOnly && !v.Low {
				continue
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// CreateIngredient implements api.Service.
func (s *Service) CreateIngredient(ctx context.Context, businessID uuid.UUID, actor api.Actor, in api.NewIngredient) (api.Ingredient, error) {
	name, ok := validName(in.Name)
	valid := ok && validUnit(in.Unit) && in.ID != uuid.Nil &&
		in.CostPerK >= 0 && in.CostPerK <= api.MaxCostPerK && in.MinQty >= 0 && in.MinQty <= api.MaxQty &&
		in.InitialQty >= 0 && in.InitialQty <= api.MaxQty
	if !valid {
		return api.Ingredient{}, api.ErrInvalidIngredent
	}
	var out api.Ingredient
	err := s.write(ctx, businessID, func(q *store.Queries) error {
		row, err := q.InsertIngredient(ctx, store.InsertIngredientParams{
			ID: in.ID, BusinessID: businessID, Name: name, Unit: in.Unit, CostPerK: in.CostPerK, MinQty: in.MinQty,
		})
		if errors.Is(err, pgx.ErrNoRows) { // the same id sent again
			old, gerr := q.GetIngredient(ctx, store.GetIngredientParams{BusinessID: businessID, ID: in.ID})
			if gerr != nil {
				return fmt.Errorf("recipes: ingredient %s: %w", in.ID, gerr)
			}
			out = view(old, true)
			return nil
		}
		if isNameTaken(err) {
			return api.ErrNameTaken
		}
		if err != nil {
			return fmt.Errorf("recipes: insert ingredient: %w", err)
		}
		if in.InitialQty > 0 {
			if err := s.append(ctx, q, businessID, actor, in.ID, api.ReasonInitial, in.InitialQty, "Stok awal", uuid.New()); err != nil {
				return err
			}
			row.OnHand = in.InitialQty
		}
		out = view(row, true)
		return nil
	})
	return out, err
}

func validUnit(u string) bool {
	for _, v := range api.Units {
		if u == v {
			return true
		}
	}
	return false
}

// UpdateIngredient implements api.Service.
func (s *Service) UpdateIngredient(ctx context.Context, businessID, id uuid.UUID, p api.IngredientPatch, showCost bool) (api.Ingredient, error) {
	arg := store.UpdateIngredientParams{BusinessID: businessID, ID: id}
	if p.Name != nil {
		name, ok := validName(*p.Name)
		if !ok {
			return api.Ingredient{}, api.ErrInvalidIngredent
		}
		arg.Name = pgtype.Text{String: name, Valid: true}
	}
	if p.CostPerK != nil {
		if *p.CostPerK < 0 || *p.CostPerK > api.MaxCostPerK {
			return api.Ingredient{}, api.ErrInvalidIngredent
		}
		arg.CostPerK = pgtype.Int8{Int64: *p.CostPerK, Valid: true}
	}
	if p.MinQty != nil {
		if *p.MinQty < 0 || *p.MinQty > api.MaxQty {
			return api.Ingredient{}, api.ErrInvalidIngredent
		}
		arg.MinQty = pgtype.Int8{Int64: *p.MinQty, Valid: true}
	}
	if p.Archived != nil {
		arg.Archived = pgtype.Bool{Bool: *p.Archived, Valid: true}
	}
	var out api.Ingredient
	err := s.write(ctx, businessID, func(q *store.Queries) error {
		row, err := q.UpdateIngredient(ctx, arg)
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if isNameTaken(err) {
			return api.ErrNameTaken
		}
		if err != nil {
			return fmt.Errorf("recipes: update ingredient %s: %w", id, err)
		}
		out = view(row, showCost)
		return nil
	})
	return out, err
}

// append writes a manual movement and moves the balance. The ingredient must be locked by the caller.
func (s *Service) append(ctx context.Context, q *store.Queries, businessID uuid.UUID, actor api.Actor,
	ingredient uuid.UUID, reason string, delta int64, note string, id uuid.UUID) error {
	_, err := q.InsertMovement(ctx, store.InsertMovementParams{
		ID: id, BusinessID: businessID, IngredientID: ingredient, QtyDelta: delta, Reason: reason,
		Note:      pgtype.Text{String: note, Valid: note != ""},
		CreatedBy: actor.MembershipID, CreatedAt: s.now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("recipes: insert movement: %w", err)
	}
	if err := q.AddOnHand(ctx, store.AddOnHandParams{BusinessID: businessID, ID: ingredient, Delta: delta}); err != nil {
		return fmt.Errorf("recipes: balance of %s: %w", ingredient, err)
	}
	return nil
}

// Record implements api.Service.
func (s *Service) Record(ctx context.Context, businessID uuid.UUID, actor api.Actor, in api.MovementInput) (api.Movement, error) {
	note := strings.TrimSpace(in.Note)
	ok := in.ID != uuid.Nil && in.IngredientID != uuid.Nil && utf8.RuneCountInString(note) <= 200 &&
		in.Qty >= -api.MaxQty && in.Qty <= api.MaxQty
	switch in.Kind {
	case api.KindReceive:
		ok = ok && in.Qty > 0
	case api.KindAdjustment:
		ok = ok && in.Qty != 0
	case api.KindCount:
		ok = ok && in.Qty >= 0
	default:
		ok = false
	}
	if !ok {
		return api.Movement{}, api.ErrInvalidMovement
	}
	var out api.Movement
	err := s.write(ctx, businessID, func(q *store.Queries) error {
		// A movement id seen before answers with that movement and writes nothing.
		if old, err := q.GetMovement(ctx, store.GetMovementParams{BusinessID: businessID, ID: in.ID}); err == nil {
			if old.IngredientID != in.IngredientID || old.RefLineID.Valid {
				return api.ErrMovementIDTaken
			}
			out, err = s.movementOf(ctx, q, businessID, old)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("recipes: movement %s: %w", in.ID, err)
		}
		ing, err := q.LockIngredient(ctx, store.LockIngredientParams{BusinessID: businessID, ID: in.IngredientID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("recipes: ingredient %s: %w", in.IngredientID, err)
		}
		if ing.ArchivedAt != nil {
			return api.ErrArchived
		}
		reason, delta := api.ReasonReceive, in.Qty
		switch in.Kind {
		case api.KindAdjustment:
			reason = api.ReasonAdjustment
		case api.KindCount:
			reason, delta = api.ReasonOpname, in.Qty-ing.OnHand
		}
		if delta != 0 { // a count that matches the balance writes nothing
			if err := s.append(ctx, q, businessID, actor, in.IngredientID, reason, delta, note, in.ID); err != nil {
				return err
			}
		}
		out = api.Movement{
			ID: in.ID, IngredientID: ing.ID, IngredientName: ing.Name, Unit: ing.Unit, QtyDelta: delta, Reason: reason,
			Note: note, CreatedBy: actor.MembershipID, CreatedAt: s.now().UTC(),
		}
		return nil
	})
	return out, err
}

func (s *Service) movementOf(ctx context.Context, q *store.Queries, businessID uuid.UUID, m store.FnbIngredientMovement) (api.Movement, error) {
	ing, err := q.GetIngredient(ctx, store.GetIngredientParams{BusinessID: businessID, ID: m.IngredientID})
	if err != nil {
		return api.Movement{}, fmt.Errorf("recipes: ingredient %s: %w", m.IngredientID, err)
	}
	return api.Movement{
		ID: m.ID, IngredientID: m.IngredientID, IngredientName: ing.Name, Unit: ing.Unit, OutletID: m.OutletID,
		QtyDelta: m.QtyDelta, Reason: m.Reason, RefType: m.RefType.String, RefID: m.RefID, Note: m.Note.String,
		CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt,
	}, nil
}

// Movements implements api.Service.
func (s *Service) Movements(ctx context.Context, businessID uuid.UUID, ingredientID *uuid.UUID, limit, offset int) ([]api.Movement, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []api.Movement{}
	err := s.read(ctx, businessID, func(q *store.Queries) error {
		arg := store.ListMovementsParams{BusinessID: businessID, RowLimit: int32(limit), RowOffset: int32(offset)}
		if ingredientID != nil {
			arg.IngredientID = uuid.NullUUID{UUID: *ingredientID, Valid: true}
		}
		rows, err := q.ListMovements(ctx, arg)
		if err != nil {
			return fmt.Errorf("recipes: list movements: %w", err)
		}
		for _, m := range rows {
			out = append(out, api.Movement{
				ID: m.ID, IngredientID: m.IngredientID, IngredientName: m.IngredientName, Unit: m.IngredientUnit,
				OutletID: m.OutletID, QtyDelta: m.QtyDelta, Reason: m.Reason, RefType: m.RefType.String, RefID: m.RefID,
				Note: m.Note.String, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt,
			})
		}
		return nil
	})
	return out, err
}

// Recipe implements api.Service.
func (s *Service) Recipe(ctx context.Context, businessID, variantID uuid.UUID) ([]api.RecipeLine, error) {
	out := []api.RecipeLine{}
	err := s.read(ctx, businessID, func(q *store.Queries) error {
		ok, err := q.VariantExists(ctx, store.VariantExistsParams{BusinessID: businessID, ID: variantID})
		if err != nil {
			return fmt.Errorf("recipes: variant %s: %w", variantID, err)
		}
		if !ok {
			return api.ErrUnknownVariant
		}
		out, err = recipeLines(ctx, q, businessID, variantID)
		return err
	})
	return out, err
}

func recipeLines(ctx context.Context, q *store.Queries, businessID, variantID uuid.UUID) ([]api.RecipeLine, error) {
	rows, err := q.RecipeOf(ctx, store.RecipeOfParams{BusinessID: businessID, VariantID: variantID})
	if err != nil {
		return nil, fmt.Errorf("recipes: recipe of %s: %w", variantID, err)
	}
	out := make([]api.RecipeLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.RecipeLine{IngredientID: r.IngredientID, Qty: r.Qty, Name: r.Name, Unit: r.Unit})
	}
	return out, nil
}

// SetRecipe implements api.Service.
func (s *Service) SetRecipe(ctx context.Context, businessID, variantID uuid.UUID, lines []api.RecipeLine) ([]api.RecipeLine, error) {
	if len(lines) > api.MaxRecipeLines {
		return nil, api.ErrInvalidRecipe.WithDetail("Satu resep paling banyak %d bahan.", api.MaxRecipeLines)
	}
	seen := map[uuid.UUID]bool{}
	for _, l := range lines {
		if l.IngredientID == uuid.Nil || l.Qty < 1 || l.Qty > api.MaxQty {
			return nil, api.ErrInvalidRecipe.WithDetail("Jumlah bahan harus bilangan bulat lebih dari 0.")
		}
		if seen[l.IngredientID] {
			return nil, api.ErrInvalidRecipe.WithDetail("Satu bahan hanya boleh sekali dalam resep.")
		}
		seen[l.IngredientID] = true
	}
	var out []api.RecipeLine
	err := s.write(ctx, businessID, func(q *store.Queries) error {
		ok, err := q.VariantExists(ctx, store.VariantExistsParams{BusinessID: businessID, ID: variantID})
		if err != nil {
			return fmt.Errorf("recipes: variant %s: %w", variantID, err)
		}
		if !ok {
			return api.ErrUnknownVariant
		}
		for _, l := range lines {
			ing, err := q.GetIngredient(ctx, store.GetIngredientParams{BusinessID: businessID, ID: l.IngredientID})
			if errors.Is(err, pgx.ErrNoRows) {
				return api.ErrInvalidRecipe.WithDetail("Bahan tidak ditemukan.")
			}
			if err != nil {
				return fmt.Errorf("recipes: ingredient %s: %w", l.IngredientID, err)
			}
			if ing.ArchivedAt != nil {
				return api.ErrInvalidRecipe.WithDetail("Bahan %s sudah diarsipkan.", ing.Name)
			}
		}
		if err := q.ClearRecipe(ctx, store.ClearRecipeParams{BusinessID: businessID, VariantID: variantID}); err != nil {
			return fmt.Errorf("recipes: clear recipe %s: %w", variantID, err)
		}
		for _, l := range lines {
			if err := q.InsertRecipeLine(ctx, store.InsertRecipeLineParams{
				BusinessID: businessID, VariantID: variantID, IngredientID: l.IngredientID, Qty: l.Qty,
			}); err != nil {
				return fmt.Errorf("recipes: recipe line: %w", err)
			}
		}
		out, err = recipeLines(ctx, q, businessID, variantID)
		return err
	})
	return out, err
}

// Hpp implements api.Service.
func (s *Service) Hpp(ctx context.Context, businessID uuid.UUID) ([]api.HppRow, error) {
	out := []api.HppRow{}
	err := s.read(ctx, businessID, func(q *store.Queries) error {
		rows, err := q.HppRows(ctx, businessID)
		if err != nil {
			return fmt.Errorf("recipes: hpp: %w", err)
		}
		for _, r := range rows {
			row := api.HppRow{
				VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName, VariantName: r.VariantName,
				SKU: r.Sku, Price: r.Price, IngredientCount: r.IngredientCount,
			}
			if r.IngredientCount > 0 {
				row.HasRecipe, row.Hpp = true, r.Hpp
				row.Margin = r.Price - r.Hpp
				if r.Price > 0 {
					bp := floorDiv(row.Margin*10000, r.Price)
					row.MarginBP = &bp
				}
			}
			out = append(out, row)
		}
		return nil
	})
	return out, err
}

// floorDiv divides rounding toward minus infinity, so a loss shows as a negative margin rounded down.
func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}
