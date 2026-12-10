package loyalty

import (
	"encoding/json"
	"os"
	"testing"
)

const vectorDir = "../../../../../packages/contracts/test-vectors/loyalty/"

type rulesJSON struct {
	EarnAmount      int64 `json:"earn_amount"`
	EarnPoints      int64 `json:"earn_points"`
	RedeemValue     int64 `json:"redeem_value"`
	RedeemMinPoints int64 `json:"redeem_min_points"`
	RedeemMaxBP     int64 `json:"redeem_max_bp"`
}

func load(t *testing.T, name string, into any) {
	t.Helper()
	raw, err := os.ReadFile(vectorDir + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func TestPointsVectors(t *testing.T) {
	var v struct {
		Earn []struct {
			Name         string    `json:"name"`
			Total        int64     `json:"total"`
			Rules        rulesJSON `json:"rules"`
			MultiplierBP int64     `json:"multiplier_bp"`
			Expected     int64     `json:"expected"`
		} `json:"earn"`
		RedeemMax []struct {
			Name     string    `json:"name"`
			Balance  int64     `json:"balance"`
			Subtotal int64     `json:"subtotal"`
			Rules    rulesJSON `json:"rules"`
			Expected int64     `json:"expected"`
		} `json:"redeem_max"`
		Tiers []struct {
			Name  string `json:"name"`
			Tiers []struct {
				Name         string `json:"name"`
				MinPoints    int64  `json:"min_points"`
				MultiplierBP int64  `json:"earn_multiplier_bp"`
			} `json:"tiers"`
			Lifetime int64   `json:"lifetime"`
			Expected *string `json:"expected"`
		} `json:"tiers"`
	}
	load(t, "points.json", &v)
	for _, c := range v.Earn {
		got := EarnPoints(c.Total, Rules{EarnAmount: c.Rules.EarnAmount, EarnPoints: c.Rules.EarnPoints}, c.MultiplierBP)
		if got != c.Expected {
			t.Errorf("earn %q: got %d, want %d", c.Name, got, c.Expected)
		}
	}
	for _, c := range v.RedeemMax {
		r := Rules{RedeemValue: c.Rules.RedeemValue, RedeemMinPoints: c.Rules.RedeemMinPoints, RedeemMaxBP: c.Rules.RedeemMaxBP}
		if got := RedeemCap(c.Balance, c.Subtotal, r); got != c.Expected {
			t.Errorf("redeem %q: got %d, want %d", c.Name, got, c.Expected)
		}
	}
	for _, c := range v.Tiers {
		var tiers []Tier
		for _, x := range c.Tiers {
			tiers = append(tiers, Tier{Name: x.Name, MinPoints: x.MinPoints, MultiplierBP: x.MultiplierBP})
		}
		got, ok := TierFor(tiers, c.Lifetime)
		switch {
		case c.Expected == nil && ok:
			t.Errorf("tier %q: got %s, want none", c.Name, got.Name)
		case c.Expected != nil && (!ok || got.Name != *c.Expected):
			t.Errorf("tier %q: got %v/%v, want %s", c.Name, got.Name, ok, *c.Expected)
		}
	}
}

func TestReversalVectors(t *testing.T) {
	var v struct {
		Reversal []struct {
			Name        string `json:"name"`
			Earned      int64  `json:"earned"`
			Base        int64  `json:"base"`
			RefundTotal int64  `json:"refund_total"`
			Remaining   int64  `json:"remaining"`
			Expected    int64  `json:"expected"`
		} `json:"reversal"`
	}
	load(t, "reversal.json", &v)
	for _, c := range v.Reversal {
		if got := ReversePoints(c.Earned, c.Base, c.RefundTotal, c.Remaining); got != c.Expected {
			t.Errorf("reversal %q: got %d, want %d", c.Name, got, c.Expected)
		}
	}
}
