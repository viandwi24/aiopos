package loyalty

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// The same vectors the TypeScript evaluator passes (packages/contracts/test-vectors/loyalty/promo.json).
type vecPromo struct {
	ID          string  `json:"id"`
	Active      bool    `json:"active"`
	StartsOn    *string `json:"starts_on"`
	EndsOn      *string `json:"ends_on"`
	DaysMask    int     `json:"days_mask"`
	StartMinute *int    `json:"start_minute"`
	EndMinute   *int    `json:"end_minute"`
	MinSubtotal int64   `json:"min_subtotal"`
	MembersOnly bool    `json:"members_only"`
	Scope       string  `json:"scope"`
	CategoryID  *string `json:"category_id"`
	ProductID   *string `json:"product_id"`
	RewardKind  string  `json:"reward_kind"`
	RewardValue int64   `json:"reward_value"`
}

type vecLine struct {
	ID         string  `json:"id"`
	ProductID  string  `json:"product_id"`
	CategoryID *string `json:"category_id"`
	Gross      int64   `json:"gross"`
	Discounted bool    `json:"discounted"`
}

type vecCart struct {
	LocalDate   string    `json:"local_date"`
	Weekday     int       `json:"weekday"`
	Minute      int       `json:"minute"`
	HasCustomer bool      `json:"has_customer"`
	Subtotal    int64     `json:"subtotal"`
	Lines       []vecLine `json:"lines"`
}

type vecOffer struct {
	PromoID   string `json:"promo_id"`
	Amount    int64  `json:"amount"`
	Discounts []struct {
		Line   string `json:"line"`
		Kind   string `json:"kind"`
		Value  int64  `json:"value"`
		Amount int64  `json:"amount"`
	} `json:"discounts"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestPromoVectorsL3(t *testing.T) {
	var v struct {
		BasePromo json.RawMessage `json:"base_promo"`
		BaseCart  json.RawMessage `json:"base_cart"`
		Cases     []struct {
			Name     string            `json:"name"`
			Promos   []json.RawMessage `json:"promos"`
			Cart     json.RawMessage   `json:"cart"`
			Expected []vecOffer        `json:"expected"`
		} `json:"cases"`
	}
	load(t, "promo.json", &v)
	for _, c := range v.Cases {
		t.Run(c.Name, func(t *testing.T) {
			var promos []PromoRule
			for _, over := range c.Promos {
				var p vecPromo
				// A case overrides the base: decode the base, then the override on top of it.
				if err := json.Unmarshal(v.BasePromo, &p); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(over, &p); err != nil {
					t.Fatal(err)
				}
				promos = append(promos, PromoRule{
					ID: p.ID, Active: p.Active, StartsOn: str(p.StartsOn), EndsOn: str(p.EndsOn), DaysMask: p.DaysMask,
					StartMinute: p.StartMinute, EndMinute: p.EndMinute, MinSubtotal: p.MinSubtotal, MembersOnly: p.MembersOnly,
					Scope: p.Scope, CategoryID: str(p.CategoryID), ProductID: str(p.ProductID), RewardKind: p.RewardKind, RewardValue: p.RewardValue,
				})
			}
			var cart vecCart
			if err := json.Unmarshal(v.BaseCart, &cart); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(c.Cart, &cart); err != nil {
				t.Fatal(err)
			}
			pc := PromoCart{LocalDate: cart.LocalDate, Weekday: cart.Weekday, Minute: cart.Minute, HasCustomer: cart.HasCustomer, Subtotal: cart.Subtotal}
			for _, l := range cart.Lines {
				pc.Lines = append(pc.Lines, PromoCartLine{ID: l.ID, ProductID: l.ProductID, CategoryID: str(l.CategoryID), Gross: l.Gross, Discounted: l.Discounted})
			}
			got := EvaluatePromos(promos, pc)
			var want []PromoOffer
			for _, e := range c.Expected {
				o := PromoOffer{PromoID: e.PromoID, Amount: e.Amount}
				for _, d := range e.Discounts {
					o.Discounts = append(o.Discounts, PromoDiscount{Line: d.Line, Kind: d.Kind, Value: d.Value, Amount: d.Amount})
				}
				want = append(want, o)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestLocalPartsUsesTheBusinessZone(t *testing.T) {
	// Monday 2026-12-07 18:30 UTC is Tuesday 01:30 in Jakarta.
	at, err := time.Parse(time.RFC3339, "2026-12-07T18:30:00Z")
	if err != nil {
		t.Fatal(err)
	}
	date, wd, min := localParts(at, "Asia/Jakarta")
	if date != "2026-12-08" || wd != 1 || min != 90 {
		t.Fatalf("got %s %d %d", date, wd, min)
	}
}
