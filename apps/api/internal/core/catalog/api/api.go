// Package api is the public surface of the catalog domain (docs/specs/catalog.md): categories,
// products and their variants. HTTP handlers and other domains see only this package.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/money"
)

// Limits. Names and codes are part of the contract with the admin and cashier apps.
const (
	MaxNameLen     = 120
	MaxVariantLen  = 80
	MaxCategoryLen = 80
	MaxSKULen      = 64
	MaxBarcodeLen  = 64
	// MaxPrice stops a typo (one zero too many, or a barcode typed into the price field) from
	// becoming a price. 10 billion rupiah is far above any item a small business sells.
	MaxPrice = money.IDR(10_000_000_000)
	// MaxPage is the largest page ListProducts returns.
	MaxPage = 200

	// Option groups (CORE-09).
	MaxModifierNameLen     = 80
	MaxModifierOptions     = 50 // options in one group, archived ones included
	MaxModifierSelect      = 50 // upper bound of max_select
	MaxGroupsPerProduct    = 20
	MaxImportRows          = 5000 // CORE-10 rule 4
	MaxImportFileNameLen   = 200
	ImportModeAllOrNothing = "all_or_nothing"
	ImportModeValidOnly    = "valid_only"
	ImportExistingSkip     = "skip"
	ImportExistingUpdate   = "update"
	// ImportExistingUpdateAll is the edit round trip (PAR-05): rows are matched by id or SKU and
	// name, category, price, cost, barcode, minimum stock and status are updated.
	ImportExistingUpdateAll = "update_all"
	// MaxBulkIDs is the most products one bulk action may name (PAR-05).
	MaxBulkIDs = 500
)

// Product kinds (products.kind).
const (
	KindItem    = "item"
	KindService = "service"
)

// Change log entities written by this domain. A product carries its variants and modifier links;
// a modifier group carries its options.
const (
	EntityCategory      = "category"
	EntityProduct       = "product"
	EntityModifierGroup = "modifier_group"
	OpUpsert            = "upsert"
	OpArchive           = "archive"
)

// Errors with a code the apps match on (api-conventions.md section 3). Never rename a code.
var (
	ErrSKUTaken          = apperr.New(apperr.KindConflict, "sku_taken", "SKU sudah dipakai")
	ErrIDTaken           = apperr.New(apperr.KindConflict, "id_taken", "ID sudah dipakai")
	ErrLastActiveVariant = apperr.New(apperr.KindUnprocessable, "last_active_variant", "Varian aktif terakhir tidak bisa diarsipkan").
				WithDetail("Arsipkan produknya, atau tambah varian lain dulu.")
	// ErrBundleTracksStock refuses "Lacak stok" on a live bundle product (retail.bundles takes the components instead).
	ErrBundleTracksStock = apperr.New(apperr.KindConflict, "bundle_track_stock", "Produk paket tidak boleh melacak stok").
				WithDetail("Produk ini adalah paket; stok yang berkurang adalah stok isinya. Lepas paketnya dulu bila ingin melacak stok produk ini.")
	// ErrNoActiveVariant refuses to restore a product that no cashier could sell. It shares the code
	// of ErrLastActiveVariant: both say the product would end up active without an active variant.
	ErrNoActiveVariant = apperr.New(apperr.KindUnprocessable, "last_active_variant", "Produk tidak punya varian aktif").
				WithDetail("Pulihkan satu varian dulu, atau tambah varian baru, lalu pulihkan produknya.")
)

// Errors of option groups and imports.
var (
	// ErrModifierMinExceedsOptions: a group would ask for more choices than it has active options,
	// so a product using it could never go into the cart.
	ErrModifierMinExceedsOptions = apperr.New(apperr.KindUnprocessable, "modifier_min_exceeds_options", "Pilihan minimum melebihi jumlah opsi aktif").
					WithDetail("Tambah opsi atau turunkan batas minimum dulu.")
	ErrTooManyModifiers = apperr.New(apperr.KindUnprocessable, "modifier_limit", "Opsi dalam grup terlalu banyak")
	// ErrImportFile: the file is not a readable .xlsx or .csv, or its header lacks a required column.
	ErrImportFile = apperr.New(apperr.KindUnprocessable, "import_file_invalid", "Berkas impor tidak bisa dibaca")
	// ErrImportTooManyRows: more than MaxImportRows data rows (CORE-10 rule 4).
	ErrImportTooManyRows = apperr.New(apperr.KindUnprocessable, "import_too_many_rows", "Berkas melebihi 5.000 baris").
				WithDetail("Pecah berkas menjadi beberapa bagian, masing-masing paling banyak 5.000 baris.")
	// ErrBulkTooMany: a bulk action named more than MaxBulkIDs products.
	ErrBulkTooMany = apperr.New(apperr.KindUnprocessable, "bulk_too_many", "Terlalu banyak produk dipilih").
			WithDetail("Pilih paling banyak 500 produk sekaligus.")
	// ErrImportOutletRequired: the file has opening stock and the business has more than one
	// outlet, so the caller must say which outlet receives it.
	ErrImportOutletRequired = apperr.New(apperr.KindUnprocessable, "import_outlet_required", "Pilih outlet untuk stok awal")
)

