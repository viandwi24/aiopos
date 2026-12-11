package api

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Provider codes of Piti (CORE-38, ADR-0023). They are the provider_code of payment_provider_accounts and
// payment_routes.
const (
	ProviderPiti    = "piti"     // the platform account: the business is a sub-merchant, the server holds the key
	ProviderPitiOwn = "piti_own" // the business's own Piti keys, stored encrypted (module ModulePitiOwn)
)

// ModulePitiOwn is the key of the module "Piti milik sendiri" in business_modules; off by default.
const ModulePitiOwn = "payments.piti_own"

// Account states (payment_provider_accounts.status).
const (
	AccountPending   = "pending"
	AccountActive    = "active"
	AccountSuspended = "suspended"
)

// Audit actions of the Piti account admin (docs/architecture/auth-and-roles.md section 8).
const (
	AuditPitiMerchantCreated  = "payment.piti_merchant_created"
	AuditPitiMerchantUpdated  = "payment.piti_merchant_updated"
	AuditPitiKeysSaved        = "payment.piti_keys_saved"
	AuditPitiKeysRemoved      = "payment.piti_keys_removed"
	AuditPitiMerchantSubmit   = "payment.piti_merchant_submitted"
	AuditPitiPayoutChanged    = "payment.piti_payout_account_changed"
	AuditPitiMerchantStatus   = "payment.piti_merchant_status_changed"
	AuditPitiAgreementRequest = "payment.piti_agreement_requested"
)

// Problem codes (docs/architecture/api-conventions.md section 3). Never rename one.
var (
	// ErrPitiOff: this server has no Piti platform key, or no master key for own keys.
	ErrPitiOff = apperr.New(apperr.KindUnavailable, "piti_not_available", "Pembayaran Piti belum dinyalakan di server ini")
	// ErrAccountNotReady: the business has no active account at the provider, so a QRIS charge cannot go there.
	ErrAccountNotReady = apperr.New(apperr.KindUnprocessable, "payment_account_not_ready", "Akun pembayaran belum aktif")
	// ErrPitiRejected: Piti refused a call (the text is Piti's, shown to the owner).
	ErrPitiRejected = apperr.New(apperr.KindUnprocessable, "piti_rejected", "Piti menolak permintaan")
	// ErrPitiUnreachable: Piti did not answer; nothing changed on our side.
	ErrPitiUnreachable = apperr.New(apperr.KindUnavailable, "piti_unreachable", "Piti tidak menjawab. Coba lagi sebentar lagi")
	// ErrPitiModuleOff: the module piti_own is not switched on for the business.
	ErrPitiModuleOff = apperr.New(apperr.KindConflict, "module_not_active", "Modul Piti milik sendiri belum dinyalakan")
	// ErrPitiMerchantExists / missing: the sub-merchant is created once.
	ErrPitiNoMerchant = apperr.New(apperr.KindNotFound, "piti_merchant_not_found", "Usaha ini belum didaftarkan ke Piti")
	ErrPitiBadKeys    = apperr.New(apperr.KindUnprocessable, "piti_keys_invalid", "Kunci Piti tidak valid")
	ErrPitiQuota      = apperr.New(apperr.KindUnprocessable, "piti_registration_limit", "Batas pendaftaran Piti tercapai")
	ErrPitiUnverified = apperr.New(apperr.KindForbidden, "piti_contact_unverified", "Kontak akun belum terverifikasi")
	ErrPitiBadInput   = apperr.New(apperr.KindUnprocessable, "piti_input_invalid", "Data tidak valid")
)

// Merchant is the Piti sub-merchant of a business (the platform account), from our row; Refresh and the
// verification calls read Piti.
type Merchant struct {
	Configured         bool // the server has a platform key (otherwise nothing below is set)
	Registered         bool // a sub-merchant exists for this business
	AccountID          uuid.UUID
	AccountStatus      string // pending | active | suspended: active lets QRIS route to piti
	MerchantRef        string
	Kind               string // cabang | mandiri
	MerchantStatus     string // sandbox | live | suspended
	VerificationStatus string // draft | submitted | approved | rejected
	AgreementStatus    string // parent_to_sign | to_sign | signed | ""
	NMID               string
	Mode               string // test | live
	LastSyncedAt       *time.Time
}

// NewMerchant registers the business at Piti. Kind defaults to "mandiri" (ADR-0023 decision); the owner signs the agreement.
type NewMerchant struct {
	Kind        string
	Name        string
	DisplayName string
	OwnerName   string
	OwnerEmail  string
}

// Verification is Piti's verification state of the sub-merchant.
type Verification struct {
	Status       string
	BusinessType string
	Missing      []string
	Steps        []VerificationStep
	Documents    []VerificationDocument
	Payout       *PayoutAccount
	SubmittedAt  *time.Time
	ReviewedAt   *time.Time
	ReviewNote   string
	ReviewItems  []ReviewItem
}

// VerificationStep is one step of the verification form.
type VerificationStep struct {
	Key      string
	Title    string
	Complete bool
	Missing  []string
	FixNote  string
}

// VerificationDocument is an uploaded KYC document (never its content).
type VerificationDocument struct {
	ID, Kind, Filename, ContentType string
	Size                            int64
	CreatedAt                       time.Time
}

