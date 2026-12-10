package units

import "sort"

// Integer maths of units and wholesale tiers, the Go twin of packages/contracts/src/units/convert.ts; both pass
// packages/contracts/test-vectors/stock-units/convert.json. Quantities and factors are thousandths.
// Nothing here changes an order total: a line's unit price is an input of sales/money, like any price.

const (
	// MaxFactorMilli is the largest factor of a unit (100.000 base units); with the sale's quantity limit
	// (10.000 units) the product stays far inside int64 and inside a JavaScript safe integer.
	MaxFactorMilli = 100_000_000
	// MinFactorMilli is 0,001.
	MinFactorMilli = 1
	// MaxTierQtyMilli is the highest start of a tier, the largest quantity of one cart line.
	MaxTierQtyMilli = 9_999_999
)

// Tier is a wholesale tier: from MinQtyMilli (thousandths of the unit) the unit price is Price.
type Tier struct {
	MinQtyMilli int64
	Price       int64
}

// BaseQtyMilli is the quantity of a line in base units (thousandths): round half up of qty x factor.
func BaseQtyMilli(qtyMilli, factorMilli int64) int64 {
	return (qtyMilli*factorMilli + 500) / 1000
}

// ExtraStockMilli is what the core's stock movement missed: base units less the quantity the core took (the
// quantity as sold). Positive means more stock leaves the shelf.
func ExtraStockMilli(qtyMilli, factorMilli int64) int64 {
	return BaseQtyMilli(qtyMilli, factorMilli) - qtyMilli
}

// TierPrice is the unit price for a quantity: the tier with the largest start not above it, else unitPrice.
func TierPrice(unitPrice int64, tiers []Tier, qtyMilli int64) int64 {
	sorted := append([]Tier(nil), tiers...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].MinQtyMilli > sorted[j].MinQtyMilli })
	for _, t := range sorted {
		if t.MinQtyMilli <= qtyMilli {
			return t.Price
		}
	}
	return unitPrice
}
