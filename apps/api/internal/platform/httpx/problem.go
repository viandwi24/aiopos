// Package httpx holds the HTTP plumbing every handler shares: problem+json errors, request ids,
// logging, panic recovery, body limits and idempotency (docs/architecture/api-conventions.md).
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"pos/api/internal/platform/apperr"
)

// ProblemContentType is the RFC 9457 media type.
const ProblemContentType = "application/problem+json"

// ErrorTypeBase prefixes the problem "type" URI: ErrorTypeBase + code. Set it once at start
// when the docs site has a final address.
var ErrorTypeBase = "https://docs.pos.example/errors/"

// Problem is the wire format of every error response (components.schemas.Problem).
type Problem struct {
	Type   string         `json:"type,omitempty"`
	Title  string         `json:"title"`
	Status int            `json:"status"`
	Code   string         `json:"code"`
	Detail string         `json:"detail,omitempty"`
	Errors []apperr.Field `json:"errors,omitempty"`
}

// ProblemOf converts any error to the problem a client sees, plus the typed error for logging.
// Unknown errors never leak their text: they become internal_error.
func ProblemOf(err error) (Problem, *apperr.Error) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		err = apperr.ErrBodyTooLarge.Wrap(err)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		err = apperr.ErrUnavailable.Wrap(err)
	}
	ae, ok := apperr.As(err)
	if !ok {
		ae = apperr.ErrInternal.Wrap(err)
	}
	return Problem{
		Type:   ErrorTypeBase + ae.Code(),
		Title:  ae.Title(),
		Status: ae.Status(),
		Code:   ae.Code(),
		Detail: ae.Detail(),
		Errors: ae.Fields(),
	}, ae
}

// WriteProblem writes err as problem+json. 5xx errors are logged with their cause; 4xx are not,
// because they are the client's mistake and the access log already records the status.
func WriteProblem(w http.ResponseWriter, r *http.Request, err error) {
	p, ae := ProblemOf(err)
	if p.Status >= 500 {
		LoggerFrom(r.Context()).Error("request failed", "code", p.Code, "status", p.Status, "err", ae)
	}
	h := w.Header()
	h.Set("Content-Type", ProblemContentType)
	h.Set("Cache-Control", "no-store")
	if ra := ae.RetryAfter(); ra > 0 {
		h.Set("Retry-After", strconv.Itoa(ra))
	}
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// WriteJSON writes a JSON body. Encoding failures after the header cannot be reported to the
// client; they are logged.
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		LoggerFrom(r.Context()).Error("encode response", "err", err)
	}
}

// NotFound gives unknown routes the same problem format as every other error.
func NotFound(w http.ResponseWriter, r *http.Request) {
	WriteProblem(w, r, apperr.ErrNotFound.WithDetail("Alamat %s tidak ada.", r.URL.Path))
}

// ErrorHandler is the signature oapi-codegen expects for parameter and body errors.
func ErrorHandler(w http.ResponseWriter, r *http.Request, err error) {
	if _, ok := apperr.As(err); ok {
		WriteProblem(w, r, err)
		return
	}
	// oapi-codegen reports bad parameters as typed errors; their text is safe and useful.
	WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("%s", err.Error()))
}
