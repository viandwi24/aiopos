// Package sheetfile reads an uploaded .xlsx or .csv into rows and writes small tables as .xlsx or
// .csv. It knows nothing about the database or the domain: callers give the column names they accept
// and what to say when the file is wrong. The customer import (PAR-04) uses it; the product import
// (core/catalog) has its own copy of the same reading rules and may move here later.
package sheetfile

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
)

// Row is one data row: its number in the spreadsheet (the header is row 1) and its cells by column.
type Row struct {
	Num   int
	Cells map[string]string
	Raw   bool // from .xlsx: numbers are plain (no thousands separators)
}

// Options says which columns a file may have and how to refuse a bad one.
type Options struct {
	// Aliases maps a normalised header (see NormaliseHeader) to its column name.
	Aliases map[string]string
	// Required columns must be in the header.
	Required []string
	// MaxRows is the most data rows accepted; more calls TooMany.
	MaxRows int
	// Invalid builds the error for an unreadable file; TooMany is returned for too many rows.
	Invalid func(format string, args ...any) error
	TooMany error
}

var parenthetical = regexp.MustCompile(`\([^)]*\)`)

// NormaliseHeader lower-cases a header and drops marks, so "Nomor HP (wajib) *" is "nomor hp".
func NormaliseHeader(h string) string {
	h = strings.ToLower(parenthetical.ReplaceAllString(h, " "))
	h = strings.NewReplacer("*", " ", "_", " ", "\u00a0", " ", "\ufeff", "").Replace(h)
	return strings.Join(strings.Fields(h), " ")
}

// Read returns the data rows of an .xlsx or .csv file: the first non-empty row is the header, empty
// rows are skipped, unknown header cells are ignored.
func Read(data []byte, o Options) ([]Row, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, o.Invalid("Berkas kosong.")
	}
	var next func() (num int, cells []string, err error)
	raw := bytes.HasPrefix(data, []byte("PK\x03\x04"))
	if raw {
		f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
			// A 2 MB upload cannot hold more than this honestly; a zip bomb stops here.
			UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 32 << 20,
		})
		if err != nil {
			return nil, o.Invalid("Berkas .xlsx tidak bisa dibuka. Simpan ulang dari Excel sebagai .xlsx atau .csv.")
		}
		defer f.Close() //nolint:errcheck
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, o.Invalid("Berkas tidak punya lembar kerja.")
		}
		rows, err := f.Rows(sheets[0])
		if err != nil {
			return nil, o.Invalid("Lembar pertama tidak bisa dibaca.")
		}
		defer rows.Close() //nolint:errcheck
		n := 0
		next = func() (int, []string, error) {
			if !rows.Next() {
				if err := rows.Error(); err != nil {
					return 0, nil, o.Invalid("Lembar pertama tidak bisa dibaca.")
				}
				return 0, nil, io.EOF
			}
			n++
			cols, err := rows.Columns(excelize.Options{RawCellValue: true})
			if err != nil {
				return 0, nil, o.Invalid("Baris %d tidak bisa dibaca.", n)
			}
			return n, cols, nil
		}
	} else {
		if !utf8.Valid(data) {
			return nil, o.Invalid("Berkas .csv harus UTF-8. Di Excel pilih Simpan Sebagai \"CSV UTF-8\".")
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
				return 0, nil, o.Invalid("Baris %d tidak bisa dibaca sebagai CSV.", line)
			}
			first, _ := r.FieldPos(0)
			last, _ := r.FieldPos(len(rec) - 1)
			n := first - extra
			extra += last - first
			return n, rec, nil
		}
	}

	var header []string
	var out []Row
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
			if header, err = readHeader(cells, o); err != nil {
				return nil, err
			}
			continue
		}
		if len(out) == o.MaxRows {
			return nil, o.TooMany
		}
		row := Row{Num: num, Cells: map[string]string{}, Raw: raw}
		for i, v := range cells {
			if i < len(header) && header[i] != "" {
				row.Cells[header[i]] = strings.TrimSpace(v)
			}
		}
		out = append(out, row)
	}
	if header == nil {
		return nil, o.Invalid("Berkas kosong.")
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

func readHeader(cells []string, o Options) ([]string, error) {
	header := make([]string, len(cells))
	seen := map[string]bool{}
	for i, c := range cells {
		col, ok := o.Aliases[NormaliseHeader(c)]
		if !ok {
			continue
		}
		if seen[col] {
			return nil, o.Invalid("Kolom %q muncul dua kali di judul.", col)
		}
		seen[col] = true
		header[i] = col
	}
	for _, need := range o.Required {
		if !seen[need] {
			return nil, o.Invalid("Kolom %q tidak ada di baris judul. Pakai templat dari halaman impor.", need)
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

// ParseRupiah reads a whole-rupiah amount as people type it: 15000, 15.000, Rp 15.000, 15,000,
// 15000,00. Anything with real cents, a minus sign or letters is refused: money is never rounded
// on the way in.
func ParseRupiah(s string) (int64, bool) {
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
