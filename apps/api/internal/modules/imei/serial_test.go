package imei

import "testing"

func TestLuhnAndCheck(t *testing.T) {
	cases := []struct {
		kind, serial, want string
	}{
		{"imei", "490154203237518", ""}, // the well known sample IMEI
		{"imei", "490154203237519", "bad_check_digit"},
		{"imei", "49015420323751", "invalid_format"},
		{"imei", "49015420323751A", "invalid_format"},
		{"imei", "", "invalid_format"},
		{"serial", "SN-0001/A", ""},
		{"serial", "AB", "invalid_format"},
		{"serial", "SN 0001", "invalid_format"}, // spaces are removed by Normalize, never by Check
		{"serial", "SN#1", "invalid_format"},
	}
	for _, c := range cases {
		if got := Check(c.kind, c.serial); got != c.want {
			t.Errorf("Check(%s, %q) = %q, want %q", c.kind, c.serial, got, c.want)
		}
	}
	if got := Normalize(" sn 00 01\t"); got != "SN0001" {
		t.Errorf("Normalize = %q", got)
	}
	if LuhnValid("") || LuhnValid("12a4") {
		t.Error("LuhnValid accepted a bad string")
	}
}
