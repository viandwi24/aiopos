package stock

import "testing"

func TestQtyRoundTrip(t *testing.T) {
	for in, want := range map[string]string{
		"12": "12", "12.000": "12", "-3.500": "-3.5", "0.001": "0.001", "+7.10": "7.1", "0": "0", "-0.250": "-0.25",
	} {
		v, err := parseQty(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got := formatQty(v); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
	for _, bad := range []string{"", "1.2345", "1,5", "abc", "1.", ".5", "--1", "1e3", "99999999999"} {
		if _, err := parseQty(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestAdjustReasonFollowsTheSign(t *testing.T) {
	cases := []struct {
		qty, reason string
		ok          bool
	}{
		{"5", "received", true}, {"-5", "received", false},
		{"-1", "damaged", true}, {"1", "damaged", false},
		{"-1", "lost", true}, {"2", "lost", false},
		{"2", "correction", true}, {"-2", "correction", true},
		{"0", "correction", false}, {"1", "stolen", false},
	}
	for _, c := range cases {
		if _, err := checkAdjust(c.qty, c.reason, ""); (err == nil) != c.ok {
			t.Errorf("%s %s: err %v", c.qty, c.reason, err)
		}
	}
}
