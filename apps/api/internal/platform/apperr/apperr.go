// Package apperr is the one error type domains return to the HTTP layer.
// Every error carries a stable Code() (the API problem code, docs/architecture/api-conventions.md
// section 3). Codes are a contract with the apps: never rename or reuse one.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Kind decides the HTTP status. It is not a domain concept; domains pick the closest kind.
type Kind int

const (
	KindInternal Kind = iota
	KindBadRequest
	KindUnauthenticated
	KindForbidden
	KindNotFound
	KindConflict
	KindPreconditionFailed
	KindUnprocessable
	KindUpgradeRequired
	KindTooManyRequests
	KindUnavailable
	KindNotImplemented
	KindPayloadTooLarge
)

// Status is the HTTP status for the kind.
func (k Kind) Status() int {
	switch k {
	case KindBadRequest:
		return http.StatusBadRequest
	case KindUnauthenticated:
		return http.StatusUnauthorized
	case KindForbidden:
		return http.StatusForbidden
	case KindNotFound:
		return http.StatusNotFound
	case KindConflict:
		return http.StatusConflict
	case KindPreconditionFailed:
		return http.StatusPreconditionFailed
	case KindUnprocessable:
		return http.StatusUnprocessableEntity
	case KindUpgradeRequired:
		return http.StatusUpgradeRequired
	case KindTooManyRequests:
		return http.StatusTooManyRequests
	case KindUnavailable:
		return http.StatusServiceUnavailable
	case KindNotImplemented:
		return http.StatusNotImplemented
	case KindPayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	default:
		return http.StatusInternalServerError
	}
}

// Field points at one invalid input field.
type Field struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Coded is implemented by every error that maps to an API problem code.
type Coded interface {
	error
	Code() string
}

// Error is the standard domain error. Title and Detail are Indonesian text for people;
// the code is English and is what apps match on.
type Error struct {
	kind       Kind
	code       string
	title      string
	detail     string
	fields     []Field
	retryAfter int
	cause      error
}

// New builds an error. title is short ("Diskon melebihi batas").
func New(kind Kind, code, title string) *Error {
	return &Error{kind: kind, code: code, title: title}
}

func (e *Error) Error() string {
	s := e.code
	if e.detail != "" {
		s += ": " + e.detail
	}
	if e.cause != nil {
		s += ": " + e.cause.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.cause }

// Code is the stable problem code.
func (e *Error) Code() string { return e.code }

func (e *Error) Kind() Kind          { return e.kind }
func (e *Error) Title() string       { return e.title }
func (e *Error) Detail() string      { return e.detail }
func (e *Error) Fields() []Field     { return e.fields }
func (e *Error) RetryAfter() int     { return e.retryAfter }
func (e *Error) Status() int         { return e.kind.Status() }
func (e *Error) clone() *Error       { c := *e; return &c }
func (e *Error) copyFields() []Field { return append([]Field(nil), e.fields...) }

// WithDetail returns a copy with a sentence for the person ("Diskon 25% melebihi batas 10%.").
func (e *Error) WithDetail(format string, args ...any) *Error {
	c := e.clone()
	c.detail = fmt.Sprintf(format, args...)
	return c
}

// WithField returns a copy with one more invalid field.
func (e *Error) WithField(field, code, message string) *Error {
	c := e.clone()
	c.fields = append(e.copyFields(), Field{Field: field, Code: code, Message: message})
	return c
}

// WithRetryAfter returns a copy that asks clients to retry after the given seconds (429, 503).
func (e *Error) WithRetryAfter(seconds int) *Error {
	c := e.clone()
	c.retryAfter = seconds
	return c
}

// Wrap returns a copy that keeps the underlying cause for logs; the cause is never sent to clients.
func (e *Error) Wrap(cause error) *Error {
	c := e.clone()
	c.cause = cause
	return c
}

// As finds an *Error in the chain.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Common platform errors. Domain codes live in the domain packages.
var (
	ErrBadRequest      = New(KindBadRequest, "bad_request", "Permintaan tidak valid")
	ErrUnauthenticated = New(KindUnauthenticated, "unauthenticated", "Belum masuk")
	ErrForbidden       = New(KindForbidden, "forbidden", "Tidak punya izin")
	ErrNotFound        = New(KindNotFound, "not_found", "Tidak ditemukan")
	ErrConflict        = New(KindConflict, "conflict", "Bentrok dengan keadaan saat ini")
	ErrPrecondition    = New(KindPreconditionFailed, "precondition_failed", "Data sudah berubah")
	ErrValidation      = New(KindUnprocessable, "validation_failed", "Data tidak valid")
	ErrTooManyRequests = New(KindTooManyRequests, "rate_limited", "Terlalu banyak permintaan")
	ErrUnavailable     = New(KindUnavailable, "service_unavailable", "Layanan sedang tidak tersedia")
	ErrInternal        = New(KindInternal, "internal_error", "Terjadi kesalahan di server")
	ErrNotImplemented  = New(KindNotImplemented, "not_implemented", "Belum tersedia")

	ErrIdempotencyReused = New(KindUnprocessable, "idempotency_key_reused", "Kunci idempotensi dipakai untuk permintaan lain")
	ErrIdempotencyBusy   = New(KindConflict, "idempotency_in_progress", "Permintaan dengan kunci ini sedang diproses")
	ErrBodyTooLarge      = New(KindPayloadTooLarge, "payload_too_large", "Isi permintaan terlalu besar")
)