// Optional is a field of a PATCH body: Set tells "not sent" from "sent as null".
type Optional[T any] struct {
	Set   bool
	Value T
}

// UnmarshalJSON runs only when the key is present in the body. A null is "clear the value" for
// pointer types (category, cost, barcode); for any other type it is treated as not sent, so a
// stray `"archived": null` can never restore or archive anything.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		var zero T
		if reflect.TypeOf(&zero).Elem().Kind() != reflect.Pointer {
			return nil
		}
		o.Set, o.Value = true, zero
		return nil
	}
	o.Set = true
	return json.Unmarshal(b, &o.Value)
}

// Some returns an Optional that is set.
func Some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: v} }

// Category groups products for the cashier's tabs.
type Category struct {
	ID       uuid.UUID
	Name     string
	Sort     int32
	Archived bool
}

// Variant is one sellable version of a product. A product without real variants has one default
// variant with an empty name that the cashier does not show.
type Variant struct {
	ID        uuid.UUID
	Name      string
	IsDefault bool
	SKU       string
	Barcode   *string
	Price     money.IDR
	Cost      *money.IDR
	Archived  bool
}

// Product with its variants.
type Product struct {
	ID         uuid.UUID
	Name       string
	CategoryID *uuid.UUID
	Kind       string
	TrackStock bool
	TaxExempt  bool
	// FeeFlag: the product is subject to the extra fees that apply to flagged products only (PAR-16).
	FeeFlag bool
	// ImageFileID is the photo of the product (a file of kind product_image, PAR-01); nil when it has none.
	ImageFileID      *uuid.UUID
	Variants         []Variant
	ModifierGroupIDs []uuid.UUID
	Archived         bool
	UpdatedAt        time.Time
}

// ETag is the version of the product for If-Match. It moves on every change of the product or any
// of its variants.
func (p Product) ETag() string { return `"` + strconv.FormatInt(p.UpdatedAt.UnixMicro(), 36) + `"` }

// CreateCategory is the body of a new category.
type CreateCategory struct {
	ID   uuid.UUID
	Name string
	Sort int32
}

// UpdateCategory changes the fields that are set.
type UpdateCategory struct {
	Name     Optional[string]
	Sort     Optional[int32]
	Archived Optional[bool]
}

// CreateProduct needs only a name and a price (CORE-08 rule 1). The product gets one default
// variant holding the price, cost, SKU and barcode.
type CreateProduct struct {
	ID         uuid.UUID
	Name       string
	Price      money.IDR
	CategoryID *uuid.UUID
	Cost       *money.IDR
	SKU        string // empty: generated
	Barcode    string
	Kind       string // empty: item
	TrackStock *bool  // nil: true
	TaxExempt  bool
	FeeFlag    bool
}

// UpdateProduct changes the fields that are set. CategoryID set with a nil value clears it.
type UpdateProduct struct {
	Name       Optional[string]
	CategoryID Optional[*uuid.UUID]
	Kind       Optional[string]
	TrackStock Optional[bool]
	TaxExempt  Optional[bool]
	FeeFlag    Optional[bool]
	Archived   Optional[bool]
	// ImageFileID set with a nil value removes the photo.
	ImageFileID Optional[*uuid.UUID]
}

// CreateVariant adds a variant to a product.
type CreateVariant struct {
	ID      uuid.UUID
	Name    string
	Price   money.IDR
	Cost    *money.IDR
	SKU     string // empty: generated
	Barcode string
}

