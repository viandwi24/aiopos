package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Customer import and export (PAR-04, docs/specs/customers.md).
const (
	MaxImportRows          = 5000
	MaxImportFileNameLen   = 200
	ImportModeAllOrNothing = "all_or_nothing"
	ImportModeValidOnly    = "valid_only"
	ImportExistingSkip     = "skip"
	ImportExistingUpdate   = "update"
)

// Import row actions.
const (
	ImportCreate = "create" // a new customer
	ImportUpdate = "update" // the customer exists and on_existing is update
	ImportSkip   = "skip"   // the customer exists and on_existing is skip (or nothing would change)
	ImportError  = "error"
)

var (
	// ErrImportFile: the file is not a readable .xlsx or .csv, or its header lacks a required column.
	ErrImportFile = apperr.New(apperr.KindUnprocessable, "import_file_invalid", "Berkas impor tidak bisa dibaca")
	// ErrImportTooManyRows: more than MaxImportRows data rows.
	ErrImportTooManyRows = apperr.New(apperr.KindUnprocessable, "import_too_many_rows", "Berkas melebihi 5.000 baris").
				WithDetail("Pisahkan berkas menjadi beberapa bagian, paling banyak %d baris tiap berkas.", MaxImportRows)
)

// ImportRequest is one uploaded customer file.
type ImportRequest struct {
	FileName   string
	Data       []byte
	Mode       string // ImportModeAllOrNothing (default) or ImportModeValidOnly
	DryRun     bool   // check and report only; write nothing
	OnExisting string // ImportExistingSkip (default) or ImportExistingUpdate: rows whose phone (or name, without a phone) exists
}

// ImportRowError is one problem: spreadsheet row number (the header is row 1), column name as in
// the template, a stable code and a message in Indonesian.
type ImportRowError struct {
	Row     int
	Column  string
	Code    string
	Message string
}

// ImportRow is what happened (or would happen, in a dry run) to one data row.
type ImportRow struct {
	Row        int
	Action     string
	Name       string
	Phone      string
	CustomerID *uuid.UUID
}

// ImportResult is the report of an import. ImportID is set when something was committed.
type ImportResult struct {
	ImportID  *uuid.UUID
	DryRun    bool
	Committed bool
	Mode      string
	TotalRows int
	ValidRows int
	Created   int
	Updated   int
	Skipped   int
	Errors    []ImportRowError
	Rows      []ImportRow
}

// File is a generated file.
type File struct {
	Data        []byte
	ContentType string
	FileName    string
}

// Transfer is the Excel import and export of customers. The caller needs customer.manage (the route
// policy); a limit column needs receivable.over_limit, which the service checks.
type Transfer interface {
	ImportCustomers(ctx context.Context, businessID uuid.UUID, in ImportRequest, by Actor) (ImportResult, error)
	// ImportTemplate returns the empty template with an example row: format "xlsx" (default) or "csv".
	ImportTemplate(format string) (File, error)
	// ExportCustomers writes every customer (archived ones only with includeArchived) as xlsx or csv.
	ExportCustomers(ctx context.Context, businessID uuid.UUID, format string, includeArchived bool, by Actor) (File, error)
}
