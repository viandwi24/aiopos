// Package provider is the WhatsApp adapter of the module crm.broadcast (MOD-10). A real WhatsApp Business
// provider needs a BSP contract and approved templates that do not exist yet, so only the Mock lives here
// (docs/specs/modules/crm-broadcast.md). Nothing in this package describes a real partner's API or price.
package provider

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Event types a provider reports about a message it accepted.
const (
	EventDelivered = "delivered"
	EventRead      = "read"
	EventFailed    = "failed"
	EventStop      = "stop" // the customer replied STOP: an opt-out
)

// Errors of ParseWebhook.
var (
	ErrSignature = errors.New("broadcast provider: invalid signature")
	ErrMalformed = errors.New("broadcast provider: malformed notification")
)

// Message is what Send gets. Phone is digits only with the country code (wa.me style). Text is the final text
// with the opt-out footer already in it.
type Message struct {
	RecipientID string
	Phone       string
	Text        string
}

// Event is a parsed, signature-checked notification about one message.
type Event struct {
	EventID     string
	Type        string
	ProviderRef string
	ErrorCode   string
	OccurredAt  time.Time
}

// Provider sends messages and reads the provider's notifications.
type Provider interface {
	Code() string
	// Send hands the message to the provider and returns its reference for the message. The mock does no I/O.
	Send(ctx context.Context, m Message) (ref string, err error)
	// ParseWebhook checks the signature and parses the body. A bad signature is ErrSignature.
	ParseWebhook(h http.Header, body []byte) (Event, error)
}
