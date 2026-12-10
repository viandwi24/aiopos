// Package api is the public surface of billing: plan limits, trials, subscriptions and invoices
// (docs/specs/billing.md). Other domains and HTTP handlers see only this package.
package api

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
)

// Plan keys (billing_plans.key, businesses.plan).
const (
	PlanFree = "free"
	PlanGrow = "grow"
)

// Plan states shown to the owner.
const (
	StateFree      = "free"      // free plan, never tried Tumbuh
	StateTrial     = "trial"     // Tumbuh trial running
	StatePaid      = "paid"      // Tumbuh paid up to PaidUntil
	StateLapsed    = "lapsed"    // trial or payment ended: back on the free plan
	StateUnmetered = "unmetered" // Tumbuh without a subscription row (pilot and demo businesses)
)

// Invoice kinds and statuses.
const (
	KindPlan   = "plan"
	KindModule = "module"

	InvoiceIssued = "issued"
	InvoicePaid   = "paid"
	InvoiceVoid   = "void"
)

// DefaultModuleTrialDays is the trial of a module when billing_module_prices says nothing
// (docs/product/pricing-and-packaging.md section 2).
const DefaultModuleTrialDays = 14

// NoticeDays is how many days before a trial ends the owner is told.
const NoticeDays = 3

// UpgradePath is where the owner raises the plan in the admin.
const UpgradePath = "/admin/langganan"

// Resource is something a plan limits the number of.
type Resource string

const (
	ResourceOutlet Resource = "outlet" // active outlets
	ResourceUser   Resource = "user"   // active members, owner included
	ResourceDevice Resource = "device" // active cashier devices of one outlet
)

// Problem codes (docs/architecture/api-conventions.md section 3).
var (
	// ErrOutletLimit keeps the code the tenancy domain always used.
	ErrOutletLimit = apperr.New(apperr.KindConflict, "plan_outlet_limit", "Batas outlet paket tercapai")
	ErrUserLimit   = apperr.New(apperr.KindConflict, "plan_user_limit", "Batas pengguna paket tercapai")
	ErrDeviceLimit = apperr.New(apperr.KindConflict, "plan_device_limit", "Batas perangkat kasir paket tercapai")
	ErrReportRange = apperr.New(apperr.KindUnprocessable, "plan_report_range", "Riwayat laporan di luar batas paket")

	ErrPriceNotSet = apperr.New(apperr.KindConflict, "price_not_set", "Harga belum ditetapkan").
			WithDetail("Harga paket ini belum ditetapkan, jadi belum ada tagihan yang bisa dibuat. Masa coba tetap bisa dipakai.")
	ErrTrialUsed = apperr.New(apperr.KindConflict, "trial_already_used", "Masa coba sudah dipakai").
			WithDetail("Usaha ini sudah memakai masa coba untuk ini. Masa coba hanya sekali.")
	ErrTrialUnavailable = apperr.New(apperr.KindConflict, "trial_unavailable", "Masa coba tidak tersedia")
	ErrPlanActive       = apperr.New(apperr.KindConflict, "plan_already_active", "Paket Tumbuh sudah berjalan").
				WithDetail("Paket Tumbuh sedang berjalan untuk usaha ini.")
	ErrInvoiceNotFound = apperr.New(apperr.KindNotFound, "invoice_not_found", "Faktur tidak ditemukan")
	ErrInvoiceNotOpen  = apperr.New(apperr.KindConflict, "invoice_not_open", "Faktur sudah tidak terbuka").
				WithDetail("Faktur ini sudah dibayar atau dibatalkan.")
	ErrModulePaymentRequired = apperr.New(apperr.KindConflict, "module_payment_required", "Modul perlu dibayar").
					WithDetail("Masa coba modul sudah habis. Buat tagihan di menu Langganan untuk mengaktifkannya lagi.")
	ErrModulePriceNotSet = apperr.New(apperr.KindConflict, "module_price_not_set", "Harga modul belum ditetapkan").
				WithDetail("Masa coba modul sudah habis dan harga modul belum ditetapkan, jadi belum bisa diaktifkan lagi. Data modul tetap aman.")
	ErrInvalidSignature = apperr.New(apperr.KindUnauthenticated, "invalid_signature", "Tanda tangan tidak valid")
	ErrAmountMismatch   = apperr.New(apperr.KindUnprocessable, "amount_mismatch", "Jumlah tidak sama dengan faktur")
	ErrSimulatorOff     = apperr.New(apperr.KindNotFound, "simulator_disabled", "Simulator tidak aktif")
	ErrProviderUnknown  = apperr.New(apperr.KindNotFound, "provider_unknown", "Penyedia tidak dikenal")
)

// Limits is what the other domains call before they add something a plan limits. Every method runs
// inside the caller's transaction (tx), so the check and the insert see the same state; the caller has
// locked the business or outlet when two requests must not both take the last slot. A limit only
// refuses adding more, never touches what exists.
type Limits interface {
	// Check refuses with the Err*Limit of res when adding one more would pass the limit of the plan
	// the business has now. outletID matters only for ResourceDevice.
	Check(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, res Resource, outletID uuid.UUID) error
	// CheckReportFrom refuses (ErrReportRange) when a report starting at from (UTC) reaches further back
	// than the plan shows. Exports are never checked.
	CheckReportFrom(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, from time.Time) error
}

