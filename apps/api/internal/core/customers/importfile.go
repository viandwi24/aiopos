package customers

import (
	"regexp"
	"strings"
	"time"

	"pos/api/internal/core/customers/api"
	"pos/api/internal/platform/sheetfile"
)

// Import columns (PAR-04). The header of the template uses exactly these names.
const (
	colName  = "nama"
	colPhone = "nomor hp"
	colNote  = "catatan"
	colLimit = "batas kasbon"
)

var importColumns = []string{colName, colPhone, colNote, colLimit}

// headerAliases maps a normalised header to its column, so a file typed by hand or exported from
// another app (Kasir Pintar, English headers) still reads.
var headerAliases = map[string]string{
	"nama": colName, "nama pelanggan": colName, "pelanggan": colName, "name": colName, "customer": colName, "customer name": colName,
	"nomor hp": colPhone, "no hp": colPhone, "no. hp": colPhone, "hp": colPhone, "nomor handphone": colPhone,
	"no handphone": colPhone, "no. handphone": colPhone, "telepon": colPhone, "no telepon": colPhone, "no. telepon": colPhone,
	"nomor telepon": colPhone, "telp": colPhone, "no telp": colPhone, "whatsapp": colPhone, "wa": colPhone, "phone": colPhone,
	"phone number": colPhone, "mobile": colPhone,
	"catatan": colNote, "keterangan": colNote, "note": colNote, "notes": colNote,
	"batas kasbon": colLimit, "limit kasbon": colLimit, "batas utang": colLimit, "receivable limit": colLimit,
}

func fileErr(format string, args ...any) error { return api.ErrImportFile.WithDetail(format, args...) }

func readImportFile(data []byte) ([]sheetfile.Row, error) {
	return sheetfile.Read(data, sheetfile.Options{
		Aliases: headerAliases, Required: []string{colName}, MaxRows: api.MaxImportRows,
		Invalid: fileErr, TooMany: api.ErrImportTooManyRows,
	})
}

var reAllDigits = regexp.MustCompile(`^\d+$`)

// importPhone reads a phone cell like the cashier does (NormalizePhone: 0812, +62 812, 62812). One
// addition for files: Excel drops the leading 0 of a number typed as a number, so 812... with digits
// only is read as 0812... A number that is not a phone is refused.
func importPhone(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if compact := strings.NewReplacer(" ", "", "-", "", ".", "").Replace(s); reAllDigits.MatchString(compact) && strings.HasPrefix(compact, "8") {
		s = "0" + compact
	}
	return NormalizePhone(s)
}

// templateExample is the example row of the template.
var templateExample = []any{"Budi Santoso", "081234567890", "Langganan pagi", int64(500000)}

var templateNotes = [][]any{
	{"Isi mulai baris 2 di lembar \"Pelanggan\"; hapus baris contoh."},
	{"nama: wajib, paling panjang 100 karakter."},
	{"nomor hp: boleh kosong. 0812..., +62 812... dan 62812... dianggap sama. Satu nomor hanya untuk satu pelanggan."},
	{"catatan: boleh kosong, paling panjang 500 karakter."},
	{"batas kasbon: boleh kosong, rupiah bulat (contoh 500000 atau 500.000). Butuh izin mengatur batas kasbon."},
	{"Impor tidak mengubah kasbon yang sudah ada."},
	{"Simpan nomor HP hanya bila pelanggan setuju (persetujuan lisan cukup)."},
}

func importTemplate(format string) (api.File, error) {
	t := sheetfile.Table{Title: "Pelanggan", Headers: importColumns, Rows: [][]any{templateExample}}
	switch format {
	case "", "xlsx":
		notes := sheetfile.Table{Title: "Petunjuk", Headers: []string{"Petunjuk"}, Rows: templateNotes}
		data, err := sheetfile.XLSX(t, notes)
		return api.File{Data: data, ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", FileName: "templat-impor-pelanggan.xlsx"}, err
	case "csv":
		data, err := sheetfile.CSV(t)
		return api.File{Data: data, ContentType: "text/csv; charset=utf-8", FileName: "templat-impor-pelanggan.csv"}, err
	}
	return api.File{}, badRequest("format: pilih xlsx atau csv.")
}

func exportFileName(day time.Time, format string) string {
	return "pelanggan-" + day.Format("2006-01-02") + "." + format
}
