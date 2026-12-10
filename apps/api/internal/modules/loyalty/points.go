package loyalty

import (
	"math/big"
	"sort"
)

// Limits that keep the integer maths far from overflow; the TypeScript twin
// (packages/contracts/src/loyalty/points.ts) uses the same numbers.
const (
	// MaxPoints caps the points of one order and of one intermediate step.
	MaxPoints = 1_000_000_000
	// BP is 100% in basis points.
	BP = 10_000
)

// Rules are the numbers of loyalty_settings that decide points.
type Rules struct {
	EarnAmount      int64 // rupiah that earn EarnPoints
	EarnPoints      int64
	RedeemValue     int64 // rupiah one point is worth when redeemed
	RedeemMinPoints int64
	RedeemMaxBP     int64 // most of the subtotal points may pay, in basis points
}

// DefaultRules are used until the owner saves settings (spec "Pengaturan bawaan"): Rp10.000 = 1 poin,
// 1 poin = Rp100, at most 50% of the subtotal.
var DefaultRules = Rules{EarnAmount: 10_000, EarnPoints: 1, RedeemValue: 100, RedeemMinPoints: 1, RedeemMaxBP: 5000}

// Tier is a member tier by lifetime points. MultiplierBP 10000 = x1.
type Tier struct {
	ID           string
	Name         string
	MinPoints    int64
	MultiplierBP int64
}

// EarnPoints are the points of a paid order: floor(total / EarnAmount) * EarnPoints, then the tier
// multiplier, floored. A total of 0 or less earns nothing. Twin of earnPoints in TypeScript
// (vectors packages/contracts/test-vectors/loyalty/points.json).
func EarnPoints(total int64, r Rules, multiplierBP int64) int64 {
	if total <= 0 || r.EarnAmount < 1 || r.EarnPoints < 1 {
		return 0
	}
	if multiplierBP < BP {
		multiplierBP = BP
	}
	q := min(total/r.EarnAmount, MaxPoints)
	base := min(q*r.EarnPoints, MaxPoints)
	return min(base*multiplierBP/BP, MaxPoints)
}

// RedeemCap is the most points that may be redeemed on a cart: the balance, and the share of the
// subtotal (after line discounts) the owner allows, in whole points. Twin of redeemCap.
func RedeemCap(balance, subtotal int64, r Rules) int64 {
	if balance <= 0 || subtotal <= 0 || r.RedeemValue < 1 {
		return 0
	}
	byShare := (subtotal * r.RedeemMaxBP / BP) / r.RedeemValue
	n := min(balance, byShare)
	if n < r.RedeemMinPoints {
		return 0
	}
	return n
}

// TierFor returns the tier with the highest MinPoints not above lifetime, or false when there is none.
func TierFor(tiers []Tier, lifetime int64) (Tier, bool) {
	sorted := append([]Tier(nil), tiers...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].MinPoints < sorted[j].MinPoints })
	var found Tier
	ok := false
	for _, t := range sorted {
		if t.MinPoints <= lifetime {
			found, ok = t, true
		}
	}
	return found, ok
}

// ReversePoints is how many points a refund takes back: the share of the earned points that the
// refund is of the order base, floored, never more than what is still unreversed. A refund of the
// whole base (or more) takes all that is left. Server only (no device twin).
func ReversePoints(earned, base, refundTotal, remaining int64) int64 {
	if earned <= 0 || remaining <= 0 || refundTotal <= 0 {
		return 0
	}
	if base <= 0 || refundTotal >= base {
		return remaining
	}
	share := new(big.Int).Mul(big.NewInt(earned), big.NewInt(refundTotal))
	share.Div(share, big.NewInt(base))
	return min(share.Int64(), remaining)
}

// Point rules per item (PAR-12). Server only: the device never shows points an order will earn, so there is
// no TypeScript twin and no shared vector; the Go tests in points_test.go are the contract.
const (
	ruleProduct   = "product"
	ruleCategory  = "category"
	rulePerUnit   = "per_unit"
	rulePerAmount = "per_amount"
)

// PointRule is one row of loyalty_point_rules that is on.
type PointRule struct {
	Scope    string // product or category
	TargetID string
	Mode     string // per_unit or per_amount
	Points   int64
	Amount   int64 // rupiah per Points, only for per_amount
}

// EarnLine is a sold line as the rules read it. Net and Tax are what the line is worth after discounts and its
// tax share; Reward lines (bought with points) earn nothing.
type EarnLine struct {
	ProductID  string
	CategoryID string
	QtyMilli   int64
	Net        int64
	Tax        int64
	Reward     bool
}

// EarnPointsWithRules are the points of a paid order when the owner set rules per product or category.
//
// A line with a rule earns by that rule (a product rule beats a category rule) and leaves the per-rupiah
// earning: its net and tax share are taken out of the total before EarnAmount applies. Lines without a rule
// stay in that base, so a business without matching rules gets exactly EarnPoints(total, ...). A reward line
// earns nothing. The tier multiplier then applies to the whole sum, floored once, like EarnPoints.
func EarnPointsWithRules(total int64, lines []EarnLine, rules []PointRule, r Rules, multiplierBP int64) int64 {
	if total <= 0 || len(rules) == 0 {
		return EarnPoints(total, r, multiplierBP)
	}
	byProduct := map[string]PointRule{}
	byCategory := map[string]PointRule{}
	for _, pr := range rules {
		if pr.Points < 1 {
			continue
		}
		if pr.Scope == ruleProduct {
			byProduct[pr.TargetID] = pr
		} else if pr.Scope == ruleCategory {
			byCategory[pr.TargetID] = pr
		}
	}
	base := total
	var itemPoints int64
	for _, l := range lines {
		pr, ok := byProduct[l.ProductID]
		if !ok && l.CategoryID != "" {
			pr, ok = byCategory[l.CategoryID]
		}
		if !ok && !l.Reward {
			continue
		}
		base -= l.Net + l.Tax
		if l.Reward || l.Net < 0 {
			continue
		}
		switch pr.Mode {
		case rulePerUnit:
			itemPoints += min(l.QtyMilli*pr.Points/1000, MaxPoints)
		case rulePerAmount:
			if pr.Amount >= 1 {
				itemPoints += min(l.Net/pr.Amount*pr.Points, MaxPoints)
			}
		}
		itemPoints = min(itemPoints, MaxPoints)
	}
	base = max(base, 0)
	if multiplierBP < BP {
		multiplierBP = BP
	}
	var rupiahPoints int64
	if r.EarnAmount >= 1 && r.EarnPoints >= 1 {
		rupiahPoints = min(min(base/r.EarnAmount, MaxPoints)*r.EarnPoints, MaxPoints)
	}
	return min((rupiahPoints+itemPoints)*multiplierBP/BP, MaxPoints)
}
