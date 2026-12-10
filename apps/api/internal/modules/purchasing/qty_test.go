package purchasing

import "testing"

func TestParseAndFormatQty(t *testing.T) {
	ok := map[string]int64{"1": 1000, "2.5": 2500, "0.001": 1, "12.340": 12340, " 3 ": 3000}
	for in, want := range ok {
		got, err := parseQty(in)
		if err != nil || got != want {
			t.Errorf("parseQty(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "0.000", "-1", "1.2345", "1.", ".5", "abc", "1e3", "99999999", "1000001"} {
		if _, err := parseQty(in); err == nil {
			t.Errorf("parseQty(%q) accepted", in)
		}
	}
	for in, want := range map[int64]string{1000: "1", 2500: "2.5", 1: "0.001", 12340: "12.34"} {
		if got := formatQty(in); got != want {
			t.Errorf("formatQty(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestLineTotalRoundsHalfUp(t *testing.T) {
	cases := []struct{ cost, qty, want int64 }{
		{12500, 2000, 25000}, // 2 x 12.500
		{3333, 1500, 5000},   // 1.5 x 3.333 = 4999.5 -> 5000
		{1, 1, 0},            // 0.001 x 1 = 0.001 -> 0
		{1, 500, 1},          // 0.5 -> 1
		{999_999_999, 1_000_000_000, 999_999_999_000_000},
	}
	for _, c := range cases {
		if got := lineTotal(c.cost, c.qty); got != c.want {
			t.Errorf("lineTotal(%d, %d) = %d, want %d", c.cost, c.qty, got, c.want)
		}
	}
}
