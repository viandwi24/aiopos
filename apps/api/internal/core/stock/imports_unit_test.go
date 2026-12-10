package stock

import "testing"

func TestImportQty(t *testing.T) {
	cases := []struct {
		in   string
		raw  bool
		want int64
		ok   bool
	}{
		{"42", false, 42000, true},
		{"2,5", false, 2500, true},
		{"1.000", false, 1000000, true},
		{"1.000,5", false, 1000500, true},
		{"-3", false, -3000, true},
		{"2.5", true, 2500, true},
		{"abc", false, 0, false},
		{"1,2345", false, 0, false},
	}
	for _, c := range cases {
		got, ok := importQty(c.in, c.raw)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("importQty(%q, %v) = %d, %v; want %d, %v", c.in, c.raw, got, ok, c.want, c.ok)
		}
	}
}
