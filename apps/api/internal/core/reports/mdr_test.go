package reports

import "testing"

func TestMdrOfRounding(t *testing.T) {
	cases := []struct {
		name   string
		amount int64
		bp     int32
		fixed  int64
		want   int64
	}{
		{"0.7 percent of 100k", 100_000, 70, 0, 700},
		{"half rupiah rounds up", 1_250, 40, 0, 5},  // 5.0 exact
		{"x.5 rounds up", 1_375, 40, 0, 6},          // 5.5 -> 6
		{"below half rounds down", 1_362, 40, 0, 5}, // 5.448 -> 5
		{"fixed per transaction", 20_000, 0, 500, 500},
		{"percent plus fixed", 10_000, 70, 250, 320}, // 70 + 250
		{"tiny amount rounds to zero percent part", 10, 70, 0, 0},
		{"zero amount", 0, 70, 500, 0},
		{"negative amount", -5, 70, 500, 0},
		{"no rate", 50_000, 0, 0, 0},
		{"wide product", 9_000_000_000_000, 10000, 0, 9_000_000_000_000},
	}
	for _, c := range cases {
		if got := MdrOf(c.amount, c.bp, c.fixed); got != c.want {
			t.Errorf("%s: MdrOf(%d, %d, %d) = %d, want %d", c.name, c.amount, c.bp, c.fixed, got, c.want)
		}
	}
}
