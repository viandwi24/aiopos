package billing

import "testing"

func TestQuoteBundle(t *testing.T) {
	// Test numbers only: no price or discount is decided (Q8).
	cases := []struct {
		unit            int64
		outlets, months int
		bp              int
		list, disc, tot int64
		perMonth        int64
	}{
		{1000, 1, 6, 1000, 6000, 600, 5400, 900},
		{1000, 3, 12, 0, 36000, 0, 36000, 3000},
		{999, 1, 3, 1, 2997, 0, 2997, 999},     // 0,3 rupiah of discount rounds down
		{1001, 1, 5, 100, 5005, 50, 4955, 991}, // 50,05 rounds down, 4955/5 = 991
		{1005, 1, 2, 250, 2010, 50, 1960, 980}, // 50,25 rounds down
		{1010, 1, 2, 250, 2020, 51, 1969, 985}, // 50,5 rounds half up, 1969/2 = 984,5 rounds up
		{1000, 2, 2, 10000, 4000, 4000, 0, 0},  // a full discount is allowed data
	}
	for _, c := range cases {
		got := QuoteBundle(c.unit, c.outlets, c.months, c.bp)
		if got.List != c.list || got.Discount != c.disc || got.Total != c.tot || got.PerMonth != c.perMonth || got.Outlets != c.outlets {
			t.Errorf("QuoteBundle(%d,%d,%d,%d) = %+v, want list %d discount %d total %d per month %d",
				c.unit, c.outlets, c.months, c.bp, got, c.list, c.disc, c.tot, c.perMonth)
		}
	}
}
