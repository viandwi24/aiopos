package loyalty

import (
	"sort"
	"time"
)

// Promo evaluation, the Go twin of packages/contracts/src/loyalty/promo.ts, held to the same vectors
// (packages/contracts/test-vectors/loyalty/promo.json). The device offers a promo with the TS version;
// the server uses this one to verify every "modul:promo:" discount of a sale (verify.go).

// PromoRule is one promo as evaluated.
type PromoRule struct {
	ID          string
	Name        string
	Active      bool
	StartsOn    string // YYYY-MM-DD or ""
	EndsOn      string
	DaysMask    int
	StartMinute *int
	EndMinute   *int
	MinSubtotal int64
	MembersOnly bool
	Scope       string // order or items
	CategoryID  string // "" = any
	ProductID   string
	RewardKind  string // percent or amount
	RewardValue int64
}

// PromoCartLine is a line of the cart.
type PromoCartLine struct {
	ID         string
	ProductID  string
	CategoryID string // "" = none
	Gross      int64
	Discounted bool
}

// PromoCart is what a promo is evaluated against. LocalDate, Weekday (0 = Monday) and Minute are in the
// business time zone.
type PromoCart struct {
	LocalDate   string
	Weekday     int
	Minute      int
	HasCustomer bool
	Subtotal    int64
	Lines       []PromoCartLine
}

// PromoDiscount is an ordinary discount a promo gives. Line "" = the whole order.
type PromoDiscount struct {
	Line   string
	Kind   string
	Value  int64
	Amount int64
}

// PromoOffer is a promo that applies, with its discounts.
type PromoOffer struct {
	PromoID   string
	Discounts []PromoDiscount
	Amount    int64
}

// promoReward is a promo's discount on a base: percent rounds half up like the core; an amount is
// capped at the base.
func promoReward(kind string, value, base int64) (PromoDiscount, bool) {
	if base <= 0 {
		return PromoDiscount{}, false
	}
	if kind == "percent" {
		amount := (base*value + 5000) / 10000
		return PromoDiscount{Kind: kind, Value: value, Amount: amount}, amount > 0
	}
	v := min(value, base)
	return PromoDiscount{Kind: kind, Value: v, Amount: v}, v > 0
}

func (p PromoRule) schedules(c PromoCart) bool {
	if !p.Active {
		return false
	}
	if p.StartsOn != "" && c.LocalDate < p.StartsOn {
		return false
	}
	if p.EndsOn != "" && c.LocalDate > p.EndsOn {
		return false
	}
	if p.DaysMask&(1<<c.Weekday) == 0 {
		return false
	}
	if p.StartMinute != nil && p.EndMinute != nil && (c.Minute < *p.StartMinute || c.Minute >= *p.EndMinute) {
		return false
	}
	return true
}

// EvaluatePromos returns the offers that apply to the cart, best first (largest amount, then the
// smaller id).
func EvaluatePromos(promos []PromoRule, c PromoCart) []PromoOffer {
	var offers []PromoOffer
	for _, p := range promos {
		if !p.schedules(c) || (p.MembersOnly && !c.HasCustomer) || c.Subtotal < p.MinSubtotal {
			continue
		}
		var ds []PromoDiscount
		if p.Scope == "order" {
			if d, ok := promoReward(p.RewardKind, p.RewardValue, c.Subtotal); ok {
				ds = append(ds, d)
			}
		} else {
			for _, l := range c.Lines {
				if l.Discounted || (p.ProductID != "" && l.ProductID != p.ProductID) || (p.CategoryID != "" && l.CategoryID != p.CategoryID) {
					continue
				}
				if d, ok := promoReward(p.RewardKind, p.RewardValue, l.Gross); ok {
					d.Line = l.ID
					ds = append(ds, d)
				}
			}
		}
		if len(ds) == 0 {
			continue
		}
		var sum int64
		for _, d := range ds {
			sum += d.Amount
		}
		offers = append(offers, PromoOffer{PromoID: p.ID, Discounts: ds, Amount: sum})
	}
	sort.SliceStable(offers, func(i, j int) bool {
		if offers[i].Amount != offers[j].Amount {
			return offers[i].Amount > offers[j].Amount
		}
		return offers[i].PromoID < offers[j].PromoID
	})
	return offers
}

// localParts converts an instant to the business-local date, weekday (0 = Monday) and minute of the day.
// An unknown zone falls back to Asia/Jakarta, the default of every business.
func localParts(at time.Time, zone string) (date string, weekday, minute int) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		if loc, err = time.LoadLocation("Asia/Jakarta"); err != nil {
			loc = time.FixedZone("WIB", 7*3600)
		}
	}
	l := at.In(loc)
	return l.Format("2006-01-02"), (int(l.Weekday()) + 6) % 7, l.Hour()*60 + l.Minute()
}
