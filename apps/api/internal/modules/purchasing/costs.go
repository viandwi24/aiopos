package purchasing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
)

// movingAverage is the cost of a variant after goods arrive, by the moving average method:
//
//	(onHand x cost + qty x unitCost) / (onHand + qty)
//
// in whole rupiah, rounded half up. Quantities are thousandths. onHand is what is on the shelves of every outlet
// before the receipt; a negative balance counts as nothing. With no cost yet (basis nil), nothing on hand, or free
// goods (unitCost 0, which carry no price) the result is the unit cost, or the old cost for free goods. The
// arithmetic is done in big integers: on hand times cost does not fit an int64 for a very large shelf.
func movingAverage(basis *int64, onHandMilli, qtyMilli, unitCost int64) int64 {
	if unitCost <= 0 || qtyMilli <= 0 {
		if basis != nil {
			return *basis
		}
		return 0
	}
	if onHandMilli < 0 {
		onHandMilli = 0
	}
	if basis == nil || onHandMilli == 0 {
		return unitCost
	}
	num := new(big.Int).Mul(big.NewInt(onHandMilli), big.NewInt(*basis))
	num.Add(num, new(big.Int).Mul(big.NewInt(qtyMilli), big.NewInt(unitCost)))
	den := big.NewInt(onHandMilli + qtyMilli)
	// Half up for a positive number: (2 x num + den) / (2 x den).
	num.Lsh(num, 1).Add(num, den)
	den.Lsh(den, 1)
	return num.Quo(num, den).Int64()
}

// averageStep is one variant line of a receipt under the average method.
type averageStep struct {
	VariantID uuid.UUID
	Qty       int64
	UnitCost  int64
	Average   int64 // the cost after this line
	OnHand    int64 // what the average stands on after this line
}

// planAverages works the lines of a receipt in order, so a variant on two lines averages twice. It reads the basis
// (the cost now and the quantity on hand in all outlets) from stock, before the receipt writes its movements.
func (s *Service) planAverages(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, recv []receiving) ([]averageStep, error) {
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, r := range recv {
		if r.Line.ItemKind == api.KindVariant && !seen[r.Line.ItemID] {
			seen[r.Line.ItemID] = true
			ids = append(ids, r.Line.ItemID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// Two receipts of the same variant at once would average from the same basis and the later one would erase the first:
	// lock the variants (in id order) before the basis is read.
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	if _, err := store.New(tx).LockVariantsForCost(ctx, store.LockVariantsForCostParams{BusinessID: businessID, Ids: ids}); err != nil {
		return nil, fmt.Errorf("purchasing: lock variants: %w", err)
	}
	basis, err := s.stock.CostBasis(ctx, tx, businessID, ids)
	if err != nil {
		return nil, err
	}
	// The cost of the variant is the truth; the average the module stored only stands in when the variant has none.
	stored, err := store.New(tx).VariantCosts(ctx, store.VariantCostsParams{BusinessID: businessID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("purchasing: stored costs: %w", err)
	}
	state := map[uuid.UUID]stockapi.CostBasis{}
	for _, id := range ids {
		state[id] = basis[id]
	}
	for _, c := range stored {
		if b := state[c.VariantID]; b.Cost == nil {
			avg := c.AverageCost
			b.Cost = &avg
			state[c.VariantID] = b
		}
	}
	var steps []averageStep
	for _, r := range recv {
		if r.Line.ItemKind != api.KindVariant {
			continue
		}
		b := state[r.Line.ItemID]
		avg := movingAverage(b.Cost, b.OnHandMilli, r.Qty, r.UnitCost)
		onHand := b.OnHandMilli
		if onHand < 0 {
			onHand = 0
		}
		onHand += r.Qty
		steps = append(steps, averageStep{VariantID: r.Line.ItemID, Qty: r.Qty, UnitCost: r.UnitCost, Average: avg, OnHand: onHand})
		if r.UnitCost > 0 {
			state[r.Line.ItemID] = stockapi.CostBasis{Cost: &avg, OnHandMilli: onHand}
		} else {
			state[r.Line.ItemID] = stockapi.CostBasis{Cost: b.Cost, OnHandMilli: onHand}
		}
	}
	return steps, nil
}

// saveAverages writes the last average of each variant of the receipt.
func saveAverages(ctx context.Context, q *store.Queries, businessID, receiptID uuid.UUID, steps []averageStep) error {
	last := map[uuid.UUID]averageStep{}
	var order []uuid.UUID
	for _, st := range steps {
		if st.UnitCost <= 0 {
			continue
		}
		if _, ok := last[st.VariantID]; !ok {
			order = append(order, st.VariantID)
		}
		last[st.VariantID] = st
	}
	sort.Slice(order, func(i, j int) bool { return order[i].String() < order[j].String() })
	for _, id := range order {
		st := last[id]
		if err := q.UpsertVariantCost(ctx, store.UpsertVariantCostParams{
			BusinessID: businessID, VariantID: id, AverageCost: st.Average, LastCost: st.UnitCost, QtyMilli: st.OnHand,
			ReceiptID: nullID(receiptID),
		}); err != nil {
			return fmt.Errorf("purchasing: variant cost %s: %w", id, err)
		}
	}
	return nil
}

// costMethod reads the method of the business inside the caller's transaction ("last" when never set).
func costMethod(ctx context.Context, q *store.Queries, businessID uuid.UUID) (string, error) {
	row, err := q.GetSettings(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.CostLast, nil
	}
	if err != nil {
		return "", fmt.Errorf("purchasing: settings: %w", err)
	}
	return row.CostMethod, nil
}

// Settings implements api.Advanced.
func (s *Service) Settings(ctx context.Context, businessID uuid.UUID) (api.Settings, error) {
	var out api.Settings
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		m, err := costMethod(ctx, q, businessID)
		out = api.Settings{CostMethod: m}
		return err
	})
	return out, err
}

// SetSettings implements api.Advanced. Changing the method rewrites no history: receipts, costs of past sales and
// stored averages stay as they are; only the next receipt follows the new method.
func (s *Service) SetSettings(ctx context.Context, businessID uuid.UUID, in api.Settings, by api.Actor) (api.Settings, error) {
	if in.CostMethod != api.CostLast && in.CostMethod != api.CostAverage {
		return api.Settings{}, api.ErrInvalidSettings.WithDetail("Metode harga pokok: pilih last atau average.")
	}
	var out api.Settings
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		before, err := costMethod(ctx, q, businessID)
		if err != nil {
			return err
		}
		row, err := q.UpsertSettings(ctx, store.UpsertSettingsParams{BusinessID: businessID, CostMethod: in.CostMethod, UpdatedBy: by.MembershipID})
		if err != nil {
			return fmt.Errorf("purchasing: save settings: %w", err)
		}
		out = api.Settings{CostMethod: row.CostMethod}
		if before == in.CostMethod {
			return nil
		}
		return audit(ctx, q, businessID, by, "purchasing.cost_method_changed", uuid.Nil, map[string]any{"from": before, "to": in.CostMethod})
	})
	return out, err
}

// audit writes an audit_log row in the caller's transaction.
func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: "purchasing", Valid: true}, TargetID: nullID(target), Data: raw,
	})
}
