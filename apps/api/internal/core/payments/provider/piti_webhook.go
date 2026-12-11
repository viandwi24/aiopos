package provider

// Piti webhooks (docs/research/piti-gateway.md section 6, https://docs.piti.id/id/webhooks/):
// header LayerbeatPay-Signature "t=<unix>,v1=<hex>", v1 = HMAC-SHA256(secret, t + "." + raw body) in lowercase
// hex, reject when t is more than 5 minutes from the server clock, compare in constant time. Body:
// {"id":"evt_...","object":"event","type":"payment.paid","mode":"test","created_at":"...","data":{payment}}.
// Delivery is at least once, so the event id is the inbox key.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// PitiSignatureHeader carries the signature of a Piti notification.
const PitiSignatureHeader = "LayerbeatPay-Signature"

// PitiTolerance is how far a signed timestamp may be from our clock: "reject if t differs more than 5 minutes".
const PitiTolerance = 5 * time.Minute

// Event types we act on. Every other verified type is acknowledged and ignored ("Ignore unknown types").
const (
	pitiEventPaid    = "payment.paid"
	pitiEventExpired = "payment.expired"
)

type pitiEvent struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	BusinessID string          `json:"business_id"`
	CreatedAt  time.Time       `json:"created_at"`
	Data       json.RawMessage `json:"data"`
}

// ParseWebhook verifies the signature with the secret of this instance and decodes the event. A template
// instance without a secret refuses everything (ErrSignature).
func (p *Piti) ParseWebhook(h http.Header, body []byte) (WebhookEvent, error) {
	if len(p.secret) == 0 {
		return WebhookEvent{}, fmt.Errorf("%w: no secret configured", ErrSignature)
	}
	if err := p.verify(h.Get(PitiSignatureHeader), body); err != nil {
		return WebhookEvent{}, err
	}
	var ev pitiEvent
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" || ev.Type == "" {
		return WebhookEvent{}, fmt.Errorf("%w: not a piti event", ErrMalformed)
	}
	out := WebhookEvent{EventID: ev.ID, OccurredAt: ev.CreatedAt.UTC()}
	if ev.Type != pitiEventPaid && ev.Type != pitiEventExpired {
		out.Ignored = true
		if strings.HasPrefix(ev.Type, "merchant.") {
			// merchant.verification.approved|rejected, merchant.agreement.signed, merchant.live: "Every event carries
			// business_id, which names the merchant" (https://pay.piti.id/openapi.yaml). The body only says which
			// merchant changed; the new state is read from Piti (GET /v1/merchants/{id}), never taken from the event.
			var m struct {
				ID         string `json:"id"`
				BusinessID string `json:"business_id"`
			}
			_ = json.Unmarshal(ev.Data, &m)
			switch {
			case strings.HasPrefix(m.BusinessID, "mch_"):
				out.MerchantEvent = m.BusinessID
			case strings.HasPrefix(m.ID, "mch_"):
				out.MerchantEvent = m.ID
			case strings.HasPrefix(ev.BusinessID, "mch_"):
				out.MerchantEvent = ev.BusinessID
			}
		}
		return out, nil
	}
	var pay pitiPayment
	if err := json.Unmarshal(ev.Data, &pay); err != nil || pay.ID == "" {
		return WebhookEvent{}, fmt.Errorf("%w: event without a payment", ErrMalformed)
	}
	out.ProviderRef, out.MerchantID, out.Reference = pay.ID, pay.BusinessID, pay.Reference
	if ev.Type == pitiEventPaid {
		if pay.Amount <= 0 {
			return WebhookEvent{}, fmt.Errorf("%w: paid event without an amount", ErrMalformed)
		}
		out.Status, out.Amount = StatusPaid, pay.Amount
		if pay.PaidAt != nil {
			out.OccurredAt = pay.PaidAt.UTC()
		}
	} else {
		out.Status = StatusExpired
	}
	return out, nil
}

// verify checks "t=..,v1=.." (one or more v1 values are accepted: a rotated secret may sign twice).
func (p *Piti) verify(header string, body []byte) error {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return fmt.Errorf("%w: missing or malformed header", ErrSignature)
	}
	diff := p.now().Sub(time.Unix(sec, 0))
	if diff > PitiTolerance || diff < -PitiTolerance {
		return fmt.Errorf("%w: timestamp outside tolerance", ErrSignature)
	}
	want := p.sign(ts, body)
	for _, s := range sigs {
		got, err := hex.DecodeString(s)
		if err == nil && hmac.Equal(got, want) {
			return nil
		}
	}
	return fmt.Errorf("%w: mismatch", ErrSignature)
}

func (p *Piti) sign(ts string, body []byte) []byte {
	h := hmac.New(sha256.New, p.secret)
	h.Write([]byte(ts))
	h.Write([]byte("."))
	h.Write(body)
	return h.Sum(nil)
}

// SignWebhook returns the header value for body at time t: for the dev simulator, the dev fake and tests.
func (p *Piti) SignWebhook(body []byte, t time.Time) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	return "t=" + ts + ",v1=" + hex.EncodeToString(p.sign(ts, body))
}

// SimulateNotification implements Simulable for the dev simulator (POST /v1/payments/mock/simulate): it builds
// a Piti-shaped, signed event. Piti has no failed event (a failed payment is one whose QR could not be made),
// so only paid and expired can be simulated. Only a bound instance knows the merchant of the event.
func (p *Piti) SimulateNotification(ev SimulatedEvent) (http.Header, []byte, error) {
	if len(p.secret) == 0 {
		return nil, nil, errors.New("piti: no webhook secret to sign with")
	}
	typ, status := pitiEventPaid, "paid"
	switch ev.Status {
	case StatusPaid:
	case StatusExpired:
		typ, status = pitiEventExpired, "expired"
	default:
		return nil, nil, fmt.Errorf("%w: piti has no %q event", ErrUnsupported, ev.Status)
	}
	data := map[string]any{"id": ev.ProviderRef, "object": "payment", "business_id": p.merchant, "mode": "test", "status": status,
		"amount": ev.Amount, "fee": ev.Fee, "net": ev.Amount - ev.Fee, "paid_late": false}
	if ev.Status == StatusPaid {
		data["paid_at"] = ev.OccurredAt.UTC().Format(time.RFC3339)
	}
	body, err := json.Marshal(map[string]any{"id": ev.EventID, "object": "event", "type": typ, "mode": "test",
		"created_at": ev.OccurredAt.UTC().Format(time.RFC3339), "data": data})
	if err != nil {
		return nil, nil, err
	}
	signed := ev.SignedAt
	if signed.IsZero() {
		signed = p.now()
	}
	h := http.Header{}
	h.Set(PitiSignatureHeader, p.SignWebhook(body, signed))
	h.Set("Content-Type", "application/json")
	return h, body, nil
}
