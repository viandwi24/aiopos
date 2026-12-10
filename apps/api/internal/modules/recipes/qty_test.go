package recipes

import "testing"

func TestParseMilli(t *testing.T) {
	cases := map[string]int64{"1": 1000, "2.5": 2500, "2.500": 2500, "0.001": 1, "12": 12000}
	for in, want := range cases {
		got, err := parseMilli(in)
		if err != nil || got != want {
			t.Errorf("parseMilli(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "1.2345", "x"} {
		if _, err := parseMilli(bad); err == nil {
			t.Errorf("parseMilli(%q) should fail", bad)
		}
	}
}

func TestConsumptionRoundsHalfUp(t *testing.T) {
	cases := []struct{ recipe, milli, want int64 }{
		{18, 1000, 18}, {18, 2500, 45}, {1, 500, 1}, {1, 499, 0}, {7, 1500, 11}, {200, 3000, 600},
		{1_000_000_000, 999_999_999, 1_000_000_000}, {1_000_000_000, 1_000_000_000_000_000_000, 1_000_000_000}, {900_000_000, 1000, 900_000_000},
	}
	for _, c := range cases {
		if got := consumption(c.recipe, c.milli); got != c.want {
			t.Errorf("consumption(%d,%d) = %d, want %d", c.recipe, c.milli, got, c.want)
		}
	}
}

func TestGiveBackIsProportionalAndCapped(t *testing.T) {
	// 3 portions consumed 54 g; refunding 1 of 3 gives 18 g back.
	if got := giveBack(54, 0, 1000, 3000); got != 18 {
		t.Errorf("one of three = %d", got)
	}
	// After 36 g came back, refunding all 3 again may only return the 18 g that is still out.
	if got := giveBack(54, 36, 3000, 3000); got != 18 {
		t.Errorf("cap = %d", got)
	}
	// Refunds of 1 of 3 three times give exactly what was consumed, never more.
	total, returned := int64(0), int64(0)
	for i := 0; i < 4; i++ {
		n := giveBack(10, returned, 1000, 3000)
		total += n
		returned += n
	}
	if total != 10 {
		t.Errorf("total returned = %d, want 10", total)
	}
	if got := giveBack(10, 0, 1000, 0); got != 0 {
		t.Errorf("zero line = %d", got)
	}
}