// Limit values; nil means unlimited.
type PlanLimits struct {
	MaxOutlets          *int
	MaxUsers            *int
	MaxDevicesPerOutlet *int
	ReportMonths        *int
}

// Usage is what the business has now.
type Usage struct {
	Outlets             int
	Users               int
	MaxDevicesPerOutlet int // the most cashier devices any outlet has
}

// PlanView is the plan of a business.
type PlanView struct {
	Key           string // effective plan: free or grow
	Name          string
	State         string
	TrialEndsAt   *time.Time
	TrialDaysLeft int
	PaidUntil     *time.Time
	OutletsBilled int
	// PricePerOutlet of Tumbuh; nil when not set (Q8). Never a made-up number.
	PricePerOutlet *int64
	TrialDays      int  // length of the Tumbuh trial
	CanTrial       bool // no trial used yet and Tumbuh is not running
	CanCheckout    bool // Tumbuh is not unmetered: an invoice makes sense
}

// ModuleView is one module in the billing screen.
type ModuleView struct {
	Key           string
	Name          string
	Status        string // trial, active, disabled (a passed trial or period is disabled)
	TrialEndsAt   *time.Time
	TrialDaysLeft int
	PaidUntil     *time.Time
	Price         *int64 // nil: harga belum ditetapkan
	TrialDays     int
	// Action is what the owner may do now: "trial", "checkout" or "none".
	Action string
}

// Notice tells the owner a trial ends soon.
type Notice struct {
	Kind     string // plan_trial_ending or module_trial_ending
	Subject  string // plan key or module key
	Name     string
	EndsAt   time.Time
	DaysLeft int
}

// Invoice is one bill.
type Invoice struct {
	ID          uuid.UUID
	Number      string
	Kind        string
	Subject     string
	SubjectName string
	Outlets     *int
	UnitPrice   int64
	Amount      int64
	Status      string
	Provider    string
	ProviderRef string
	IssuedAt    time.Time
	PaidAt      *time.Time
	VoidedAt    *time.Time
}

// Overview is the whole Langganan screen.
type Overview struct {
	Plan      PlanView
	Limits    PlanLimits
	Usage     Usage
	Modules   []ModuleView
	Notices   []Notice
	Invoices  []Invoice
	Provider  string
	Simulator bool
	// Enforced is BILLING_ENFORCE: when false, trials and plan limits only inform (docs/specs/billing.md).
	Enforced  bool
	Unmatched []UnmatchedPayment
	// Bundles are the multi-month offers whose discount the platform admin has set (PAR-23). Empty until Q8 is
	// answered, and the screen then shows nothing about bundles.
	Bundles []Bundle
}

// Bundle is a plan paid for Months months at once with DiscountBP basis points off the monthly total (1% = 100).
// Quote is nil while Tumbuh has no price (Q8): there is nothing to multiply.
type Bundle struct {
	Months     int
	DiscountBP int
	Quote      *BundleQuote
}

// BundleQuote is what a bundle would cost the business now (its active outlets), in whole rupiah.
type BundleQuote struct {
	Outlets  int
	List     int64 // monthly price x outlets x months
	Discount int64 // List x DiscountBP / 10000, rounded half up
	Total    int64 // List - Discount
	PerMonth int64 // Total / Months, rounded half up
}

// Reasons a signed paid notice could not be applied to its invoice.
const (
	UnmatchedVoid     = "invoice_void"
	UnmatchedPaid     = "invoice_paid"
	UnmatchedMismatch = "amount_mismatch"
)

// UnmatchedPayment is a signed paid notice kept apart because it could not be applied; the owner sees it and
// settles it with the provider. Rupiah.
type UnmatchedPayment struct {
	ID            uuid.UUID
	InvoiceID     uuid.UUID
	InvoiceNumber string
	EventID       string
	Amount        int64
	InvoiceAmount int64
	Reason        string
	PaidAt        time.Time
	ReceivedAt    time.Time
}

// Service is the billing domain.
type Service interface {
	Overview(ctx context.Context, businessID uuid.UUID) (Overview, error)
	StartPlanTrial(ctx context.Context, businessID uuid.UUID, by platform.Actor) (Overview, error)
	// CheckoutPlan and CheckoutModule return the open invoice, a new one when none is open; created says which.
	CheckoutPlan(ctx context.Context, businessID uuid.UUID, by platform.Actor) (inv Invoice, created bool, err error)
	CheckoutModule(ctx context.Context, businessID uuid.UUID, key string, by platform.Actor) (inv Invoice, created bool, err error)
	ListInvoices(ctx context.Context, businessID uuid.UUID) ([]Invoice, error)
	GetInvoice(ctx context.Context, businessID, id uuid.UUID) (Invoice, error)
	VoidInvoice(ctx context.Context, businessID, id uuid.UUID, by platform.Actor) (Invoice, error)
	// SimulatePay pays an open invoice through the same signed-webhook path a provider uses. It exists
	// only with the mock provider (ErrSimulatorOff otherwise).
	SimulatePay(ctx context.Context, businessID, id uuid.UUID) (Invoice, error)
	// HandleWebhook verifies and applies a provider notification. Repeats change nothing.
	HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error
}
