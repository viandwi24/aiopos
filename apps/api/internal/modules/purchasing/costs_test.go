package purchasing

import "testing"

func ip(v int64) *int64 { return &v }

// The vectors of the moving average (docs/specs/modules/inventory-purchasing.md, "Rata-rata bergerak"). Quantities
// are thousandths; the result is whole rupiah, half up.
func TestMovingAverageVectors(t *testing.T) {
	cases := []struct {
		name        string
		basis       *int64
		onHand, qty int64
		unit        int64
		want        int64
	}{
		{"no cost yet takes the price", nil, 0, 10_000, 1000, 1000},
		{"nothing on hand takes the price", ip(5000), 0, 10_000, 1200, 1200},
		{"10 at 1000 then 10 at 1200", ip(1000), 10_000, 10_000, 1200, 1100},
		{"20 at 1100 then 20 at 1300", ip(1100), 20_000, 20_000, 1300, 1200},
		{"exact half rounds up", ip(1000), 1000, 1000, 1001, 1001},             // 1000.5
		{"a third rounds down", ip(1000), 3000, 4000, 1100, 1057},              // 1057.14
		{"two thirds rounds up", ip(1000), 1000, 2000, 1001, 1001},             // 1000.67
		{"decimal quantities", ip(1000), 2500, 1500, 1400, 1150},               // (2.5 x 1000 + 1.5 x 1400) / 4
		{"negative stock counts as nothing", ip(900), -3000, 2000, 1500, 1500}, //
		{"free goods keep the cost", ip(900), 5000, 2000, 0, 900},              //
		{"free goods with no cost", nil, 5000, 2000, 0, 0},                     //
		{"a huge shelf does not overflow", ip(1_000_000_000), 100_000_000_000_000, 1_000_000_000, 1_000_000_000, 1_000_000_000},
		{"a huge shelf at another price", ip(1_000_000_000), 1_000_000_000, 1_000_000_000, 500_000_000, 750_000_000},
	}
	for _, c := range cases {
		if got := movingAverage(c.basis, c.onHand, c.qty, c.unit); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

func TestCreditNumberFollowsTheReturn(t *testing.T) {
	if got := creditNumber("PR-00007"); got != "NK-00007" {
		t.Fatalf("got %s", got)
	}
}