// UpdateVariant changes the fields that are set. Cost and Barcode set with nil clear them.
type UpdateVariant struct {
	Name     Optional[string]
	Price    Optional[money.IDR]
	Cost     Optional[*money.IDR]
	SKU      Optional[string]
	Barcode  Optional[*string]
	Archived Optional[bool]
}

// ListFilter selects a page of products ordered by name.
type ListFilter struct {
	Query           string
	CategoryID      *uuid.UUID
	SKU             string // exact; archived products are searched too
	IncludeArchived bool
	Limit           int
	Cursor          string
}

// ProductPage is one page; NextCursor is empty on the last one.
type ProductPage struct {
	Items      []Product
	NextCursor string
}

// ModifierOption is one choice of a group (Large, Less sugar, Boba). PriceDelta is added to the
// variant price for each unit sold; it may be zero.
type ModifierOption struct {
	ID         uuid.UUID
	Name       string
	PriceDelta money.IDR
	Sort       int32
	Archived   bool
}

// ModifierGroup is a set of options with selection bounds. MinSelect 0 is optional, 1 or more is
// required (CORE-09 rule 1). Options are ordered by sort, archived ones included.
type ModifierGroup struct {
	ID        uuid.UUID
	Name      string
	MinSelect int
	MaxSelect int
	Sort      int32
	Archived  bool
	Options   []ModifierOption
	UpdatedAt time.Time
}

// CreateModifierOption is an option sent with a new group or added to one.
type CreateModifierOption struct {
	ID         uuid.UUID
	Name       string
	PriceDelta money.IDR
}

// CreateModifierGroup is a new group with its options (ids chosen by the client).
type CreateModifierGroup struct {
	ID        uuid.UUID
	Name      string
	MinSelect int
	MaxSelect int // 0: 1
	Sort      int32
	Options   []CreateModifierOption
}

// UpdateModifierGroup changes the fields that are set.
type UpdateModifierGroup struct {
	Name      Optional[string]
	MinSelect Optional[int]
	MaxSelect Optional[int]
	Sort      Optional[int32]
	Archived  Optional[bool]
}

// UpdateModifierOption changes the fields that are set.
type UpdateModifierOption struct {
	Name       Optional[string]
	PriceDelta Optional[money.IDR]
	Sort       Optional[int32]
	Archived   Optional[bool]
}

// ImportRequest is one uploaded product file (CORE-10).
type ImportRequest struct {
	FileName   string
	Data       []byte
	Mode       string     // ImportModeAllOrNothing (default) or ImportModeValidOnly
	DryRun     bool       // validate and report, write nothing
	OnExisting string     // ImportExistingSkip (default) or ImportExistingUpdate: rows whose SKU exists
	OutletID   *uuid.UUID // receives opening stock; nil: the only active outlet
}

// Import row actions.
const (
	ImportCreate = "create" // new product or new variant of a product in the file or catalog
	ImportUpdate = "update" // SKU exists; price, cost and barcode were updated
	ImportSkip   = "skip"   // SKU exists and on_existing is skip
	ImportError  = "error"
)

// ImportRowError is one problem: spreadsheet row number (the header is row 1), column header as
// in the template, a stable code and a message for people.
type ImportRowError struct {
	Row     int
	Column  string
	Code    string
	Message string
}

