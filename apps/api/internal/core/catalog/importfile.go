package catalog

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"pos/api/internal/core/catalog/api"
)

// This file reads an import file into rows (CORE-10). It knows nothing about the database: the
// columns of the template, how people type numbers in Indonesia and which spreadsheet row a value
// came from, so errors point at the row the owner sees in Excel.

// Import columns. The header of the template uses exactly these names.
const (
	colName     = "nama"
	colVariant  = "varian"
	colPrice    = "harga jual"
	colCost     = "harga modal"
	colCategory = "kategori"
	colSKU      = "sku"
	colBarcode  = "barcode"
	colStock    = "stok awal"
	colTrack    = "lacak stok"
	// Columns of the edit round trip (PAR-05): the export writes them, the import reads them.
	colID       = "id"
	colMinStock = "min stok"
	colStatus   = "status"
)

// Unit columns (PAR-06, module retail.units): the base unit and up to three extra units per row, each a name, how many
// base units it holds and its price. Read and written only while the module is on; blank cells change nothing.
const colBaseUnit = "satuan dasar"

var (
	colUnitName  = [api.MaxImportUnits]string{"satuan 1", "satuan 2", "satuan 3"}
	colUnitQty   = [api.MaxImportUnits]string{"faktor 1", "faktor 2", "faktor 3"}
	colUnitPrice = [api.MaxImportUnits]string{"harga satuan 1", "harga satuan 2", "harga satuan 3"}
)

// unitColumns lists the unit columns in file order.
func unitColumns() []string {
	out := []string{colBaseUnit}
	for i := range colUnitName {
		out = append(out, colUnitName[i], colUnitQty[i], colUnitPrice[i])
	}
	return out
}

// importColumns is the template order (CORE-10 rule 2).
var importColumns = append([]string{colName, colVariant, colPrice, colCost, colCategory, colSKU, colBarcode, colStock, colTrack}, unitColumns()...)

// headerAliases maps a normalised header to its column, so a file typed by hand or exported from
// another app with English headers still reads.
var headerAliases = map[string]string{
	"nama": colName, "nama produk": colName, "produk": colName, "name": colName, "product": colName, "product name": colName,
	"varian": colVariant, "nama varian": colVariant, "variant": colVariant,
	"harga jual": colPrice, "harga": colPrice, "price": colPrice,
	"harga modal": colCost, "modal": colCost, "harga pokok": colCost, "cost": colCost,
	"kategori": colCategory, "category": colCategory,
	"sku": colSKU, "kode": colSKU, "kode barang": colSKU,
	"barcode":   colBarcode,
	"stok awal": colStock, "stok": colStock, "stock": colStock, "initial stock": colStock,
	"lacak stok": colTrack, "track stock": colTrack,
	"id": colID, "id varian": colID, "variant id": colID,
	"min stok": colMinStock, "stok minimal": colMinStock, "minimum stok": colMinStock, "min stock": colMinStock,
	"status": colStatus, "aktif": colStatus, "active": colStatus,
	"satuan dasar": colBaseUnit, "base unit": colBaseUnit,
	"satuan": colUnitName[0], "satuan 1": colUnitName[0], "satuan 2": colUnitName[1], "satuan 3": colUnitName[2],
	"faktor": colUnitQty[0], "faktor 1": colUnitQty[0], "faktor 2": colUnitQty[1], "faktor 3": colUnitQty[2],
	"isi": colUnitQty[0], "isi 1": colUnitQty[0], "isi 2": colUnitQty[1], "isi 3": colUnitQty[2],
	"harga satuan": colUnitPrice[0], "harga satuan 1": colUnitPrice[0], "harga satuan 2": colUnitPrice[1], "harga satuan 3": colUnitPrice[2],
}

var parenthetical = regexp.MustCompile(`\([^)]*\)`)

func normaliseHeader(h string) string {
	h = strings.ToLower(parenthetical.ReplaceAllString(h, " "))
	h = strings.NewReplacer("*", " ", "_", " ", "\u00a0", " ", "\ufeff", "").Replace(h)
	return strings.Join(strings.Fields(h), " ")
}

// sheetRow is one data row: its number in the spreadsheet and its cells by column.
type sheetRow struct {
	num   int
	cells map[string]string
	raw   bool // from .xlsx: numbers are plain (no thousands separators)
}

func fileErr(format string, args ...any) error {
	return api.ErrImportFile.WithDetail(format, args...)
}

