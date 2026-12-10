// Package accountingsync is the adapter of the module finance.accounting to an external accounting service
// (PAR-21, docs/specs/modules/finance-accounting.md "Sambungan eksternal"). Only a generic interface and a sandbox
// exist: no real provider's API, endpoint, field or limit is described here, because none has been confirmed
// from a source (AGENTS.md hard rule 8). A real adapter is one more Provider behind the same two calls.
package accountingsync

import (
	"context"
	"errors"
	"time"
)

// Codes of the providers the server can be configured with.
const (
	MockCode = "mock"
	NoneCode = "none"
)

// Credentials are what the owner gave for the connection. Key is the provider's access key in clear, only in
// memory for the length of a call; it is stored sealed and never logged or returned by the API.
type Credentials struct {
	Key string
	// Mode is the sandbox's behaviour ("ok" or "fail"), switched from the screen. A real provider ignores it.
	Mode string
}

// Line is one side of a journal entry, with the provider's code for the account (the mapping the owner made).
type Line struct {
	ExternalAccount string
	AccountName     string
	Debit           int64
	Credit          int64
	Memo            string
}

// Entry is one journal entry handed over. IdempotencyKey is stable for the entry (its id): a provider that
// receives it twice must answer with the same reference and book it once.
type Entry struct {
	IdempotencyKey string
	Date           time.Time
	Memo           string
	Lines          []Line
}

// Result is the provider's answer for one entry of a batch: a reference, or the reason it was refused.
type Result struct {
	Ref string
	Err error
}

// Errors a provider may return. The text of the error is shown to the owner (200 characters at most).
var (
	ErrRejected     = errors.New("accountingsync: rejected by the provider")
	ErrUnauthorized = errors.New("accountingsync: the access key was refused")
)

// Provider pushes journal entries to an external accounting service.
type Provider interface {
	Code() string
	// TestConnection checks the credentials without sending anything.
	TestConnection(ctx context.Context, c Credentials) error
	// PushEntries sends entries and returns one Result per entry, in order. A returned error means the whole call
	// failed (network, authorization); every entry then stays pending for a retry.
	PushEntries(ctx context.Context, c Credentials, entries []Entry) ([]Result, error)
}