// ImportRow is what happened (or would happen, in a dry run) to one data row.
type ImportRow struct {
	Row       int
	Action    string
	Name      string
	SKU       string
	ProductID *uuid.UUID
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

// Bulk actions on products (PAR-05).
const (
	BulkArchive     = "archive"
	BulkRestore     = "restore"
	BulkSetCategory = "set_category"
	BulkPriceAdjust = "price_adjust"
	BulkSetMinStock = "set_min_stock"
	// Price adjust modes: Value is a whole percent (10 or -5) or a signed amount in rupiah.
	BulkPercent = "percent"
	BulkAmount  = "amount"
	// Results per product.
	BulkChanged   = "changed"
	BulkUnchanged = "unchanged"
	BulkFailed    = "error"
)

// BulkPayload carries what an action needs: CategoryID (Set with nil clears the category) for
// set_category, Mode and Value for price_adjust, MinStock (Set with nil switches the warning off)
// for set_min_stock.
type BulkPayload struct {
	CategoryID Optional[*uuid.UUID]
	Mode       string
	Value      int64
	MinStock   Optional[*string]
}

// BulkRequest is one bulk action over at most MaxBulkIDs products.
type BulkRequest struct {
	IDs     []uuid.UUID
	Action  string
	Payload BulkPayload
}

// BulkItem is what happened to one product.
type BulkItem struct {
	ID      uuid.UUID
	Status  string // BulkChanged, BulkUnchanged or BulkFailed
	Code    string
	Message string
}

// BulkResult reports every requested product, in the order asked, without duplicates.
type BulkResult struct {
	Action    string
	Requested int
	Changed   int
	Unchanged int
	Failed    int
	Items     []BulkItem
}

// ExportRequest asks for the whole catalog as a file: Format "xlsx" (default) or "csv".
type ExportRequest struct {
	Format          string
	IncludeArchived bool
}

// OutletPrice is the price of a variant at one outlet when it differs from the variant's own price.
type OutletPrice struct {
	VariantID  uuid.UUID
	OutletID   uuid.UUID
	OutletName string
	Price      money.IDR
	UpdatedAt  time.Time
}

// Service is the catalog as the HTTP layer uses it. The business is the one in the context
// (tenant.WithBusiness, set by authentication), never an argument a caller can choose.
//
// Changing the catalog is allowed online only (CORE-08 rule 7): every write also records an entry
// in change_log so devices receive it on their next pull.
type Service interface {
	ListCategories(ctx context.Context, includeArchived bool) ([]Category, error)
	CreateCategory(ctx context.Context, in CreateCategory) (Category, error)
	UpdateCategory(ctx context.Context, id uuid.UUID, in UpdateCategory) (Category, error)

	ListProducts(ctx context.Context, f ListFilter) (ProductPage, error)
	GetProduct(ctx context.Context, id uuid.UUID) (Product, error)
	CreateProduct(ctx context.Context, in CreateProduct) (Product, error)
	// UpdateProduct: ifMatch is the ETag from the last read, or empty to skip the check.
	UpdateProduct(ctx context.Context, id uuid.UUID, ifMatch string, in UpdateProduct) (Product, error)
	AddVariant(ctx context.Context, productID uuid.UUID, in CreateVariant) (Product, error)
	UpdateVariant(ctx context.Context, productID, variantID uuid.UUID, ifMatch string, in UpdateVariant) (Product, error)
	// SetProductModifierGroups replaces the groups of a product, in the given order.
	SetProductModifierGroups(ctx context.Context, productID uuid.UUID, ifMatch string, groupIDs []uuid.UUID) (Product, error)

	ListModifierGroups(ctx context.Context, includeArchived bool) ([]ModifierGroup, error)
	GetModifierGroup(ctx context.Context, id uuid.UUID) (ModifierGroup, error)
	CreateModifierGroup(ctx context.Context, in CreateModifierGroup) (ModifierGroup, error)
	UpdateModifierGroup(ctx context.Context, id uuid.UUID, in UpdateModifierGroup) (ModifierGroup, error)
	AddModifierOption(ctx context.Context, groupID uuid.UUID, in CreateModifierOption) (ModifierGroup, error)
	UpdateModifierOption(ctx context.Context, groupID, optionID uuid.UUID, in UpdateModifierOption) (ModifierGroup, error)

	// Price per outlet (PKG-01, docs/specs/catalog.md "Harga per outlet"). The outlet must be in the
	// caller's scope. Devices of that outlet pull the new price; other outlets are not touched.
	ListOutletPrices(ctx context.Context, productID uuid.UUID) ([]OutletPrice, error)
	SetOutletPrice(ctx context.Context, productID, variantID, outletID uuid.UUID, price money.IDR) (OutletPrice, error)
	// ClearOutletPrice removes the override: the outlet sells at the variant's own price again.
	ClearOutletPrice(ctx context.Context, productID, variantID, outletID uuid.UUID) error

	// ImportProducts reads an .xlsx or .csv file and creates or updates products (CORE-10).
	ImportProducts(ctx context.Context, in ImportRequest) (ImportResult, error)
	// ExportProducts writes one row per variant in the import columns plus id and status, so the
	// file can be edited and imported back (PAR-05).
	ExportProducts(ctx context.Context, in ExportRequest) (data []byte, contentType, fileName string, err error)
	// BulkProducts applies one action to many products in one transaction (PAR-05).
	BulkProducts(ctx context.Context, in BulkRequest) (BulkResult, error)
	// ImportTemplate returns the empty template with an example row: format "xlsx" or "csv".
	ImportTemplate(format string) (data []byte, contentType, fileName string, err error)
}
