// Package provider is the seam between the module sales.online_orders and an online-order partner (GoFood,
// GrabFood, ShopeeFood style). Real partners need contracts that do not exist yet, so only the Mock is
// implemented; it describes no real partner's API. An adaptor knows nothing about channels, orders or reports:
// it verifies a notification and translates it to Incoming.
package provider

import (
	"errors"
	"github.com/google/uuid"
	"net/http"
	"time"
)

// Errors an adaptor returns from ParseWebhook.
var (
	// ErrSignature: the notification is not signed by the provider (or the signature is stale). Nothing is stored.
	ErrSignature = errors.New("online provider: invalid signature")
	// ErrMalformed: signed, but the body cannot be read.
	ErrMalformed = errors.New("online provider: malformed notification")
)

// Line is one item of an incoming order. SKU matches a variant of the business when it can; Qty is in
// thousandths like order lines.
type Line struct {
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	QtyMilli  int64  `json:"qty_milli"`
	UnitPrice int64  `json:"unit_price"`
}

// Incoming is an order a provider sent, translated to our terms. EventID makes a resend idempotent;
// StoreRef names the merchant's store at the provider, which the owner entered on the channel.
type Incoming struct {
	EventID      string
	StoreRef     string
	ConnectCode  string
	ExternalRef  string
	CustomerName string
	Note         string
	Lines        []Line
	OccurredAt   time.Time
}

// Provider is implemented per partner.
type Provider interface {
	Code() string
	// ParseWebhook verifies the signature of a notification, then reads its body.
	ParseWebhook(h http.Header, body []byte) (Incoming, error)
}

// ConnectCoder is implemented by a provider that proves store ownership with a code we issue per (channel, store).
// A provider without it receives nothing: a store reference alone is never enough to route an order.
type ConnectCoder interface {
	ConnectCode(channelID uuid.UUID, storeRef string) string
}

// Simulated is the body of a mock notification as the simulator builds it (without event id and time).
type Simulated struct {
	ExternalRef  string
	CustomerName string
	Note         string
	Lines        []Line
}

// Limits of one notification.
const (
	MaxLines     = 100
	MaxLineQty   = 10_000_000 // thousandths
	MaxUnitPrice = 2_000_000_000
	MaxTotal     = 2_000_000_000
)
