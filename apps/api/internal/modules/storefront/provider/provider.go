// Package provider is the seam between the module sales.storefront and a courier provider. Real courier APIs and
// their rates need contracts that do not exist yet (hard rule 8: no rate or API detail from memory), so only the
// Mock is implemented; it describes no real courier. Rates it returns are examples and say so (Sample).
package provider

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Errors an adaptor returns.
var (
	// ErrSignature: the notification is not signed by the provider (or the signature is stale). Nothing is stored.
	ErrSignature = errors.New("shipping provider: invalid signature")
	// ErrMalformed: signed, but the body cannot be read.
	ErrMalformed = errors.New("shipping provider: malformed notification")
	// ErrUnavailable: the provider cannot serve the request (an unknown service, a failing booking).
	ErrUnavailable = errors.New("shipping provider: unavailable")
)

// Shipment statuses a notification may carry.
const (
	StatusPickedUp  = "picked_up"
	StatusInTransit = "in_transit"
	StatusDelivered = "delivered"
	StatusFailed    = "failed"
)

// Rate is one service of a courier for a route and weight. Sample says the fee is an example of the test mode.
type Rate struct {
	Code    string // the service code to book with
	Name    string // courier and service, for a buyer
	Fee     int64
	ETADays int
	Sample  bool
}

// QuoteRequest asks for the services between two cities. WeightG is grams and never below 1.
type QuoteRequest struct {
	OriginCity string
	DestCity   string
	WeightG    int
}

// BookRequest books one shipment. Ref is our reference (the shipment id) so a repeat books once.
type BookRequest struct {
	Ref        string
	Service    string
	OriginCity string
	DestCity   string
	WeightG    int
}

// Booking is what the provider answers: the receipt number and the reference its notifications carry.
type Booking struct {
	TrackingNo  string
	ProviderRef string
}

// Event is a verified notification translated to our terms. EventID makes a resend idempotent.
type Event struct {
	EventID     string
	ProviderRef string
	Status      string
	Note        string
	OccurredAt  time.Time
}

// Provider is implemented per courier provider.
type Provider interface {
	Code() string
	// Quote lists the services for a route.
	Quote(ctx context.Context, req QuoteRequest) ([]Rate, error)
	// Book books a shipment for a service of Quote.
	Book(ctx context.Context, req BookRequest) (Booking, error)
	// ParseWebhook verifies the signature of a notification, then reads its body.
	ParseWebhook(h http.Header, body []byte) (Event, error)
}

// Limits of one notification.
const MaxNote = 200
