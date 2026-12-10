// Package api is the public surface of the module retail.price_types (PAR-07, docs/specs/modules/retail-price-types.md):
// what the HTTP layer and the sync wiring may call. Everything else of the module stays internal
// (module-system.md section 5).
package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registries.
const Key = "retail.price_types"

// MutationTag is the push type that tells the server which type a sale was priced with. The device writes it
// right after order.complete (the pattern of loyalty.redeem); the server compares the sale's lines with the
// type's prices and files a review item when they differ.
const MutationTag = "retail.price_types.tag"

// Sync entities this module serves to devices.
const (
	EntityType     = "price_type"          // one per type; archived types arrive as archive
	EntityPrice    = "price_type_price"    // one per (type, variant) price; cleared prices arrive as archive
	EntityCustomer = "price_type_customer" // id = the customer id; type_id null = no type
)

// Codes of a rejected retail.price_types.tag (unprocessable): shown in the device's "Perlu ditinjau" list.
const (
	RejectInvalidPayload = "invalid_payload"
	RejectModuleInactive = "module_inactive"
	RejectUnknownOrder   = "unknown_order" // the sale is not on the server yet (a tag needs its sale)
	RejectUnknownType    = "unknown_type"
)

// ReviewPriceUnverified marks an applied tag whose sale has a line that differs from the price of the type it
// was priced with, or a type on a sale without a customer.
const ReviewPriceUnverified = "price_unverified"

// Status of a stored tag.
const (
	StatusOK         = "ok"
	StatusUnverified = "price_unverified"
	StatusNoCustomer = "no_customer"
)

// Limits.
const (
	MaxNameLen     = 40
	MaxPrice       = 2_000_000_000 // rupiah
	MaxActiveTypes = 20
	MaxImportRows  = 5000
	MaxMatrixPage  = 200
	DefaultPage    = 50
	MaxCustomerIDs = 100
)

// Problems of the admin API (api-conventions.md section 3).
var (
	ErrNotActive       = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrTypeNotFound    = apperr.New(apperr.KindNotFound, "price_type_not_found", "Tipe pelanggan tidak ditemukan")
	ErrVariantNotFound = apperr.New(apperr.KindNotFound, "variant_not_found", "Varian tidak ditemukan")
	ErrCustomerMissing = apperr.New(apperr.KindNotFound, "customer_not_found", "Pelanggan tidak ditemukan")
	ErrNameTaken       = apperr.New(apperr.KindConflict, "price_type_name_taken", "Sudah ada tipe dengan nama itu")
	ErrInvalid         = apperr.New(apperr.KindUnprocessable, "price_types_invalid", "Isian tipe harga tidak valid")
	ErrImportFile      = apperr.New(apperr.KindUnprocessable, "import_file_invalid", "Berkas impor tidak bisa dibaca")
	ErrTooManyRows     = apperr.New(apperr.KindUnprocessable, "import_too_many_rows", "Berkas melebihi 5.000 baris")
)

// Actor is who changes something in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Type is a customer type as the admin sees it.
type Type struct {
	ID            uuid.UUID
	Name          string
	Sort          int32
	CustomerCount int64
	PriceCount    int64
}

// TypeInput creates or changes a type. Archived retires it (never deleted).
type TypeInput struct {
	Name     string
	Sort     int32
	Archived bool
}

// MatrixQuery pages the price matrix.
type MatrixQuery struct {
	Query  string
	Limit  int
	Offset int
}

// TypePrice is the price of a type on one variant.
type TypePrice struct {
	TypeID uuid.UUID
	Price  int64
}

// MatrixItem is one variant with its normal price and the price of every type that has one.
type MatrixItem struct {
	VariantID   uuid.UUID
	ProductName string
	VariantName string
	SKU         string
	Barcode     *string
	BasePrice   int64
	Prices      []TypePrice
}

// Matrix is one page of the price matrix with the active types as columns.
type Matrix struct {
	Types   []Type
	Items   []MatrixItem
	HasMore bool
}

// CustomerType is the type of a customer; TypeID nil = none.
type CustomerType struct {
	CustomerID uuid.UUID
	TypeID     *uuid.UUID
}

// ImportRequest is one uploaded file.
type ImportRequest struct {
	FileName string
	Data     []byte
	DryRun   bool
}

// ImportError is one problem: spreadsheet row number (the header is row 1), the column and a stable code.
type ImportError struct {
	Row     int
	Column  string
	Code    string
	Message string
}

// ImportResult is the report of an import. Committed is true only when something was written.
type ImportResult struct {
	DryRun    bool
	Committed bool
	TotalRows int
	Changed   int
	Unchanged int
	Errors    []ImportError
}

// File is a generated file.
type File struct {
	Data        []byte
	ContentType string
	FileName    string
}

// Service is the admin side of the module. Every method answers ErrNotActive when the module is off.
type Service interface {
	ListTypes(ctx context.Context, businessID uuid.UUID) ([]Type, error)
	CreateType(ctx context.Context, businessID, id uuid.UUID, in TypeInput, by Actor) (Type, error)
	UpdateType(ctx context.Context, businessID, id uuid.UUID, in TypeInput, by Actor) (Type, error)
	Matrix(ctx context.Context, businessID uuid.UUID, q MatrixQuery) (Matrix, error)
	// SetPrice sets the price of a type on a variant; nil clears it.
	SetPrice(ctx context.Context, businessID, typeID, variantID uuid.UUID, price *int64, by Actor) error
	ExportPrices(ctx context.Context, businessID uuid.UUID, format string, by Actor) (File, error)
	ImportPrices(ctx context.Context, businessID uuid.UUID, in ImportRequest, by Actor) (ImportResult, error)
	CustomerTypes(ctx context.Context, businessID uuid.UUID, ids []uuid.UUID) ([]CustomerType, error)
	// SetCustomerType gives a customer a type; nil removes it.
	SetCustomerType(ctx context.Context, businessID, customerID uuid.UUID, typeID *uuid.UUID, by Actor) (CustomerType, error)
	ImportCustomerTypes(ctx context.Context, businessID uuid.UUID, in ImportRequest, by Actor) (ImportResult, error)
}
