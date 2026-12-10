package commission

import (
	"math/big"

	"github.com/google/uuid"

	"pos/api/internal/modules/commission/api"
)

// Commission is the commission of base rupiah at rateBP basis points: base x rateBP / 10000 rounded half
// up to a whole rupiah (the .5 case goes up, away from zero for a positive base). Both inputs are
// non-negative; a base or rate that is zero or negative earns nothing. The result is exact for any int64
// base (the product is computed wide).
func Commission(base int64, rateBP int32) int64 {
	if base <= 0 || rateBP <= 0 {
		return 0
	}
	p := new(big.Int).Mul(big.NewInt(base), big.NewInt(int64(rateBP)))
	p.Add(p, big.NewInt(api.BP/2))
	p.Quo(p, big.NewInt(api.BP))
	if !p.IsInt64() {
		return 0 // cannot happen: rateBP <= 10000 keeps it below base
	}
	return p.Int64()
}

// RuleKey names the target of a rule: its scope and, for category and product, the id.
type RuleKey struct {
	Scope  string
	Target uuid.UUID
}

// Rates is the resolved rule set of a group: the default rate and the rates by scope and target.
type Rates struct {
	Default int32
	Rules   map[RuleKey]int32
}

// Resolve is the rate of a sold line: the product's rule, else its category's, else the "all" rule, else
// the group's default. A rule with rate 0 is a rule (it switches commission off for that product or
// category). A nil category never matches a category rule.
func (r Rates) Resolve(product uuid.UUID, category uuid.NullUUID) int32 {
	if v, ok := r.Rules[RuleKey{api.ScopeProduct, product}]; ok {
		return v
	}
	if category.Valid {
		if v, ok := r.Rules[RuleKey{api.ScopeCategory, category.UUID}]; ok {
			return v
		}
	}
	if v, ok := r.Rules[RuleKey{api.ScopeAll, uuid.Nil}]; ok {
		return v
	}
	return r.Default
}

// LineIn is a sold line as the commission needs it. Lines are given in id order.
type LineIn struct {
	ID        uuid.UUID
	Net       int64 // gross - line discount - share of the order discount
	TaxExempt bool
}

// LineBases is the commission base of each line: its net value without the tax inside the price. For an
// order in "price includes tax" mode the order's tax_total is split over the lines by net value (an
// exempt line takes none unless every line is exempt), cumulatively so the shares add up to tax_total
// exactly: the same attribution as the per-product report (docs/specs/reports.md), so the commission
// base of all lines equals the net sales of the report. Other orders: the base is the net value.
func LineBases(lines []LineIn, taxInclusive bool, taxTotal int64) []int64 {
	out := make([]int64, len(lines))
	if !taxInclusive || taxTotal == 0 {
		for i, l := range lines {
			out[i] = l.Net
		}
		return out
	}
	allExempt := true
	for _, l := range lines {
		if !l.TaxExempt {
			allExempt = false
		}
	}
	weight := func(l LineIn) int64 {
		if l.TaxExempt && !allExempt {
			return 0
		}
		return l.Net
	}
	var tw int64
	for _, l := range lines {
		tw += weight(l)
	}
	var cum int64
	for i, l := range lines {
		w := weight(l)
		var inside int64
		switch {
		case tw > 0:
			inside = mulDiv(taxTotal, cum+w, tw) - mulDiv(taxTotal, cum, tw)
		case i == 0:
			inside = taxTotal
		}
		cum += w
		out[i] = l.Net - inside
	}
	return out
}

// mulDiv is floor(a x b / c) for non-negative a, b and positive c, without overflow.
func mulDiv(a, b, c int64) int64 {
	p := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	return p.Quo(p, big.NewInt(c)).Int64()
}
