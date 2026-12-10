// Package provider is the adapter boundary of billing providers, the counterpart of
// core/payments/provider for subscription invoices (docs/specs/billing.md invariant 5).
//
// Only the Mock adapter exists: no gateway is chosen, and provider API details are never written from
// memory (AGENTS.md rule 8). A real adapter is a new file implementing Provider plus a value of
// BILLING_PROVIDER.
package provider

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// Provider is one billing provider adapter.
type Provider interface {
	Code() string
	// CreateInvoice registers the invoice with the provider and returns its reference. The reference is
	// derived from InvoiceID, so a retried call names the same invoice.
	CreateInvoice(ctx context.Context, req InvoiceRequest) (Invoice, error)
	// ParseWebhook verifies the signature of a notification and reads it.
	ParseWebhook(h http.Header, body []byte) (WebhookEvent, error)
}

// InvoiceRequest asks the provider to collect Amount rupiah for one of our invoices.
type InvoiceRequest struct {
	InvoiceID uuid.UUID
	Amount    int64 // rupiah
}

// Invoice is the provider's answer.
type Invoice struct {
	ProviderRef string
}

// Status of an invoice as a notification reports it.
type Status string

const (
	StatusPaid   Status = "paid"
	StatusFailed Status = "failed"
)

// WebhookEvent is a verified notification. EventID is unique per provider.
type WebhookEvent struct {
	EventID     string
	ProviderRef string
	Status      Status
	Amount      int64
	OccurredAt  time.Time
}

// Errors of ParseWebhook.
var (
	// ErrSignature: the signature is missing, wrong or too old. Nothing is stored for such a call.
	ErrSignature = errors.New("billing webhook: invalid signature")
	// ErrMalformed: the signature is right but the body cannot be read.
	ErrMalformed = errors.New("billing webhook: malformed body")
)
