package provider

// Piti by Layerbeat adapter (CORE-38, ADR-0023). Every endpoint, header, field and limit below comes from
// docs/research/piti-gateway.md, which quotes https://docs.piti.id/id/ and https://pay.piti.id/openapi.yaml
// (read 2026-12-11). Nothing is written from memory; what the docs do not say is marked "unverified".
//
// One implementation, two codes: PitiCode ("piti") acts for a sub-merchant of the platform account with the
// platform key and the header Piti-Merchant; PitiOwnCode ("piti_own") uses the business's own keys. Both are
// AccountBound: the instance in the registry is only a template, ForAccount binds it to one business.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Provider codes (payment_provider_accounts.provider_code, payment_routes.provider_code).
const (
	PitiCode    = "piti"
	PitiOwnCode = "piti_own"
)

// QRIS limits of a Piti payment: "1.000 – 10.000.000" (docs/research/piti-gateway.md section 2, the limit of
// Bank Indonesia); expires_in 60 to 86400 seconds, default 86400.
const (
	PitiQRISMin       = 1_000
	PitiQRISMax       = 10_000_000
	pitiMinExpiresIn  = 60
	pitiMaxExpiresIn  = 86_400
	pitiMaxRefundText = 256 // refund reason: 1 to 256 characters
)

// PitiConfig configures one template instance.
type PitiConfig struct {
	// Code is PitiCode (platform key, acts for sub-merchants) or PitiOwnCode (the business's own keys).
	Code string
	// BaseURL is https://pay.piti.id unless a test or the dev fake points elsewhere (PITI_BASE_URL).
	BaseURL string
	// APIKey and WebhookSecret are the platform credentials (PitiCode only); never stored in the database.
	APIKey, WebhookSecret string
	HTTP                  *http.Client
	Now                   func() time.Time
}

// Piti is the adapter. The zero value is not usable; build it with NewPiti.
type Piti struct {
	code     string
	baseURL  string
	apiKey   string
	secret   []byte
	merchant string // Piti-Merchant header: the sub-merchant the platform key acts for
	bound    bool   // false for the registry template: it refuses to charge
	http     *http.Client
	now      func() time.Time
}

var (
	_ Provider         = (*Piti)(nil)
	_ AccountBound     = (*Piti)(nil)
	_ Refunder         = (*Piti)(nil)
	_ SettlementSource = (*Piti)(nil)
	_ Simulable        = (*Piti)(nil)
)

