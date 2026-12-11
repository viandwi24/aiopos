package provider

// Piti Multi-Merchant onboarding and the own-keys connection test. Source: docs/research/piti-gateway.md
// sections 1 and 9 and https://pay.piti.id/openapi.yaml (read 2026-12-11): the parent key WITHOUT Piti-Merchant
// calls POST /v1/merchants, GET /v1/merchants[/{id}], GET|PATCH /v1/merchants/{id}/verification,
// POST /v1/merchants/{id}/verification/documents?kind= (raw bytes, X-Filename, PDF/JPEG/PNG, 5 MB, akta 15 MB),
// PUT /v1/merchants/{id}/payout-account, POST /v1/merchants/{id}/verification/submit and
// POST /v1/merchants/{id}/agreement/sign-link. The list has no total and no pagination parameters: the number of
// sub-merchants is the length of the list.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

// PitiMaxSubMerchants is "Max 100 sub-merchants per business" (docs, Multi-Merchant).
const PitiMaxSubMerchants = 100

// Document limits from the docs: PDF, JPEG or PNG, at most 5 MB, the akta at most 15 MB.
const (
	PitiDocMaxBytes     = 5 << 20
	PitiDocAktaMaxBytes = 15 << 20
)

var pitiIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// PitiMerchant is the Merchant object (only the fields we read).
type PitiMerchant struct {
	ID                 string    `json:"id"`
	ParentID           string    `json:"parent_id"`
	Kind               string    `json:"kind"` // cabang | mandiri
	Name               string    `json:"name"`
	DisplayName        string    `json:"display_name"`
	Status             string    `json:"status"`              // sandbox | live | suspended
	VerificationStatus string    `json:"verification_status"` // draft | submitted | approved | rejected
	NMID               *string   `json:"nmid"`
	CreatedAt          time.Time `json:"created_at"`
	Agreement          *struct {
		Number        string     `json:"number"`
		Status        string     `json:"status"` // parent_to_sign | to_sign | signed
		SignedAt      *time.Time `json:"signed_at"`
		LinkSentAt    *time.Time `json:"link_sent_at"`
		LinkExpiresAt *time.Time `json:"link_expires_at"`
	} `json:"agreement"`
}

// PitiVerification is the MerchantVerification object.
type PitiVerification struct {
	MerchantID   string   `json:"merchant_id"`
	Status       string   `json:"status"`
	BusinessType *string  `json:"business_type"`
	Missing      []string `json:"missing"`
	Steps        []struct {
		Key      string   `json:"key"`
		Title    string   `json:"title"`
		Complete bool     `json:"complete"`
		Missing  []string `json:"missing"`
		FixNote  *string  `json:"fix_note"`
	} `json:"steps"`
	Documents []struct {
		ID          string    `json:"id"`
		Kind        string    `json:"kind"`
		Filename    string    `json:"filename"`
		ContentType string    `json:"content_type"`
		Size        int64     `json:"size"`
		CreatedAt   time.Time `json:"created_at"`
	} `json:"documents"`
	PayoutAccount *struct {
		Bank          string  `json:"bank"`
		BankName      string  `json:"bank_name"`
		AccountNumber string  `json:"account_number"` // masked by Piti
		HolderName    string  `json:"holder_name"`
		Status        string  `json:"status"` // pending | verified | rejected
		Note          *string `json:"note"`
	} `json:"payout_account"`
	SubmittedAt *time.Time `json:"submitted_at"`
	ReviewedAt  *time.Time `json:"reviewed_at"`
	ReviewNote  *string    `json:"review_note"`
	ReviewItems []struct {
		Step string `json:"step"`
		Note string `json:"note"`
	} `json:"review_items"`
}

// PitiNewMerchant creates a sub-merchant. Owner is required for kind mandiri and refused for cabang.
type PitiNewMerchant struct {
	Kind, Name, DisplayName string
	OwnerName, OwnerEmail   string
}

// PitiMerchants calls the Multi-Merchant API with the platform key.
type PitiMerchants struct{ p *Piti }

// Merchants returns the onboarding client; only the platform instance (PitiCode with a key) has one.
func (p *Piti) Merchants() (*PitiMerchants, error) {
	if p == nil || p.code != PitiCode || p.apiKey == "" {
		return nil, fmt.Errorf("%w: no platform key", ErrNotConfigured)
	}
	t := *p
	t.merchant = "" // the parent's own key, never acting as a sub-merchant
	return &PitiMerchants{p: &t}, nil
}

func checkPitiID(id string) error {
	if !pitiIDPattern.MatchString(id) {
		return errors.New("piti: invalid id")
	}
	return nil
}

// Create makes the sub-merchant; idemKey (header Idempotency-Key, required) makes a retry safe.
func (m *PitiMerchants) Create(ctx context.Context, idemKey string, in PitiNewMerchant) (PitiMerchant, error) {
	body := map[string]any{"kind": in.Kind, "name": in.Name}
	if in.DisplayName != "" {
		body["display_name"] = in.DisplayName
	}
	if in.Kind == "mandiri" {
		body["owner"] = map[string]string{"name": in.OwnerName, "email": in.OwnerEmail}
	}
	var out PitiMerchant
	err := m.p.do(ctx, call{method: http.MethodPost, path: "/v1/merchants", body: body, idempotencyKey: idemKey, retry429: true}, &out)
	return out, err
}

// Get reads one merchant, with its agreement.
func (m *PitiMerchants) Get(ctx context.Context, id string) (PitiMerchant, error) {
	var out PitiMerchant
	if err := checkPitiID(id); err != nil {
		return out, err
	}
	err := m.p.do(ctx, call{method: http.MethodGet, path: "/v1/merchants/" + id}, &out)
	return out, err
}

