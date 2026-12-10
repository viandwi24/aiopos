package fnbqrorder

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
)

// modifierJSON is the shape the till's cart line uses (LineModifier in apps/pos), so the accepted
// request becomes a bill line without translation.
type modifierJSON struct {
	GroupID    uuid.UUID `json:"group_id"`
	GroupName  string    `json:"group_name"`
	ModifierID uuid.UUID `json:"modifier_id"`
	Name       string    `json:"name"`
	PriceDelta int64     `json:"price_delta"`
}

// priced is one line as the server computed it from the catalog.
type priced struct {
	in        api.NewLine
	variant   store.VariantsForOrderRow
	modifiers []modifierJSON
	modTotal  int64
	gross     int64
}

// maxSubtotal keeps a request far inside what a bill accepts (sales maxMoney).
const maxSubtotal = 1_000_000_000

// priceLines reads variants, groups and options from the catalog and prices the lines. Whatever the
// browser says about prices is not even in the input. A product or option that is gone or not of this
// business is ErrUnknownItem; a choice that breaks a group's min or max is ErrInvalidChoice.
//
// fromMenu is true for a guest of the QR menu: a product marked "Habis" or outside the chosen categories is then
// unknown too (PAR-11). The kiosk has its own menu on the device and passes false.
func priceLines(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, lines []api.NewLine, fromMenu bool) ([]priced, int64, error) {
	ids := make([]uuid.UUID, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.VariantID)
	}
	vrows, err := q.VariantsForOrder(ctx, store.VariantsForOrderParams{BusinessID: businessID, OutletID: outletID, Ids: ids})
	if err != nil {
		return nil, 0, err
	}
	variants := make(map[uuid.UUID]store.VariantsForOrderRow, len(vrows))
	products := make([]uuid.UUID, 0, len(vrows))
	for _, v := range vrows {
		if v.Gone || (fromMenu && v.Hidden) {
			continue
		}
		variants[v.ID] = v
		products = append(products, v.ProductID)
	}
	grows, err := q.GroupsOfProducts(ctx, store.GroupsOfProductsParams{BusinessID: businessID, ProductIds: products})
	if err != nil {
		return nil, 0, err
	}
	type group struct {
		id       uuid.UUID
		name     string
		min, max int
	}
	groupsOf := map[uuid.UUID]map[uuid.UUID]group{} // product -> group id -> group
	groupIDs := make([]uuid.UUID, 0, len(grows))
	for _, g := range grows {
		if groupsOf[g.ProductID] == nil {
			groupsOf[g.ProductID] = map[uuid.UUID]group{}
		}
		groupsOf[g.ProductID][g.ID] = group{g.ID, g.Name, int(g.MinSelect), int(g.MaxSelect)}
		groupIDs = append(groupIDs, g.ID)
	}
	mrows, err := q.ModifiersOfGroups(ctx, store.ModifiersOfGroupsParams{BusinessID: businessID, GroupIds: groupIDs})
	if err != nil {
		return nil, 0, err
	}
	mods := make(map[uuid.UUID]store.ModifiersOfGroupsRow, len(mrows))
	withOptions := map[uuid.UUID]bool{}
	for _, m := range mrows {
		mods[m.ID] = m
		withOptions[m.GroupID] = true
	}
	// A group without an active option is not on the menu, so it cannot be asked for: it must not make the
	// product unorderable either (a required group whose options were all archived).
	for _, byGroup := range groupsOf {
		for id := range byGroup {
			if !withOptions[id] {
				delete(byGroup, id)
			}
		}
	}

	out := make([]priced, 0, len(lines))
	input := make([]salesapi.PricedLine, 0, len(lines))
	for i, l := range lines {
		v, ok := variants[l.VariantID]
		if !ok {
			return nil, 0, api.ErrUnknownItem.WithDetail("Menu pada baris %d tidak tersedia.", i+1)
		}
		p := priced{in: l, variant: v, modifiers: []modifierJSON{}}
		picked := map[uuid.UUID]int{}
		seen := map[uuid.UUID]bool{}
		for _, mid := range l.ModifierIDs {
			m, ok := mods[mid]
			g, inGroup := groupsOf[v.ProductID][m.GroupID]
			if !ok || !inGroup {
				return nil, 0, api.ErrUnknownItem.WithDetail("Pilihan pada baris %d tidak tersedia.", i+1)
			}
			if seen[mid] {
				return nil, 0, api.ErrInvalidChoice.WithDetail("Pilihan yang sama dikirim dua kali pada baris %d.", i+1)
			}
			seen[mid] = true
			picked[g.id]++
			p.modifiers = append(p.modifiers, modifierJSON{GroupID: g.id, GroupName: g.name, ModifierID: m.ID, Name: m.Name, PriceDelta: m.PriceDelta})
			p.modTotal += m.PriceDelta
		}
		for gid, g := range groupsOf[v.ProductID] {
			if n := picked[gid]; n < g.min || n > g.max {
				return nil, 0, api.ErrInvalidChoice.WithDetail("Pilihan %q pada baris %d harus %d sampai %d.", g.name, i+1, g.min, g.max)
			}
		}
		out = append(out, p)
		input = append(input, salesapi.PricedLine{UnitPrice: v.Price, ModifiersTotal: p.modTotal, Qty: int64(l.Qty), TaxExempt: v.TaxExempt, FeeFlag: v.FeeFlag})
	}
	// Order math lives only in sales/money (hard rule 2); no tax or service here, the till adds them.
	gross, subtotal := salesapi.LineTotals(input)
	for i := range out {
		out[i].gross = gross[i]
	}
	if subtotal > maxSubtotal {
		return nil, 0, api.ErrInvalid.WithDetail("Nilai pesanan terlalu besar.")
	}
	return out, subtotal, nil
}

func marshalMods(m []modifierJSON) ([]byte, error) { return json.Marshal(m) }

func modifierNames(raw []byte) ([]string, error) {
	var in []modifierJSON
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("modifiers: %w", err)
	}
	out := make([]string, 0, len(in))
	for _, m := range in {
		out = append(out, m.Name)
	}
	return out, nil
}