// readImportFile returns the data rows of an .xlsx or .csv file: the first non-empty row is the
// header, empty rows are skipped, and more than MaxImportRows data rows is refused.
func readImportFile(data []byte) ([]sheetRow, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fileErr("Berkas kosong.")
	}
	var next func() (num int, cells []string, err error)
	raw := bytes.HasPrefix(data, []byte("PK\x03\x04"))
	if raw {
		f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
			// A 2 MB upload cannot hold more than this honestly; a zip bomb stops here.
			UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 32 << 20,
		})
		if err != nil {
			return nil, fileErr("Berkas .xlsx tidak bisa dibuka. Simpan ulang dari Excel sebagai .xlsx atau .csv.")
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fileErr("Berkas tidak punya lembar kerja.")
		}
		rows, err := f.Rows(sheets[0])
		if err != nil {
			return nil, fileErr("Lembar pertama tidak bisa dibaca.")
		}
		defer rows.Close()
		n := 0
		next = func() (int, []string, error) {
			if !rows.Next() {
				if err := rows.Error(); err != nil {
					return 0, nil, fileErr("Lembar pertama tidak bisa dibaca.")
				}
				return 0, nil, io.EOF
			}
			n++
			cols, err := rows.Columns(excelize.Options{RawCellValue: true})
			if err != nil {
				return 0, nil, fileErr("Baris %d tidak bisa dibaca.", n)
			}
			return n, cols, nil
		}
	} else {
		if !utf8.Valid(data) {
			return nil, fileErr("Berkas .csv harus UTF-8. Di Excel pilih Simpan Sebagai \"CSV UTF-8\".")
		}
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		r := csv.NewReader(bytes.NewReader(data))
		r.Comma = csvDelimiter(data)
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		// The reader skips blank lines; Excel shows them as rows. The row number is the line of the
		// record, less the extra lines taken by quoted line breaks before it.
		extra := 0
		next = func() (int, []string, error) {
			rec, err := r.Read()
			if errors.Is(err, io.EOF) {
				return 0, nil, io.EOF
			}
			if err != nil {
				var pe *csv.ParseError
				line := 0
				if errors.As(err, &pe) {
					line = pe.StartLine - extra
				}
				return 0, nil, fileErr("Baris %d tidak bisa dibaca sebagai CSV.", line)
			}
			first, _ := r.FieldPos(0)
			last, _ := r.FieldPos(len(rec) - 1)
			n := first - extra
			extra += last - first
			return n, rec, nil
		}
	}

	var header []string
	var out []sheetRow
	for {
		num, cells, err := next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if blank(cells) {
			continue
		}
		if header == nil {
			if header, err = readHeader(cells); err != nil {
				return nil, err
			}
			continue
		}
		if len(out) == api.MaxImportRows {
			return nil, api.ErrImportTooManyRows
		}
		row := sheetRow{num: num, cells: map[string]string{}, raw: raw}
		for i, v := range cells {
			if i < len(header) && header[i] != "" {
				row.cells[header[i]] = strings.TrimSpace(v)
			}
		}
		out = append(out, row)
	}
	if header == nil {
		return nil, fileErr("Berkas kosong.")
	}
	return out, nil
}

func blank(cells []string) bool {
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// readHeader maps each header cell to its column; unknown headers are ignored.
func readHeader(cells []string) ([]string, error) {
	header := make([]string, len(cells))
	seen := map[string]bool{}
	for i, c := range cells {
		col, ok := headerAliases[normaliseHeader(c)]
		if !ok {
			continue
		}
		if seen[col] {
			return nil, fileErr("Kolom %q muncul dua kali di judul.", col)
		}
		seen[col] = true
		header[i] = col
	}
	for _, need := range []string{colName, colPrice} {
		if !seen[need] {
			return nil, fileErr("Kolom %q tidak ada di baris judul. Pakai templat dari halaman impor.", need)
		}
	}
	return header, nil
}

// csvDelimiter picks ';', ',' or tab from the first line: Excel in Indonesian locale saves CSV
// with ';'.
func csvDelimiter(data []byte) rune {
	line := data
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		line = data[:i]
	}
	best, n := ',', bytes.Count(line, []byte(","))
	for _, d := range []rune{';', '\t'} {
		if c := bytes.Count(line, []byte(string(d))); c > n {
			best, n = d, c
		}
	}
	return best
}