// PayoutAccount is the bank account of the payout; the number is masked by Piti.
type PayoutAccount struct {
	Bank, BankName, AccountNumber, HolderName, Status, Note string
}

// ReviewItem is a note of Piti's review.
type ReviewItem struct{ Step, Note string }

// Document is one KYC file to forward to Piti.
type Document struct {
	Kind        string
	Filename    string
	ContentType string
	Data        []byte
}

// MerchantAgreement is the PKS (agreement) state after asking for the signing link.
type MerchantAgreement struct {
	Status        string
	Number        string
	LinkSentAt    *time.Time
	LinkExpiresAt *time.Time
}

// OwnAccount is the own-keys account of a business: only the last 4 characters of the API key ever leave the server.
type OwnAccount struct {
	Enabled       bool // the server can store own keys (a master key is configured)
	AccountID     uuid.UUID
	Exists        bool
	Status        string
	KeyConfigured bool
	APIKeyLast4   string
	Mode          string // test | live, from the key's prefix
	SecretSet     bool   // a webhook secret is stored
	WebhookPath   string // /v1/webhooks/payments/piti/{account_id}: the server prefixes its public address
	Connection    *Connection
}

// Connection is the result of a connection test against Piti.
type Connection struct {
	OK             bool
	Message        string
	WebhookURLSet  bool // Piti has a webhook URL for the key
	WebhookMatches bool // ... and it is the address of this account
	SecretVerified bool // Piti's signed test delivery to that address verified with the stored secret
	TestedAt       time.Time
}

// OwnKeys are the plaintext keys the owner types; they are sealed before storage and never returned.
type OwnKeys struct {
	APIKey        string
	WebhookSecret string
}

// PitiAccounts is the admin of the Piti accounts of a business. Merchant* calls need the platform key; Own* need
// the module ModulePitiOwn and the master key. Piti calls happen outside any transaction.
type PitiAccounts interface {
	Merchant(ctx context.Context, businessID uuid.UUID) (Merchant, error)
	CreateMerchant(ctx context.Context, businessID uuid.UUID, in NewMerchant, by Actor) (Merchant, bool, error)
	RefreshMerchant(ctx context.Context, businessID uuid.UUID) (Merchant, error)
	MerchantVerification(ctx context.Context, businessID uuid.UUID) (Verification, error)
	UpdateVerification(ctx context.Context, businessID uuid.UUID, fields map[string]any, by Actor) (Verification, error)
	UploadDocument(ctx context.Context, businessID uuid.UUID, doc Document, by Actor) (Verification, error)
	SetPayoutAccount(ctx context.Context, businessID uuid.UUID, bank, number, holder string, by Actor) (Verification, error)
	SubmitVerification(ctx context.Context, businessID uuid.UUID, by Actor) (Verification, error)
	RequestAgreement(ctx context.Context, businessID uuid.UUID, name, email string, by Actor) (MerchantAgreement, error)

	Own(ctx context.Context, businessID uuid.UUID) (OwnAccount, error)
	EnsureOwn(ctx context.Context, businessID uuid.UUID) (OwnAccount, error)
	SaveOwnKeys(ctx context.Context, businessID uuid.UUID, keys OwnKeys, by Actor) (OwnAccount, error)
	TestOwn(ctx context.Context, businessID uuid.UUID) (OwnAccount, error)
	RemoveOwnKeys(ctx context.Context, businessID uuid.UUID, by Actor) (OwnAccount, error)
}

// AccountWebhooks takes the notification of one own-keys account (POST /v1/webhooks/payments/piti/{account_id}).
type AccountWebhooks interface {
	HandleAccountWebhook(ctx context.Context, providerCode string, accountID uuid.UUID, h http.Header, body []byte) error
}

// ProviderRefund is one ask to a provider to give money back for a refund the cashier recorded (CORE-38).
type ProviderRefund struct {
	ID                uuid.UUID
	RefundID          uuid.UUID
	OrderID           uuid.UUID // the order the refund was recorded on
	OrderNumber       string    // its receipt number
	IntentID          uuid.UUID
	ProviderCode      string
	Amount            int64
	Attempt           int    // 1, or more after a definite failure (each attempt has its own key)
	Status            string // queued, pending, succeeded, failed, needs_attention, retried
	ProviderRefundRef string
	Attempts          int
	LastError         string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ProviderRefundList is the owner's list plus how many of the business's refunds need the owner (a badge).
type ProviderRefundList struct {
	Data           []ProviderRefund
	NeedsAttention int
}

// ProviderRefunds lists them for the owner and lets the owner ask again.
type ProviderRefunds interface {
	ProviderRefunds(ctx context.Context, businessID uuid.UUID, status string) (ProviderRefundList, error)
	RetryProviderRefund(ctx context.Context, businessID, id uuid.UUID, by Actor) (ProviderRefund, error)
}

var (
	ErrProviderRefundNotFound = apperr.New(apperr.KindNotFound, "provider_refund_not_found", "Refund ke penyedia tidak ditemukan")
	ErrProviderRefundState    = apperr.New(apperr.KindConflict, "provider_refund_not_retryable", "Hanya refund yang butuh perhatian yang bisa diminta ulang")
)
