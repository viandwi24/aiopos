// Package api is the public surface of the module crm.broadcast (MOD-10 Broadcast WhatsApp): what the HTTP
// layer and the main wiring may call. Everything else of the module stays internal (module-system.md section 5).
// Spec: docs/specs/modules/crm-broadcast.md.
package api

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "crm.broadcast"

// Permissions of the module (auth-and-roles.md section 4). The names are a contract.
const (
	PermManage  = "broadcast.manage"
	PermConsent = "broadcast.consent"
)

// Consent status and sources.
const (
	StatusNone     = "none" // never asked: may not be messaged
	StatusOptedIn  = "opted_in"
	StatusOptedOut = "opted_out"

	SourceStaff       = "staff"
	SourceLink        = "link"
	SourceStopReply   = "stop_reply"
	SourceUnsubscribe = "unsubscribe_link"
	SourceOwner       = "owner"
)

// Campaign modes and statuses.
const (
	ModeManual = "manual"
	ModeMock   = "mock"

	CampaignDraft     = "draft"
	CampaignScheduled = "scheduled"
	CampaignSending   = "sending"
	CampaignDone      = "done"
	CampaignCancelled = "cancelled"
)

// Recipient statuses and the reasons one is skipped.
const (
	RecipientPending   = "pending"
	RecipientSent      = "sent"
	RecipientDelivered = "delivered"
	RecipientRead      = "read"
	RecipientFailed    = "failed"
	RecipientSkipped   = "skipped"

	SkipOptedOut  = "opted_out"
	SkipNoConsent = "no_consent"
	SkipNoPhone   = "no_phone"
	SkipCancelled = "cancelled"
	SkipArchived  = "archived"
)

// Limits.
const (
	MaxNameLen     = 80
	MaxBodyLen     = 1000
	MaxWordingLen  = 600
	MaxFooterLen   = 300
	MaxRecipients  = 5000 // recipients one campaign may hold (assumption, docs/PROJECT.md)
	MaxDays        = 3650
	MaxSpend       = 1_000_000_000_000
	DefaultPage    = 50
	MaxPage        = 200
	ActionOptIn    = "opt_in"
	ActionOptOut   = "opt_out"
	PlaceholderURL = "{tautan_berhenti}"
)

// Defaults: placeholders, NOT reviewed legal text. The owner replaces them (spec, "Persetujuan").
const (
	DefaultConsentWording = "Saya bersedia menerima pesan promo dari {usaha} lewat WhatsApp dan boleh berhenti kapan saja."
	DefaultFooter         = "Berhenti menerima promo: {tautan_berhenti}"
)

// Problems (api-conventions.md section 3). Codes never change once released.
var (
	ErrNotActive       = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrInvalid         = apperr.New(apperr.KindUnprocessable, "broadcast_invalid", "Isian broadcast tidak valid")
	ErrNotFound        = apperr.New(apperr.KindNotFound, "broadcast_not_found", "Data broadcast tidak ditemukan")
	ErrNotDraft        = apperr.New(apperr.KindConflict, "broadcast_not_draft", "Kampanye ini sudah dikirim atau dibatalkan")
	ErrProviderOff     = apperr.New(apperr.KindConflict, "broadcast_provider_off", "Pengiriman otomatis belum menyala; pakai mode manual")
	ErrPhoneMissing    = apperr.New(apperr.KindUnprocessable, "broadcast_customer_phone_missing", "Pelanggan belum punya nomor HP yang bisa dipakai")
	ErrNoRecipients    = apperr.New(apperr.KindUnprocessable, "broadcast_no_recipients", "Tidak ada pelanggan yang cocok dan sudah setuju")
	ErrNotConfigured   = apperr.New(apperr.KindConflict, "broadcast_not_configured", "Broadcast belum dikonfigurasi di server (BROADCAST_TOKEN_SECRET)")
	ErrCustomerStopped = apperr.New(apperr.KindConflict, "broadcast_customer_opted_out", "Pelanggan sendiri yang berhenti; minta mereka setuju lewat tautan")
	ErrLinkInvalid     = apperr.New(apperr.KindNotFound, "broadcast_link_invalid", "Tautan tidak berlaku")
	ErrSignature       = apperr.New(apperr.KindUnauthenticated, "invalid_signature", "Tanda tangan tidak sah")
	ErrWebhookOff      = apperr.New(apperr.KindNotFound, "provider_off", "Penyedia broadcast tidak menyala")
	ErrUnknownMsg      = apperr.New(apperr.KindNotFound, "unknown_message", "Pesan tidak dikenal")
)

// Settings are the wording the owner controls. IsDefault means the owner never saved: the placeholders apply and
// the admin tells the owner to have them reviewed.
type Settings struct {
	ConsentWording string
	Footer         string
	IsDefault      bool
	UpdatedAt      *time.Time
}

// Summary counts consent for the list page.
type Summary struct {
	OptedIn       int64
	OptedOut      int64
	WithPhone     int64
	ProviderReady bool // mock mode can be chosen
}

