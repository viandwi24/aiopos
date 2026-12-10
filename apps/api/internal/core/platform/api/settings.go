package api

import (
	"context"

	"github.com/google/uuid"
)

// TaxRate is one extra named tax (PAR-16). Compound: computed on the taxable base plus every tax before it.
type TaxRate struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	RateBP   int32     `json:"rate_bp"`
	Compound bool      `json:"compound"`
}

// ExtraFee is one extra named fee (PAR-16). Kind "percent": Value is basis points of the order base; "amount":
// whole rupiah per order. OrderTypes empty: every order.
type ExtraFee struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Value      int64     `json:"value"`
	Taxable    bool      `json:"taxable"`
	OrderTypes []string  `json:"order_types"`
	// AppliesTo: "" or "all" for every line, "product_flag" for the lines of products that carry the fee flag.
	AppliesTo string `json:"applies_to,omitempty"`
}

// Values of ExtraFee.AppliesTo.
const (
	FeeAppliesAll         = "all"
	FeeAppliesProductFlag = "product_flag"
)

// MaxExtraTaxes and MaxExtraFees bound the lists (a receipt has to stay readable).
const (
	MaxExtraTaxes = 5
	MaxExtraFees  = 10
)

// BusinessSettings is the settings row of a business as the admin sees it. Unlike what a tablet
// downloads (DeviceSettings in core/platform), it has the server-side fields too:
// CashVarianceNoteThreshold is judged at the blind close on the server and never reaches a device.
type BusinessSettings struct {
	TaxRateBP int32
	// TaxName is the name of the default tax (the one TaxRateBP sets); ExtraTaxes and Fees are PAR-16: further
	// named taxes and extra fees. Both lists are empty until the owner adds one; no rate is ever pre-filled.
	TaxName                   string
	ExtraTaxes                []TaxRate
	Fees                      []ExtraFee
	TaxInclusive              bool
	TaxIncludesService        bool
	ServiceChargeBP           int32
	ServiceOrderTypes         []string
	RoundingMode              string
	RoundingUnit              int32
	OrderTypesEnabled         bool
	RequireShift              bool
	BlindClose                bool
	CashVarianceNoteThreshold int64
	AutoLockMinutes           int32
	ReceiptShowLogo           bool
	ReceiptShowAddress        bool
	ReceiptShowCashier        bool
	ReceiptShowQR             bool
	ReceiptFooter             string
	ReceiptAutoPrint          bool
	// Advanced receipt options (PAR-19), all off or empty by default.
	ReceiptShowTotalQty        bool
	ReceiptHideTaxPercent      bool
	ReceiptShowCustomerAddress bool
	ReceiptShowDebtSignature   bool
	ReceiptShowPoints          bool
	ReceiptShowSequence        bool
	ReceiptNumberPrefix        string
	// Preset is read only here (fnb, retail, service, other): it changes through PUT
	// /v1/settings/preset in core/tenancy, and Update leaves it alone.
	Preset string
	// LogoFileID is the logo of the business (a file of kind logo); read only here, it changes through
	// Files.SetLogo. Nil when there is none.
	LogoFileID *uuid.UUID
}

// SettingsPatch changes only the fields that are set.
type SettingsPatch struct {
	TaxRateBP                  *int32
	TaxName                    *string
	ExtraTaxes                 *[]TaxRate
	Fees                       *[]ExtraFee
	TaxInclusive               *bool
	TaxIncludesService         *bool
	ServiceChargeBP            *int32
	ServiceOrderTypes          *[]string
	RoundingMode               *string
	RoundingUnit               *int32
	OrderTypesEnabled          *bool
	RequireShift               *bool
	BlindClose                 *bool
	CashVarianceNoteThreshold  *int64
	AutoLockMinutes            *int32
	ReceiptShowLogo            *bool
	ReceiptShowAddress         *bool
	ReceiptShowCashier         *bool
	ReceiptShowQR              *bool
	ReceiptFooter              *string
	ReceiptAutoPrint           *bool
	ReceiptShowTotalQty        *bool
	ReceiptHideTaxPercent      *bool
	ReceiptShowCustomerAddress *bool
	ReceiptShowDebtSignature   *bool
	ReceiptShowPoints          *bool
	ReceiptShowSequence        *bool
	ReceiptNumberPrefix        *string
}

// MaxReceiptFooterLen is the longest receipt footer an admin can save, in characters.
const MaxReceiptFooterLen = 200

// MaxReceiptPrefixLen is the longest receipt number prefix; letters, digits and dashes only.
const MaxReceiptPrefixLen = 10

// Settings reads and changes the business settings (issue #152, docs/specs/platform.md).
type Settings interface {
	// Get returns the settings of the business.
	Get(ctx context.Context, businessID uuid.UUID) (BusinessSettings, error)
	// Update applies the patch and returns the settings after it. The change and the change_log
	// row that tells tablets to pull "settings" are written in one transaction. A patch that
	// changes nothing, or that fails validation, writes neither.
	Update(ctx context.Context, businessID uuid.UUID, patch SettingsPatch, by Actor) (BusinessSettings, error)
}