// Count is the number of sub-merchants of the platform account (the list has no total field).
func (m *PitiMerchants) Count(ctx context.Context) (int, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := m.p.do(ctx, call{method: http.MethodGet, path: "/v1/merchants"}, &out); err != nil {
		return 0, err
	}
	return len(out.Data), nil
}

// Verification reads the verification state.
func (m *PitiMerchants) Verification(ctx context.Context, id string) (PitiVerification, error) {
	var out PitiVerification
	if err := checkPitiID(id); err != nil {
		return out, err
	}
	err := m.p.do(ctx, call{method: http.MethodGet, path: "/v1/merchants/" + id + "/verification"}, &out)
	return out, err
}

// PatchVerification sends the fields that are set (the caller whitelists them).
func (m *PitiMerchants) PatchVerification(ctx context.Context, id string, fields map[string]any) (PitiVerification, error) {
	var out PitiVerification
	if err := checkPitiID(id); err != nil {
		return out, err
	}
	err := m.p.do(ctx, call{method: http.MethodPatch, path: "/v1/merchants/" + id + "/verification", body: fields}, &out)
	return out, err
}

// UploadDocument sends one KYC document as raw bytes: query kind, optional header X-Filename (URL-encoded).
func (m *PitiMerchants) UploadDocument(ctx context.Context, id, kind, filename, contentType string, data []byte) (PitiVerification, error) {
	var out PitiVerification
	if err := checkPitiID(id); err != nil {
		return out, err
	}
	h := http.Header{}
	if filename != "" {
		h.Set("X-Filename", url.PathEscape(filename))
	}
	err := m.p.do(ctx, call{method: http.MethodPost, path: "/v1/merchants/" + id + "/verification/documents",
		query: url.Values{"kind": {kind}}, raw: data, contentType: contentType, header: h}, &out)
	return out, err
}

// SetPayoutAccount sets the bank account the money is paid out to.
func (m *PitiMerchants) SetPayoutAccount(ctx context.Context, id, bank, accountNumber, holder string) (PitiVerification, error) {
	var out PitiVerification
	if err := checkPitiID(id); err != nil {
		return out, err
	}
	err := m.p.do(ctx, call{method: http.MethodPut, path: "/v1/merchants/" + id + "/payout-account",
		body: map[string]string{"bank": bank, "account_number": accountNumber, "holder_name": holder}}, &out)
	return out, err
}

// Submit sends the verification to Piti's team ("Tim kami memeriksanya seperti bisnis lain").
func (m *PitiMerchants) Submit(ctx context.Context, id string) (PitiVerification, error) {
	var out PitiVerification
	if err := checkPitiID(id); err != nil {
		return out, err
	}
	err := m.p.do(ctx, call{method: http.MethodPost, path: "/v1/merchants/" + id + "/verification/submit"}, &out)
	return out, err
}

// SignLink asks Piti to email the agreement (PKS) signing link to name and email (both optional: the owner on
// file is used when empty) and returns the merchant with its agreement.
func (m *PitiMerchants) SignLink(ctx context.Context, id, name, email string) (PitiMerchant, error) {
	var out PitiMerchant
	if err := checkPitiID(id); err != nil {
		return out, err
	}
	body := map[string]string{}
	if name != "" {
		body["name"] = name
	}
	if email != "" {
		body["email"] = email
	}
	err := m.p.do(ctx, call{method: http.MethodPost, path: "/v1/merchants/" + id + "/agreement/sign-link", body: body}, &out)
	return out, err
}

// PitiWebhookInfo is what GET /v1/webhooks says about the key's app and mode.
type PitiWebhookInfo struct {
	URL string `json:"url"`
}

// WebhookTestResult is what Piti's test delivery got from our endpoint.
type WebhookTestResult struct {
	StatusCode int // what our endpoint answered (200 means the signature verified with the stored secret)
}

// TestWebhook sends a signed webhook.test event to the URL set for the key (POST /v1/webhooks/test,
// https://pay.piti.id/openapi.yaml: 201 with the Event whose delivery.last_status_code is what our server answered;
// 409 no_webhook when no URL is set; 403 read_only_key for a read-only key, which also makes this the write probe).
func (p *Piti) TestWebhook(ctx context.Context) (WebhookTestResult, error) {
	var out struct {
		Delivery struct {
			LastStatusCode int `json:"last_status_code"`
		} `json:"delivery"`
	}
	if !p.bound {
		return WebhookTestResult{}, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	if err := p.do(ctx, call{method: http.MethodPost, path: "/v1/webhooks/test", body: map[string]any{}}, &out); err != nil {
		return WebhookTestResult{}, err
	}
	return WebhookTestResult{StatusCode: out.Delivery.LastStatusCode}, nil
}

// TestConnection checks that a bound instance's key works: GET /v1/webhooks answers 200 with the endpoint,
// or 404 no_webhook when none is set (the key is fine then). 401 and 403 are returned as errors wrapping
// ErrNotConfigured. The URL is empty when no webhook is set.
func (p *Piti) TestConnection(ctx context.Context) (PitiWebhookInfo, error) {
	var out PitiWebhookInfo
	if !p.bound {
		return out, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	err := p.do(ctx, call{method: http.MethodGet, path: "/v1/webhooks"}, &out)
	var pe *PitiError
	if errors.As(err, &pe) && pe.Status == http.StatusNotFound && pe.Code == "no_webhook" {
		return PitiWebhookInfo{}, nil
	}
	return out, err
}
