// Package invoiceai is the seam between the module inventory.purchasing and a service that reads a supplier invoice
// (a photo or a PDF) and returns what it says as lines. A real reader needs a contract and a price that do not exist
// yet (docs/delivery/open-questions.md Q27), so only the Mock is built; it describes no real service's API and calls
// nothing outside the process. The adaptor knows nothing about suppliers, items or stock: it turns one document
// into a Draft, and the module decides what a human may do with it. A Draft is never a purchase: a person reviews
// and maps it, and only then is a draft purchase order made.
package invoiceai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Provider codes (INVOICE_AI_PROVIDER).
const (
	CodeMock = "mock"
	CodeNone = "none"
)

// Errors an adaptor returns.
var (
	// ErrUnavailable: no reader is set up (INVOICE_AI_PROVIDER=none) or it cannot be reached right now.
	ErrUnavailable = errors.New("invoiceai: reader unavailable")
	// ErrUnreadable: the document was read but no invoice line could be found in it.
	ErrUnreadable = errors.New("invoiceai: nothing readable in the document")
)

// Content types a document may have. The module decides them from the first bytes, never from a file name.
const (
	TypeJPEG = "image/jpeg"
	TypePNG  = "image/png"
	TypePDF  = "application/pdf"
)

// Document is one uploaded invoice. For an image, Data is the original upload; for a PDF, the bytes as sent.
// SHA256 is the hex digest of Data. A real adaptor would send Data to its service; the mock only looks at the hash.
type Document struct {
	ContentType string
	Data        []byte
	SHA256      string
}

// Hints are what the business already has, so a reader can prefer names the owner will recognise. They are the
// business's own data and never leave the process through the mock.
type Hints struct {
	// Suppliers are the names of the live suppliers.
	Suppliers []string
	// Items are the names of the items that can be bought ("Produk - Varian").
	Items []string
	// Today is the date in the time zone of the business.
	Today time.Time
}

// Line is one line of the invoice as read. Qty is decimal text with up to three decimals; UnitCost is whole rupiah.
type Line struct {
	Name     string
	Qty      string
	Unit     string
	UnitCost int64
}

// Draft is what a reader found. InvoiceDate is "" when the invoice shows none, else YYYY-MM-DD.
type Draft struct {
	SupplierName string
	InvoiceNo    string
	InvoiceDate  string
	Lines        []Line
}

// Provider is implemented per reader.
type Provider interface {
	Code() string
	// Extract reads one document. ErrUnavailable and ErrUnreadable (wrapped) are the two known failures; any other
	// error is treated as a failure of the reader.
	Extract(ctx context.Context, doc Document, hints Hints) (Draft, error)
}

// New returns the adaptor for a provider code. "none" and "" give an adaptor that is unavailable; an unknown code
// is an error so a typo in the environment stops the server at start.
func New(code string) (Provider, error) {
	switch strings.ToLower(code) {
	case CodeMock:
		return Mock{}, nil
	case CodeNone, "":
		return None{}, nil
	}
	return nil, fmt.Errorf("invoiceai: unknown provider %q", code)
}

// None is the adaptor of a server with no reader set up: uploads are refused.
type None struct{}

// Code implements Provider.
func (None) Code() string { return CodeNone }

// Extract implements Provider.
func (None) Extract(context.Context, Document, Hints) (Draft, error) {
	return Draft{}, ErrUnavailable
}
