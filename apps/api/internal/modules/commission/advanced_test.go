package commission

import (
	"testing"

	"pos/api/internal/modules/commission/api"
)

func TestBonusOfPicksTheHighestTierReachedAndRoundsHalfUp(t *testing.T) {
	tiers := []api.Tier{{MinBase: 5_000_000, BonusRateBP: 100}, {MinBase: 10_000_000, BonusRateBP: 250}}
	cases := []struct {
		name  string
		base  int64
		bonus int64
		min   int64 // 0 = no tier reached
	}{
		{"below the first target", 4_999_999, 0, 0},
		{"exactly the first target", 5_000_000, 50_000, 5_000_000},
		{"between the targets", 7_500_000, 75_000, 5_000_000},
		{"exactly the top target", 10_000_000, 250_000, 10_000_000},
		{"above the top target", 10_000_002, 250_000, 10_000_000}, // 250.000,05 rounds down
		{"nothing sold", 0, 0, 0},
		{"net negative (refunds)", -100, 0, 0},
	}
	for _, c := range cases {
		bonus, reached := BonusOf(c.base, tiers)
		var min int64
		if reached != nil {
			min = reached.MinBase
		}
		want := c.bonus
		if bonus != want || min != c.min {
			t.Errorf("%s: base %d gave bonus %d (tier %d), want %d (tier %d)", c.name, c.base, bonus, min, want, c.min)
		}
	}
	if b, r := BonusOf(1_000_000, nil); b != 0 || r != nil {
		t.Errorf("no tiers gave %d %v", b, r)
	}
	// .5 goes up: 1.250 x 1% = 12,5 -> 13.
	if b, _ := BonusOf(1_250, []api.Tier{{MinBase: 1, BonusRateBP: 100}}); b != 13 {
		t.Errorf("12,5 rounded to %d, want 13", b)
	}
}

func TestPayStatus(t *testing.T) {
	for _, c := range []struct {
		due, paid int64
		want      string
	}{{0, 0, api.PayNone}, {1500, 0, api.PayUnpaid}, {1500, 1000, api.PayPartial}, {1500, 1500, api.PayPaid}, {1500, 1600, api.PayOver}, {0, 100, api.PayOver}} {
		if got := payStatus(c.due, c.paid); got != c.want {
			t.Errorf("payStatus(%d, %d) = %s, want %s", c.due, c.paid, got, c.want)
		}
	}
}
