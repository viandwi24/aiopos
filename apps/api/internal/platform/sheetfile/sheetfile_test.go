package sheetfile

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

var errTooMany = errors.New("too many")

func opts(max int) Options {
	return Options{
		Aliases:  map[string]string{"nama": "nama", "hp": "hp", "no. hp": "hp"},
		Required: []string{"nama"}, MaxRows: max, TooMany: errTooMany,
		Invalid: func(f string, a ...any) error { return fmt.Errorf(f, a...) },
	}
}

func TestReadCSV(t *testing.T) {
	rows, err := Read([]byte("\xef\xbb\xbfNama;No. HP;ignored\r\n\r\nAni;0812;x\r\n\"Budi\nBesar\";0813;y\r\nCici;;z\r\n"), opts(10))
	if err != nil || len(rows) != 3 {
		t.Fatalf("%v %v", rows, err)
	}
	// Row numbers are the spreadsheet's: the blank line 2 is skipped, a quoted line break is one row.
	if rows[0].Num != 3 || rows[1].Num != 4 || rows[2].Num != 5 {
		t.Fatalf("rows %d %d %d", rows[0].Num, rows[1].Num, rows[2].Num)
	}
	if rows[0].Cells["hp"] != "0812" || rows[1].Cells["nama"] != "Budi\nBesar" || rows[0].Cells["ignored"] != "" {
		t.Fatalf("cells %v", rows)
	}
}

func TestReadRefusals(t *testing.T) {
	for name, data := range map[string]string{
		"empty":           "  \n",
		"no required":     "hp\n0812\n",
		"duplicate":       "nama,Nama\nA,B\n",
		"not utf-8":       "nama\n\xff\xfe\n",
		"only the header": "",
	} {
		if _, err := Read([]byte(data), opts(10)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Read([]byte("nama\nA\nB\nC\n"), opts(2)); !errors.Is(err, errTooMany) {
		t.Fatalf("too many: %v", err)
	}
	if rows, err := Read([]byte(strings.Repeat("nama\nA\n", 1)), opts(1)); err != nil || len(rows) != 1 {
		t.Fatalf("at the limit: %v %v", rows, err)
	}
}

func TestParseRupiah(t *testing.T) {
	for in, want := range map[string]int64{"15000": 15000, "15.000": 15000, "Rp 15.000": 15000, "15,000": 15000, "15000,00": 15000, "0": 0} {
		if got, ok := ParseRupiah(in); !ok || got != want {
			t.Errorf("%q: %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "abc", "-5", "1,5", "15000,50", "1e6"} {
		if _, ok := ParseRupiah(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestWriteThenRead(t *testing.T) {
	tab := Table{Title: "T", Headers: []string{"nama", "hp"}, Rows: [][]any{{"=SUM(A1)", "0812"}, {"Ani", nil}}}
	for name, write := range map[string]func(...Table) ([]byte, error){"csv": CSV, "xlsx": XLSX} {
		data, err := write(tab)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := Read(data, opts(10))
		if err != nil || len(rows) != 2 || rows[0].Cells["hp"] != "0812" {
			t.Fatalf("%s: %v %v", name, rows, err)
		}
		if name == "csv" && rows[0].Cells["nama"] != "'=SUM(A1)" {
			t.Fatalf("formula not defused: %q", rows[0].Cells["nama"])
		}
	}
}

func TestCSVKeepsInternationalPhone(t *testing.T) {
	tab := Table{Title: "T", Headers: []string{"nama", "hp"}, Rows: [][]any{{"Ani", "+628123456789"}, {"Budi", "+62 812"}, {"Cici", "+cmd|x"}, {"Dedi", "-5"}}}
	data, err := CSV(tab)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Read(data, opts(10))
	if err != nil || len(rows) != 4 {
		t.Fatalf("%v %v", rows, err)
	}
	want := []string{"+628123456789", "'+62 812", "'+cmd|x", "'-5"}
	for i, w := range want {
		if rows[i].Cells["hp"] != w {
			t.Errorf("row %d: %q, want %q", i, rows[i].Cells["hp"], w)
		}
	}
}