// Segment is the filter set of a campaign. Nil / false = not set. Opted in, not archived and a usable phone are implied.
type Segment struct {
	VisitedWithinDays    *int
	NotVisitedWithinDays *int
	MinSpend             *int64
	HasKasbon            bool
}

// Preview is the answer of a segment preview. Eligible = matching AND opted in.
type Preview struct {
	Eligible int64
	Matching int64
}

// Stats counts recipients by status.
type Stats struct {
	Total, Pending, Sent, Delivered, Read, Failed, Skipped int64
}

// Campaign is a campaign with its counts.
type Campaign struct {
	ID          uuid.UUID
	Name        string
	Body        string
	Segment     Segment
	Mode        string
	Status      string
	ScheduledAt *time.Time
	StartedAt   *time.Time
	FinishedAt  *time.Time
	CreatedAt   time.Time
	Stats       Stats
}

// CampaignInput creates a draft; ID is the client's UUIDv7.
type CampaignInput struct {
	ID          uuid.UUID
	Name        string
	Body        string
	Segment     Segment
	Mode        string
	ScheduledAt *time.Time
}

// Recipient is one row of a campaign's result list. WaLink is set only for a pending recipient of a manual
// campaign whose customer is still opted in.
type Recipient struct {
	ID           uuid.UUID
	CustomerID   uuid.UUID
	CustomerName string
	Status       string
	SkipReason   *string
	ErrorCode    *string
	SentAt       *time.Time
	DeliveredAt  *time.Time
	ReadAt       *time.Time
	FailedAt     *time.Time
	WaLink       *string
	CreatedAt    time.Time
}

// RecipientPage is a page of recipients; Next is the cursor for the following page ("" at the end).
type RecipientPage struct {
	Items []Recipient
	Next  string
}

// ConsentEvent is one line of the consent history.
type ConsentEvent struct {
	Kind      string
	Source    string
	CreatedAt time.Time
}

// Consent is a customer's consent state with what the admin needs to ask for it.
type Consent struct {
	CustomerID   uuid.UUID
	Status       string
	Source       *string
	ConsentedAt  *time.Time
	OptedOutAt   *time.Time
	HasPhone     bool
	History      []ConsentEvent
	OptInLink    string  // public page where the customer agrees (or stops); the handler hides it below broadcast.manage
	WaOptInLink  *string // wa.me link with a message carrying OptInLink, for the owner to send; hidden the same way
	ConsentWords string  // the wording the customer would be shown
}

// PublicConsent is what the public page shows for a token.
type PublicConsent struct {
	BusinessName string
	Wording      string
	Status       string
}

// Actor is who changes something in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Service is the admin and public side of the module. Admin methods answer ErrNotActive when the module is off.
type Service interface {
	GetSettings(ctx context.Context, businessID uuid.UUID) (Settings, error)
	SaveSettings(ctx context.Context, businessID uuid.UUID, in Settings, by Actor) (Settings, error)
	Summary(ctx context.Context, businessID uuid.UUID) (Summary, error)
	PreviewSegment(ctx context.Context, businessID uuid.UUID, seg Segment) (Preview, error)

	Campaigns(ctx context.Context, businessID uuid.UUID) ([]Campaign, error)
	Campaign(ctx context.Context, businessID, id uuid.UUID) (Campaign, error)
	CreateCampaign(ctx context.Context, businessID uuid.UUID, in CampaignInput, by Actor) (Campaign, error)
	// Send makes the recipients now (or schedules the campaign when it has scheduled_at). It is idempotent.
	Send(ctx context.Context, businessID, id uuid.UUID, by Actor) (Campaign, error)
	Cancel(ctx context.Context, businessID, id uuid.UUID, by Actor) (Campaign, error)
	Recipients(ctx context.Context, businessID, campaignID uuid.UUID, status, cursor string, limit int) (RecipientPage, error)
	MarkSent(ctx context.Context, businessID, campaignID, recipientID uuid.UUID, by Actor) (Recipient, error)
	// RecipientLink reads one recipient with its wa.me link made from the consent as it is now (called when the link is tapped).
	RecipientLink(ctx context.Context, businessID, campaignID, recipientID uuid.UUID) (Recipient, error)

	Consent(ctx context.Context, businessID, customerID uuid.UUID) (Consent, error)
	// RecordConsent records opt_in or opt_out by staff (source "staff", or "owner" for opt_out).
	RecordConsent(ctx context.Context, businessID, customerID uuid.UUID, action string, by Actor) (Consent, error)

	// Public pages: the token is the signed link of one customer (business inside it).
	PublicConsent(ctx context.Context, token string) (PublicConsent, error)
	PublicConsentChange(ctx context.Context, token, action string) (PublicConsent, error)

	// HandleWebhook takes a provider notification: signature first, then the message reference.
	HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error
	// Simulate signs and processes a mock notification for a recipient (mock provider only).
	Simulate(ctx context.Context, businessID, recipientID uuid.UUID, eventType string) error
}
