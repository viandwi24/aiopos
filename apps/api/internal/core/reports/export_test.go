package reports

import (
	"bytes"
	"encoding/csv"
	"testing"
)

func TestAddDecimal(t *testing.T) {
	for _, c := range []struct{ a, b, want string }{
		{"0", "2", "2"}, {"1.5", "0.250", "1.75"}, {"2.000", "1", "3"}, {"0", "0", "0"},
	} {
		if got := addDecimal(c.a, c.b); got != c.want {
			t.Errorf("%s + %s = %s, want %s", c.a, c.b, got, c.want)
		}
	}
}

func TestCSVKeepsTextFromBecomingAFormula(t *testing.T) {
	data, err := writeCSV([]table{{title: "T", headers: []string{"Nama", "Nilai"}, rows: [][]any{
		{"=HYPERLINK(\"x\")", int64(-5000)}, {"Kopi", nil},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// A negative figure stays a number; text that starts like a formula is quoted.
	if recs[1][0] != "'=HYPERLINK(\"x\")" || recs[1][1] != "-5000" || recs[2][1] != "" {
		t.Fatalf("%q", recs)
	}
}
