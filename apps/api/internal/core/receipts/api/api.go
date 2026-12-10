// Package api is the public surface of the receipts domain: digital receipt links (CORE-22,
// docs/specs/receipts.md). HTTP handlers and main see only this package.
package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// MutationReceiptLink is the sync mutation that brings a token made on the device to the server.
const MutationReceiptLink = "receipt.link"

// TokenLen is the length of a receipt token: 16 random bytes in unpadded base64url.
const TokenLen = 22

// DefaultValidity is how long a link opens after the order was paid (CORE-22 rule 1: 12 months).
const DefaultValidity = 12 // months

// Codes of a refused receipt.link mutation.
const (
	RejectInvalidPayload = "invalid_payload"
	RejectOrderNotFound  = "order_not_found"
	RejectOrderNotPaid   = "order_not_paid"
	RejectTokenTaken     = "token_taken"
	RejectUnknownActor   = "unknown_actor"
)

// Errors of the public read. Unknown, mistyped and not-yet-synced tokens are one answer on purpose:
// the page cannot tell them apart, so neither can someone guessing.
var (
	ErrNotFound = apperr.New(apperr.KindNotFound, "receipt_not_found", "Struk tidak ditemukan")
	ErrExpired  = apperr.New(apperr.KindNotFound, "receipt_expired", "Struk sudah kedaluwarsa")
)

// ParseToken checks the shape of a token: 22 base64url characters that decode to 16 bytes.
func ParseToken(token string) bool {
	if len(token) != TokenLen {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(b) == 16
}

// HashToken is what the database keeps of a token (receipt_links.token_hash): hex SHA-256.
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// Line is one active order line as the receipt shows it.
type Line struct {
	Name      string
	Qty       string
	UnitPrice int64 // unit price including options
	Amount    int64 // line total before discounts
	Modifiers []string
}

// Payment is one captured payment, by the method's name.
type Payment struct {
	Method string
	Amount int64
}

// Receipt is the public, read-only view of one paid order. It never carries customer data.
type Receipt struct {
	BusinessName  string
	OutletName    string
	OutletAddress *string // nil when the address is switched off in the receipt settings
	Number        string
	Status        string
	ClosedAt      time.Time
	ExpiresAt     time.Time
	TimeZone      string
	CashierName   *string // nil when switched off
	ShowLogo      bool
	// BusinessID and LogoFileID let the HTTP layer serve the logo of the business behind the token (PAR-01); LogoFileID
	// is nil when the business has no logo. Neither is sent in the JSON body.
	BusinessID         uuid.UUID
	LogoFileID         *uuid.UUID
	Lines              []Line
	Subtotal           int64
	DiscountTotal      int64
	ServiceChargeTotal int64
	TaxTotal           int64
	Rounding           int64
	Total              int64
	Payments           []Payment
	Change             int64
	RefundedTotal      int64
	Footer             string
	// Advanced receipt options (PAR-19). Each is empty unless the business switched it on. The customer's
	// address, points and the signature box are paper only: a digital receipt is a public link and never
	// carries customer data.
	NumberPrefix string // shown in front of Number
	Sequence     string // the day's counter taken from Number, e.g. "42"
	TotalQty     string // sum of the quantities of the lines, e.g. "3.5"
	// Taxes and Fees: one row per tax (only with several taxes) and per extra fee (PAR-16); nil otherwise.
	Taxes      []Charge
	Fees       []Charge
	TaxPercent string // e.g. "11" or "5.5", empty when hidden or there is no tax
	// Review is nil while receipt reviews are switched off for the business: the page is then exactly what it was.
	Review *ReviewState
}

// ReviewState tells the receipt page whether to offer the review block (PAR-10).
type ReviewState struct {
	Submitted bool // this order has already been reviewed
}

// Limits of a review (PAR-10). The database checks the same numbers.
const (
	MaxCommentLen  = 500
	MaxNicknameLen = 40
	// ReviewRecentDays is the span of "recent" reviews in the summary.
	ReviewRecentDays = 7
)

// Errors of reviews. The public ones never say more than the receipt page already does.
var (
	ErrReviewsOff      = apperr.New(apperr.KindNotFound, "reviews_disabled", "Penilaian belum dibuka untuk struk ini")
	ErrAlreadyReviewed = apperr.New(apperr.KindConflict, "review_exists", "Struk ini sudah dinilai")
	ErrReviewInvalid   = apperr.New(apperr.KindUnprocessable, "review_invalid", "Penilaian tidak valid")
	ErrReviewNotFound  = apperr.New(apperr.KindNotFound, "review_not_found", "Ulasan tidak ditemukan")
	ErrReviewHidden    = apperr.New(apperr.KindConflict, "review_already_hidden", "Ulasan sudah disembunyikan")
)

// ReviewInput is what a buyer sends. Rating 1..5; Comment and Nickname are optional and anonymous.
type ReviewInput struct {
	Rating   int
	Comment  string
	Nickname string
}

// Review is one review as the owner sees it. It never carries anything about the buyer.
type Review struct {
	ID           uuid.UUID
	OrderID      uuid.UUID
	OrderNumber  string
	Rating       int
	Comment      string
	Nickname     string
	CreatedAt    time.Time
	HiddenAt     *time.Time
	HiddenReason *string
}

// ReviewSummary is the owner's figures over the visible reviews.
type ReviewSummary struct {
	Total        int64
	Average      float64  // 0 when there is no review
	Distribution [5]int64 // index 0 = one star
	Recent       int64    // last ReviewRecentDays days
}

// ReviewFilter selects the owner's list. Rating 0 means every star.
type ReviewFilter struct {
	Rating        int
	IncludeHidden bool
	Limit, Offset int
}

// ReviewList is one page of the owner's list with the summary of all visible reviews.
type ReviewList struct {
	Enabled bool
	Summary ReviewSummary
	Total   int64 // matching the filter
	Items   []Review
}

// Service is the receipts domain as the HTTP layer uses it.
type Service interface {
	// Public returns the receipt behind a token. ErrNotFound for a token that is malformed, unknown,
	// or whose order is not paid; ErrExpired once the validity after payment has passed.
	Public(ctx context.Context, token string) (Receipt, error)
	// SubmitReview stores the review of the order behind a token: ErrNotFound / ErrExpired like Public,
	// ErrReviewsOff while the feature is off, ErrReviewInvalid for bad input, ErrAlreadyReviewed for a second one.
	SubmitReview(ctx context.Context, token string, in ReviewInput) error
	// ListReviews is the admin list and summary of the business.
	ListReviews(ctx context.Context, businessID uuid.UUID, f ReviewFilter) (ReviewList, error)
	// HideReview hides a review from the summary (never deletes it), with a reason, and audits it.
	HideReview(ctx context.Context, businessID, id uuid.UUID, by auth.Principal, reason string) error
	// SetReviewsEnabled switches the feature, audited.
	SetReviewsEnabled(ctx context.Context, businessID uuid.UUID, by auth.Principal, enabled bool) error
}

// Charge is one tax or fee row of a receipt.
type Charge struct {
	Name   string
	RateBP int64 // taxes only
	Amount int64
}
