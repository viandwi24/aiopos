package sales

import "testing"

func TestParseMilli(t *testing.T) {
	for in, want := range map[string]int64{"1": 1000, "2": 2000, "0.5": 500, "1.250": 1250, "0.001": 1, "12.3": 12300, "0": 0} {
		got, ok := parseMilli(in)
		if !ok || got != want {
			t.Errorf("parseMilli(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", ".5", "-1", "1.2345", "1e3", "1.5e0", "abc", "1,5", "1234567890", "+1", " 1"} {
		if got, ok := parseMilli(in); ok {
			t.Errorf("parseMilli(%q) = %d; want it refused", in, got)
		}
	}
}