var (
	reDigits       = regexp.MustCompile(`^\d+$`)
	reDotGroups    = regexp.MustCompile(`^\d{1,3}(\.\d{3})+(,0{1,2})?$`)
	reCommaGroups  = regexp.MustCompile(`^\d{1,3}(,\d{3})+(\.0{1,2})?$`)
	reZeroDecimals = regexp.MustCompile(`^\d+[.,]0{1,2}$`)
)

// parseRupiah reads a whole-rupiah amount as people type it: 15000, 15.000, Rp 15.000, 15,000,
// 15000,00. Anything with real cents, a minus sign or letters is refused: money is never rounded
// on the way in.
func parseRupiah(s string) (int64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\u00a0", " "))
	low := strings.ToLower(s)
	for _, p := range []string{"rp.", "rp", "idr"} {
		if strings.HasPrefix(low, p) {
			s = s[len(p):]
			break
		}
	}
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	switch {
	case reDigits.MatchString(s):
	case reDotGroups.MatchString(s):
		s = strings.ReplaceAll(strings.SplitN(s, ",", 2)[0], ".", "")
	case reCommaGroups.MatchString(s):
		s = strings.ReplaceAll(strings.SplitN(s, ".", 2)[0], ",", "")
	case reZeroDecimals.MatchString(s):
		s = strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == ',' })[0]
	default:
		return 0, false
	}
	if len(s) > 15 {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}

var reQty = regexp.MustCompile(`^\d{1,9}(\.\d{1,3})?$`)

// parseQty reads an opening stock: a non-negative number with at most three decimals (the
// precision of stock_movements). A comma is the decimal mark; dots in 1.000 group thousands.
// A raw value (from .xlsx) is a plain number with a dot as decimal mark. It returns the canonical
// decimal text ("2.5").
func parseQty(s string, raw bool) (string, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	switch {
	case raw:
	case strings.Contains(s, ","):
		s = strings.ReplaceAll(s, ".", "")
		s = strings.Replace(s, ",", ".", 1)
	case reDotGroups.MatchString(s):
		s = strings.ReplaceAll(s, ".", "")
	}
	if !reQty.MatchString(s) {
		return "", false
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	s = strings.TrimLeft(s, "0")
	if s == "" || strings.HasPrefix(s, ".") {
		s = "0" + s
	}
	return s, true
}

// parseYesNo reads the "lacak stok" column.
func parseYesNo(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ya", "y", "yes", "true", "1", "benar":
		return true, true
	case "tidak", "tdk", "no", "n", "false", "0", "salah":
		return false, true
	}
	return false, false
}

// parseStatus reads the "status" column: true is active, false is archived.
func parseStatus(s string) (active, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "aktif", "ya", "y", "yes", "true", "1", "active":
		return true, true
	case "arsip", "diarsipkan", "nonaktif", "tidak aktif", "tidak", "tdk", "no", "n", "false", "0", "archived":
		return false, true
	}
	return false, false
}

// templateExample is the example row of the template.
var templateExample = append([]string{"Es Teh Manis", "Large", "8000", "3000", "Minuman", "ESTEH-L", "", "", "tidak"}, make([]string, 1+3*api.MaxImportUnits)...)

// importTemplate builds the downloadable template.
func importTemplate(format string) ([]byte, string, string, error) {
	switch format {
	case "", "xlsx":
		f := excelize.NewFile()
		defer f.Close()
		sheet := f.GetSheetName(0)
		if err := f.SetSheetName(sheet, "Produk"); err != nil {
			return nil, "", "", err
		}
		sheet = "Produk"
		if err := f.SetSheetRow(sheet, "A1", &importColumns); err != nil {
			return nil, "", "", err
		}
		if err := f.SetSheetRow(sheet, "A2", &templateExample); err != nil {
			return nil, "", "", err
		}
		// SKU and barcode are text: Excel would otherwise turn 0899 into 899.
		style, err := f.NewStyle(&excelize.Style{NumFmt: 49})
		if err == nil {
			_ = f.SetColStyle(sheet, "F:G", style)
		}
		_ = f.SetColWidth(sheet, "A", "A", 28)
		_ = f.SetColWidth(sheet, "B", "R", 14)
		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			return nil, "", "", err
		}
		return buf.Bytes(), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "templat-impor-produk.xlsx", nil
	case "csv":
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write(importColumns)
		_ = w.Write(templateExample)
		w.Flush()
		return buf.Bytes(), "text/csv; charset=utf-8", "templat-impor-produk.csv", w.Error()
	}
	return nil, "", "", fieldErr("format", "invalid", "Pilih xlsx atau csv.")
}
