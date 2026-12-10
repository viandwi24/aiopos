package catalog

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/platform/apperr"
)

func TestParseRupiah(t *testing.T) {
	ok := map[string]int64{
		"15000": 15000, "15.000": 15000, "Rp 15.000": 15000, "Rp15.000,00": 15000, "15,000": 15000,
		"15000,00": 15000, "15000.0": 15000, "1.250.000": 1250000, "0": 0, " IDR 8000 ": 8000, "1,250,000.00": 1250000,
	}
	for in, want := range ok {
		if got, good := parseRupiah(in); !good || got != want {
			t.Errorf("parseRupiah(%q) = %d %v, want %d", in, got, good, want)
		}
	}
	for _, in := range []string{"", "-5000", "15000,5", "1.5", "abc", "15.00.0", "1e4", "12.34", "9999999999999999"} {
		if _, good := parseRupiah(in); good {
			t.Errorf("parseRupiah(%q) accepted", in)
		}
	}
}

func TestParseQty(t *testing.T) {
	cases := []struct {
		in   string
		raw  bool
		want string
		ok   bool
	}{
		{"10", false, "10", true}, {"2,5", false, "2.5", true}, {"1.000", false, "1000", true},
		{"1.000,25", false, "1000.25", true}, {"0", false, "0", true}, {"010", false, "10", true},
		{"1.125", true, "1.125", true}, {"2.50", true, "2.5", true}, {"0.5", true, "0.5", true},
		{"-1", false, "", false}, {"1.2345", true, "", false}, {"x", false, "", false},
	}
	for _, c := range cases {
		got, ok := parseQty(c.in, c.raw)
		if ok != c.ok || got != c.want {
			t.Errorf("parseQty(%q, %v) = %q %v, want %q %v", c.in, c.raw, got, ok, c.want, c.ok)
		}
	}
}

func TestReadImportFileCSV(t *testing.T) {
	// Indonesian Excel saves with ';' and a BOM; headers may be English or decorated.
	data := "\xef\xbb\xbfNama Produk*;Harga Jual (Rp);SKU;kolom lain\n\n Es Teh ; 8.000 ;ET-1;x\n;;;\nKopi;12000;;\n"
	rows, err := readImportFile([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].num != 3 || rows[1].num != 5 {
		t.Fatalf("rows: %+v", rows)
	}
	if rows[0].cells[colName] != "Es Teh" || rows[0].cells[colPrice] != "8.000" || rows[0].cells[colSKU] != "ET-1" || rows[0].raw {
		t.Fatalf("row: %+v", rows[0])
	}

	for name, bad := range map[string]string{
		"no price column":  "nama,sku\nA,B\n",
		"duplicate column": "nama,harga,price\nA,1,2\n",
		"empty":            "  \n",
		"not utf-8":        "nama,harga\n\xff\xfe,1\n",
	} {
		if _, err := readImportFile([]byte(bad)); !isCode(err, "import_file_invalid") {
			t.Errorf("%s: err = %v", name, err)
		}
	}

	var big strings.Builder
	big.WriteString("nama,harga\n")
	for range api.MaxImportRows + 1 {
		big.WriteString("a,1\n")
	}
	if _, err := readImportFile([]byte(big.String())); !isCode(err, "import_too_many_rows") {
		t.Fatalf("5001 rows: %v", err)
	}
}

func TestTemplateReadsBack(t *testing.T) {
	for _, format := range []string{"xlsx", "csv"} {
		data, ctype, name, err := importTemplate(format)
		if err != nil || len(data) == 0 || ctype == "" || !strings.HasSuffix(name, "."+format) {
			t.Fatalf("%s: %v %q %q", format, err, ctype, name)
		}
		rows, err := readImportFile(data)
		if err != nil || len(rows) != 1 || rows[0].num != 2 {
			t.Fatalf("%s: read back %+v %v", format, rows, err)
		}
		for i, col := range importColumns {
			if rows[0].cells[col] != templateExample[i] {
				t.Errorf("%s: %s = %q, want %q", format, col, rows[0].cells[col], templateExample[i])
			}
		}
	}
	if _, _, _, err := importTemplate("pdf"); !isCode(err, "validation_failed") {
		t.Fatalf("pdf: %v", err)
	}
}

func TestReadImportFileXLSXNumbersAndGaps(t *testing.T) {
	f := excelize.NewFile()
	s := f.GetSheetName(0)
	_ = f.SetSheetRow(s, "A1", &[]any{"nama", "harga jual", "stok awal", "barcode"})
	_ = f.SetSheetRow(s, "A2", &[]any{"Gula 1kg", 15000, 2.5, "0899"})
	_ = f.SetSheetRow(s, "A5", &[]any{"Beras", 1250000, 1.125, 8991234567890})
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	rows, err := readImportFile(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].num != 2 || rows[1].num != 5 || !rows[0].raw {
		t.Fatalf("rows: %+v", rows)
	}
	if p, ok := parseRupiah(rows[1].cells[colPrice]); !ok || p != 1250000 {
		t.Fatalf("price %q", rows[1].cells[colPrice])
	}
	if q, ok := parseQty(rows[1].cells[colStock], true); !ok || q != "1.125" {
		t.Fatalf("stock %q", rows[1].cells[colStock])
	}
	if rows[0].cells[colBarcode] != "0899" || rows[1].cells[colBarcode] != "8991234567890" {
		t.Fatalf("barcodes %q %q", rows[0].cells[colBarcode], rows[1].cells[colBarcode])
	}
}

func isCode(err error, code string) bool {
	e, ok := apperr.As(err)
	return ok && e.Code() == code
}