// NewPiti builds the template instance of a code.
func NewPiti(c PitiConfig) *Piti {
	if c.Code == "" {
		c.Code = PitiCode
	}
	if c.BaseURL == "" {
		c.BaseURL = "https://pay.piti.id"
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	// A redirect would carry the Authorization header to another host: never follow one.
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.Now == nil {
		c.Now = time.Now
	}
	return &Piti{code: c.Code, baseURL: strings.TrimRight(c.BaseURL, "/"), apiKey: c.APIKey, secret: []byte(c.WebhookSecret), http: &hc, now: c.Now}
}

func (p *Piti) Code() string { return p.code }

// Capabilities: Piti has no cancel for a pending payment (docs: "Pembayaran yang sudah lunas tidak pernah
// dibatalkan, hanya bisa di-refund"; a pending one expires), so Cancel and CancelTombstone are off and the
// fallback is only for a definite failure (payments.md section 6).
func (*Piti) Capabilities() Capabilities {
	return Capabilities{QRISDynamic: true, StatusQuery: true, Refund: true}
}

// ForAccount implements AccountBound.
//   - PitiCode: the platform key acts for acct.MerchantRef (header Piti-Merchant).
//   - PitiOwnCode: acct.APIKey and acct.WebhookSecret are the business's own keys.
func (p *Piti) ForAccount(a Account) (Provider, error) {
	b := *p
	b.bound = true
	switch p.code {
	case PitiOwnCode:
		if a.APIKey == "" {
			return nil, fmt.Errorf("%w: no own API key", ErrNotConfigured)
		}
		b.apiKey, b.secret, b.merchant = a.APIKey, []byte(a.WebhookSecret), ""
	default:
		if a.MerchantRef == "" {
			return nil, fmt.Errorf("%w: no sub-merchant yet", ErrNotConfigured)
		}
		if p.apiKey == "" {
			return nil, fmt.Errorf("%w: no platform key", ErrNotConfigured)
		}
		b.merchant = a.MerchantRef
	}
	return &b, nil
}

// pitiPayment is the part of the Payment object the adapter reads (docs/research/piti-gateway.md section 5).
type pitiPayment struct {
	ID         string     `json:"id"`
	BusinessID string     `json:"business_id"`
	Reference  string     `json:"reference"`
	Status     string     `json:"status"`
	Amount     int64      `json:"amount"`
	Fee        int64      `json:"fee"`
	Net        int64      `json:"net"`
	PaidLate   bool       `json:"paid_late"`
	PaidAt     *time.Time `json:"paid_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	QRIS       *struct {
		Content   string     `json:"content"`
		ExpiresAt *time.Time `json:"expires_at"`
	} `json:"qris"`
}

// CreateCharge creates one QRIS payment: POST /v1/payments with Idempotency-Key and reference both our intent
// id, so a retried request returns the same payment (header Idempotent-Replayed) and never a second one.
// The payment id (pay_...) is Piti's, so this adapter is not a RefDeriver: a charge whose answer never arrived
// cannot be named, and the fallback after a timeout stays off (payments.md section 6).
func (p *Piti) CreateCharge(ctx context.Context, req ChargeRequest) (Charge, error) {
	if !p.bound {
		return Charge{}, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	if req.Amount < PitiQRISMin || req.Amount > PitiQRISMax {
		return Charge{}, fmt.Errorf("%w: QRIS amount %d is outside %d to %d", ErrRejected, req.Amount, PitiQRISMin, PitiQRISMax)
	}
	ref := req.IntentID.String() // 36 characters; the reference allows 64
	expires := int(req.ExpiresAt.Sub(p.now()).Seconds())
	if expires < pitiMinExpiresIn {
		expires = pitiMinExpiresIn
	}
	if expires > pitiMaxExpiresIn {
		expires = pitiMaxExpiresIn
	}
	body := map[string]any{"amount": req.Amount, "reference": ref, "method": "qris", "expires_in": expires}
	var out pitiPayment
	if err := p.do(ctx, call{method: http.MethodPost, path: "/v1/payments", body: body, idempotencyKey: ref, retry429: true}, &out); err != nil {
		return Charge{}, err
	}
	if out.Status == "failed" {
		return Charge{}, fmt.Errorf("%w: piti could not make the QR", ErrRejected)
	}
	if out.ID == "" || out.QRIS == nil || out.QRIS.Content == "" {
		// A payment may exist without a QR we can show: not a definite failure.
		return Charge{}, errors.New("piti: payment answered without a QR")
	}
	return Charge{ProviderRef: out.ID, QRPayload: out.QRIS.Content, QRExpiresAt: out.QRIS.ExpiresAt}, nil
}

// RenewQR asks Piti for a current QR of a pending payment: POST /v1/payments/{id}/qris (no body; 200 with the payment,
// 409 not_payable when it is no longer waiting, 409 not_qris for a payment without a QR). Earlier QRs stay watched, so
// a customer who paid an old one is still credited, once (https://pay.piti.id/openapi.yaml).
func (p *Piti) RenewQR(ctx context.Context, providerRef string) (Charge, error) {
	if !p.bound {
		return Charge{}, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	var out pitiPayment
	if err := p.do(ctx, call{method: http.MethodPost, path: "/v1/payments/" + providerRef + "/qris", retry429: true}, &out); err != nil {
		return Charge{}, err
	}
	if out.QRIS == nil || out.QRIS.Content == "" {
		return Charge{}, errors.New("piti: payment answered without a QR")
	}
	return Charge{ProviderRef: out.ID, QRPayload: out.QRIS.Content, QRExpiresAt: out.QRIS.ExpiresAt}, nil
}

// QueryStatus asks Piti to read the payment from the issuer now (POST /v1/payments/{id}/check, at most once per
// 5 seconds per payment; a faster call returns the payment as it is) and maps its status.
func (p *Piti) QueryStatus(ctx context.Context, providerRef string) (Status, error) {
	if !p.bound {
		return StatusPending, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	var out pitiPayment
	if err := p.do(ctx, call{method: http.MethodPost, path: "/v1/payments/" + providerRef + "/check"}, &out); err != nil {
		return StatusPending, err
	}
	return pitiStatus(out.Status)
}

func pitiStatus(s string) (Status, error) {
	switch s {
	case "pending":
		return StatusPending, nil
	case "paid", "refunded": // a refunded payment was paid first
		return StatusPaid, nil
	case "expired":
		return StatusExpired, nil
	case "failed":
		return StatusFailed, nil
	}
	return StatusPending, fmt.Errorf("piti: unknown payment status %q", s)
}

// CancelCharge: Piti has no cancel for a pending payment; it expires at expires_at.
func (*Piti) CancelCharge(context.Context, string) error { return ErrUnsupported }

// Refund creates a refund: POST /v1/payments/{id}/refunds with Idempotency-Key (our refund id). A live QRIS
// refund stays pending until Piti's team has sent the money; the result is the status as answered, and the
// final state comes by the refund.succeeded or refund.failed notification, which this server only stores.
func (p *Piti) Refund(ctx context.Context, req RefundRequest) (RefundResult, error) {
	if !p.bound {
		return RefundResult{}, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	reason := strings.TrimSpace(req.Reason)
	if req.ProviderRef == "" || reason == "" || len([]rune(reason)) > pitiMaxRefundText || req.RefundID == uuid.Nil || req.Amount < 0 {
		return RefundResult{}, fmt.Errorf("%w: invalid refund request", ErrRejected)
	}
	body := map[string]any{"reason": reason}
	if req.Amount > 0 {
		body["amount"] = req.Amount
	}
	var out struct {
		ID     string `json:"id"`
		Amount int64  `json:"amount"`
		Status string `json:"status"`
	}
	if err := p.do(ctx, call{method: http.MethodPost, path: "/v1/payments/" + req.ProviderRef + "/refunds", body: body,
		idempotencyKey: req.RefundID.String(), retry429: true}, &out); err != nil {
		return RefundResult{}, err
	}
	switch st := RefundStatus(out.Status); st {
	case RefundPending, RefundSucceeded, RefundFailed:
		return RefundResult{ProviderRefundID: out.ID, Status: st, Amount: out.Amount}, nil
	}
	return RefundResult{}, fmt.Errorf("piti: unknown refund status %q", out.Status)
}

// QueryRefund lists the refunds of a payment (GET /v1/payments/{id}/refunds, oldest first,
// docs/research/piti-gateway.md section 5) and returns the one asked for.
func (p *Piti) QueryRefund(ctx context.Context, providerRef, providerRefundID string) (RefundResult, error) {
	if !p.bound {
		return RefundResult{}, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	var out struct {
		Data []struct {
			ID     string `json:"id"`
			Amount int64  `json:"amount"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := p.do(ctx, call{method: http.MethodGet, path: "/v1/payments/" + providerRef + "/refunds"}, &out); err != nil {
		return RefundResult{}, err
	}
	for _, r := range out.Data {
		if r.ID != providerRefundID {
			continue
		}
		switch st := RefundStatus(r.Status); st {
		case RefundPending, RefundSucceeded, RefundFailed:
			return RefundResult{ProviderRefundID: r.ID, Status: st, Amount: r.Amount}, nil
		}
		return RefundResult{}, fmt.Errorf("piti: unknown refund status %q", r.Status)
	}
	return RefundResult{}, fmt.Errorf("%w: refund %s not found", ErrRejected, providerRefundID)
}

// PitiKeyMode reads the mode a Piti key belongs to: "Mode is decided by the key: lbp_test_... (test, no real
// money) vs lbp_live_... (live)" (docs/research/piti-gateway.md section 4). ok is false for any other shape.
func PitiKeyMode(key string) (mode string, ok bool) {
	switch {
	case strings.HasPrefix(key, "lbp_test_") && len(key) > len("lbp_test_"):
		return "test", true
	case strings.HasPrefix(key, "lbp_live_") && len(key) > len("lbp_live_"):
		return "live", true
	}
	return "", false
}

// KeyMode is the mode of the key this instance holds ("test", "live" or "" when unknown).
func (p *Piti) KeyMode() string {
	m, _ := PitiKeyMode(p.apiKey)
	return m
}
