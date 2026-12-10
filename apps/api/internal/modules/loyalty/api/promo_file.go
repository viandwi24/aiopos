package api

// Promo file (PAR-23): promos in and out of .xlsx and .csv.

// PromosImportRequest is a promo file. A row whose name matches an active promo (ignoring case) changes it,
// any other row makes a new one. Nothing is written on a dry run or when any row is wrong.
type PromosImportRequest struct {
	FileName string
	Data     []byte
	DryRun   bool
}

// PromosImportResult is the report of a promo import.
type PromosImportResult struct {
	DryRun    bool
	Committed bool
	TotalRows int
	Created   int
	Updated   int
	Unchanged int
	Errors    []PointsImportError // the same shape as a points file's: spreadsheet row, column, code, message
}

// PromosExport is the table of the active promos, in the columns an import reads back.
type PromosExport struct {
	Headers []string
	Rows    [][]any
}

// PromosTemplateHeaders are the columns of the promo file, in order.
var PromosTemplateHeaders = []string{
	"nama", "aktif", "mulai", "selesai", "hari", "jam mulai", "jam selesai", "minimum belanja", "khusus member",
	"cakupan", "produk", "kategori", "jenis hadiah", "nilai",
}
