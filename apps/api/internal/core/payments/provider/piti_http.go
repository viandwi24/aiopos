package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// maxPitiBody bounds an answer we read.
const maxPitiBody = 1 << 20

// maxRetryAfter is the longest Retry-After we wait for inside one call (the charge call has 5 seconds).
const maxRetryAfter = 2 * time.Second

// PitiError is an error answer of Piti: {"error":{"code","message","param"?}} (docs/research/piti-gateway.md
// section 5). The message is Piti's text, never one of our secrets.
type PitiError struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration // from Retry-After on a 429
	kind       error         // ErrRejected, ErrNotConfigured or nil (unknown)
}

func (e *PitiError) Error() string {
	return fmt.Sprintf("piti: HTTP %d %s: %s", e.Status, e.Code, e.Message)
}

func (e *PitiError) Unwrap() error { return e.kind }

// classify maps an answer to what it means for the fallback rules (payments.md section 6), docs section 5:
//   - 401 and 403 (unauthorized, account_suspended, live_not_enabled, app_disabled, key_not_allowed ...): our
//     credentials cannot be used at all -> ErrNotConfigured (definite failure, nothing was made).
//   - 400, 404, 413, 422, 429 and 502 payment_unavailable ("nothing charged; create a NEW payment") and 409
//     except idempotency_in_progress -> ErrRejected.
//   - 409 idempotency_in_progress (the first request still runs), 500 and anything else: unknown.
func classifyPiti(status int, code string) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return ErrNotConfigured
	case status == http.StatusConflict && code == "idempotency_in_progress":
		return nil
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict ||
		status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity ||
		status == http.StatusTooManyRequests || status == http.StatusBadGateway:
		return ErrRejected
	}
	return nil
}

// call describes one request.
type call struct {
	method, path   string
	query          url.Values
	body           any
	idempotencyKey string
	retry429       bool // wait once for Retry-After (at most 2 s) and send again
	raw            []byte
	contentType    string
	header         http.Header
}

func (p *Piti) do(ctx context.Context, c call, out any) error {
	for attempt := 0; ; attempt++ {
		err := p.once(ctx, c, out)
		var pe *PitiError
		if attempt == 0 && c.retry429 && errors.As(err, &pe) && pe.Status == http.StatusTooManyRequests &&
			pe.RetryAfter > 0 && pe.RetryAfter <= maxRetryAfter {
			t := time.NewTimer(pe.RetryAfter)
			select {
			case <-ctx.Done():
				t.Stop()
				return err
			case <-t.C:
			}
			continue
		}
		return err
	}
}

func (p *Piti) once(ctx context.Context, c call, out any) error {
	u := p.baseURL + c.path
	if len(c.query) > 0 {
		u += "?" + c.query.Encode()
	}
	var rd io.Reader
	switch {
	case c.raw != nil:
		rd = bytes.NewReader(c.raw)
	case c.body != nil:
		b, err := json.Marshal(c.body)
		if err != nil {
			return fmt.Errorf("piti: encode request: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, c.method, u, rd)
	if err != nil {
		return fmt.Errorf("piti: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Accept", "application/json")
	switch {
	case c.contentType != "":
		req.Header.Set("Content-Type", c.contentType)
	case c.body != nil:
		req.Header.Set("Content-Type", "application/json")
	}
	if c.idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", c.idempotencyKey)
	}
	if p.merchant != "" {
		req.Header.Set("Piti-Merchant", p.merchant)
	}
	for k, v := range c.header {
		req.Header[k] = v
	}
	resp, err := p.http.Do(req)
	if err != nil {
		// The error text of net/http carries the URL, not the Authorization header.
		return fmt.Errorf("piti: %s %s: %w", c.method, c.path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPitiBody))
	if err != nil {
		return fmt.Errorf("piti: read answer of %s %s: %w", c.method, c.path, err)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		pe := &PitiError{Status: resp.StatusCode, Code: e.Error.Code, Message: truncateText(e.Error.Message, 200), kind: classifyPiti(resp.StatusCode, e.Error.Code)}
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			pe.RetryAfter = time.Duration(s) * time.Second
		}
		return pe
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("piti: decode answer of %s %s: %w", c.method, c.path, err)
	}
	return nil
}

func truncateText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
