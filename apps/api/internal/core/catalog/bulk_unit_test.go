package catalog

import "testing"

func TestAdjustPrice(t *testing.T) {
	cases := []struct {
		price int64
		mode  string
		value int64
		want  int64
		ok    bool
	}{
		{10000, "percent", 10, 11000, true},
		{10000, "percent", -5, 9500, true},
		{105, "percent", 10, 116, true},   // 10.5 rounds up
		{105, "percent", -10, 94, true},   // delta -10.5 rounds away from zero to -11
		{99, "percent", 1, 100, true},     // 0.99 rounds up
		{1, "percent", 49, 1, true},       // 0.49 rounds down
		{1000, "amount", -1000, 0, true},  // zero is allowed
		{1000, "amount", -1001, 0, false}, // never negative
		{9_999_999_999, "amount", 5, 0, false},
		{0, "percent", 50, 0, true},
	}
	for _, c := range cases {
		got, ok := adjustPrice(c.price, c.mode, c.value)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("adjustPrice(%d, %s, %d) = %d, %v; want %d, %v", c.price, c.mode, c.value, got, ok, c.want, c.ok)
		}
	}
}

func TestParseStatusAndCanonicalQty(t *testing.T) {
	for in, want := range map[string]bool{"aktif": true, "Ya": true, "arsip": false, "nonaktif": false, "TIDAK": false} {
		if got, ok := parseStatus(in); !ok || got != want {
			t.Errorf("parseStatus(%q) = %v, %v", in, got, ok)
		}
	}
	if _, ok := parseStatus("mungkin"); ok {
		t.Error("parseStatus accepted nonsense")
	}
	for in, want := range map[string]string{"5.000": "5", "2.500": "2.5", "0.000": "0", "": "", "12": "12"} {
		if got := canonicalQty(in); got != want {
			t.Errorf("canonicalQty(%q) = %q, want %q", in, got, want)
		}
	}
}
