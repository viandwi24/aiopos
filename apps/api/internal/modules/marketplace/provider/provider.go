// Package provider is the seam between the module sales.marketplace and a marketplace partner (Tokopedia, Shopee,
// TikTok Shop style). Real partners need contracts that do not exist yet, so only the Mock is implemented; it
// describes no real partner's API. An adaptor knows nothing about shops, listings, orders or stock rules: it
// verifies a notification, translates it to Incoming, and pushes one quantity.
package provider

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// Errors an adaptor returns.
var (
	// ErrSignature: the notification is not signed by the provider (or the signature is stale). Nothing is stored.
	ErrSignature = errors.New("marketplace provider: invalid signature")
	// ErrMalformed: signed, but the body cannot be read.
	ErrMalformed = errors.New("marketplace provider: malformed notification")
	// ErrPermanent: a push the provider refuses for good (unknown listing, closed shop). Retrying cannot help, so the
	// job stops at once and the listing shows the reason.
	ErrPermanent = errors.New("marketplace provider: push refused")
)

// Event types of an incoming notification.
const (
	EventOrderCreated   = "order.created"
	EventOrderCancelled = "order.cancelled"
)

// Line is one item of an incoming order. ListingRef is the provider's id of the listing; SKU is the seller's own
// SKU on the listing when the provider sends it. Qty is whole units.
type Line struct {
	ListingRef string `json:"listing_ref"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	Qty        int64  `json:"qty"`
	UnitPrice  int64  `json:"unit_price"`
}

// Incoming is a notification translated to our terms. EventID makes a resend idempotent; ShopRef names the
// merchant's shop at the provider, which the owner entered when connecting it.
type Incoming struct {
	EventID      string
	Type         string
	ShopRef      string
	ConnectCode  string
	OrderRef     string
	CustomerName string
	Note         string
	Lines        []Line // empty for a cancellation
	OccurredAt   time.Time
}

// PushRequest sets the available quantity of one listing. IdempotencyKey is the same for every retry of one
// push job, so a provider that already took it can ignore the repeat.
type PushRequest struct {
	ShopRef        string
	ListingRef     string
	Qty            int
	IdempotencyKey string
}

// Provider is implemented per partner.
type Provider interface {
	Code() string
	// ParseWebhook verifies the signature of a notification, then reads its body.
	ParseWebhook(h http.Header, body []byte) (Incoming, error)
	// PushStock sets the available quantity of a listing. A plain error is temporary (retry with backoff);
	// ErrPermanent (wrapped) is not retried.
	PushStock(ctx context.Context, req PushRequest) error
}

// ConnectCoder is implemented by a provider that proves shop ownership with a code we issue per (shop, reference).
type ConnectCoder interface {
	ConnectCode(shopID uuid.UUID, shopRef string) string
}

// Simulated is the body of a mock notification as the simulator builds it (without event id and time).
type Simulated struct {
	Type     string
	OrderRef string
	Lines    []Line
}

// Limits of one notification.
const (
	MaxLines     = 100
	MaxLineQty   = 100_000
	MaxUnitPrice = 2_000_000_000
	MaxTotal     = 2_000_000_000
)
