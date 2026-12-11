// Package pitifake is a small in-memory stand-in for the Piti API (https://pay.piti.id), for the adapter's
// tests, the integration tests and the dev mode PITI_FAKE=true, so the till and the e2e tests run without a real
// key. Request and answer shapes follow docs/research/piti-gateway.md and https://pay.piti.id/openapi.yaml; it
// implements only what the adapter calls. It is a test double, not a model of Piti's business rules: it holds no
// money and verifies nobody.
package pitifake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Server is the fake. Handler serves it; the exported fields are knobs for tests.
type Server struct {
	// APIKey is the only bearer key accepted ("" accepts any non-empty key).
	APIKey string
	Now    func() time.Time
	// Hook runs before routing; return true after writing a response to short-circuit (inject a 429, a 502, a timeout).
	Hook func(w http.ResponseWriter, r *http.Request) bool

	mu         sync.Mutex
	seq        int
	payments   map[string]*payment
	order      []string
	idem       map[string]string // idempotency scope -> payment/refund/merchant id
	idemBody   map[string]string
	merchants  map[string]*merchant
	merchOrder []string
	refunds    map[string][]*refund
	// WebhookURL is what GET /v1/webhooks returns ("" answers 404 no_webhook); WebhookTestStatus is what our endpoint
	// "answered" to POST /v1/webhooks/test (default 200); ReadOnlyKey makes every write answer 403 read_only_key.
	WebhookURL        string
	WebhookTestStatus int
	ReadOnlyKey       bool
	// PendingRefunds makes new refunds start pending (a live Piti refund is processed by hand); CompleteRefunds finishes them.
	PendingRefunds bool
	// Requests is the log of calls (method, path, Piti-Merchant header), for assertions.
	Requests []Request
}

// Request is one logged call.
type Request struct {
	Method, Path, Merchant, IdempotencyKey, Auth string
	Body                                         []byte
}

type payment struct {
	ID, Merchant, Reference, Status string
	Amount, Fee, Refunded           int64
	QR                              string
	Renewals                        int
	PaidAt                          *time.Time
	CreatedAt, ExpiresAt            time.Time
}

type refund struct {
	ID, PaymentID, Reason, Status string
	Amount                        int64
	CreatedAt                     time.Time
}

type merchant struct {
	ID, Kind, Name, Display, Status, Verification string
	NMID                                          string
	Agreement                                     string
	Verif                                         map[string]any
	Docs                                          []map[string]any
	Payout                                        map[string]any
	CreatedAt                                     time.Time
}

// New returns a fake that accepts the given API key.
func New(apiKey string) *Server {
	return &Server{APIKey: apiKey, Now: time.Now, payments: map[string]*payment{}, idem: map[string]string{}, idemBody: map[string]string{},
		merchants: map[string]*merchant{}, refunds: map[string][]*refund{}}
}

func (s *Server) id(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s_fake%06d", prefix, s.seq)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": msg}})
}

// Pay marks a pending payment paid, like POST /v1/payments/{id}/simulate. It returns the paid payment's id and merchant.
func (s *Server) Pay(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.payments[id]
	if p == nil || p.Status != "pending" {
		return false
	}
	now := s.Now().UTC()
	p.Status, p.PaidAt, p.Fee = "paid", &now, 0
	return true
}

// Payment returns a copy of one stored payment as the API shows it (nil when unknown).
func (s *Server) Payment(id string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.payments[id]; p != nil {
		return s.paymentJSON(p)
	}
	return nil
}

// CompleteRefunds marks every pending refund succeeded (what Piti does after it has sent the money).
func (s *Server) CompleteRefunds() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, list := range s.refunds {
		for _, rf := range list {
			if rf.Status == "pending" {
				rf.Status = "succeeded"
			}
		}
	}
}

// SetFee sets the fee a payment will be settled with (Piti's number; the fake never computes one).
func (s *Server) SetFee(id string, fee int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.payments[id]; p != nil {
		p.Fee = fee
	}
}

// AddMerchant registers a sub-merchant id so Piti-Merchant resolves it.
func (s *Server) AddMerchant(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.merchants[id] = &merchant{ID: id, Kind: "mandiri", Name: id, Display: id, Status: "sandbox", Verification: "draft", Agreement: "to_sign", CreatedAt: s.Now().UTC()}
	s.merchOrder = append(s.merchOrder, id)
}

// Calls returns a copy of the request log.
func (s *Server) Calls() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.Requests...)
}

func (s *Server) paymentJSON(p *payment) map[string]any {
	m := map[string]any{"id": p.ID, "object": "payment", "business_id": p.Merchant, "mode": "test", "reference": p.Reference,
		"method": "qris", "status": p.Status, "currency": "IDR", "amount": p.Amount, "fee": p.Fee, "total": p.Amount, "net": p.Amount - p.Fee,
		"fee_payer": "merchant", "refunded_amount": p.Refunded, "paid_late": false, "expires_at": p.ExpiresAt, "created_at": p.CreatedAt,
		"paid_at": p.PaidAt, "checkout_url": "https://pay.piti.id/pay/" + p.ID, "provider_ref": nil, "qris": nil}
	if p.Status == "pending" {
		m["qris"] = map[string]any{"content": p.QR, "expires_at": p.CreatedAt.Add(5 * time.Minute)}
	}
	return m
}

// Handler serves the fake API.
func (s *Server) Handler() http.Handler { return http.HandlerFunc(s.serve) }

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	s.mu.Lock()
	s.Requests = append(s.Requests, Request{Method: r.Method, Path: r.URL.Path, Merchant: r.Header.Get("Piti-Merchant"),
		IdempotencyKey: r.Header.Get("Idempotency-Key"), Auth: r.Header.Get("Authorization"), Body: body})
	hook := s.Hook
	s.mu.Unlock()
	if hook != nil && hook(w, r) {
		return
	}
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if key == "" || (s.APIKey != "" && key != s.APIKey) {
		fail(w, http.StatusUnauthorized, "unauthorized", "Key tidak valid.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := r.Header.Get("Piti-Merchant"); m != "" {
		if _, ok := s.merchants[m]; !ok {
			fail(w, http.StatusNotFound, "not_found", "Merchant tidak ditemukan.")
			return
		}
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // v1 payments {id} action
	if len(parts) < 2 || parts[0] != "v1" {
		fail(w, http.StatusNotFound, "not_found", "Tidak ada.")
		return
	}
	switch parts[1] {
	case "payments":
		s.payments_(w, r, parts[2:], body)
	case "merchants":
		s.merchants_(w, r, parts[2:], body)
	case "settlements":
		s.settlements_(w, r, parts[2:])
	case "webhooks":
		if len(parts) == 2 && r.Method == http.MethodGet {
			if s.WebhookURL == "" {
				fail(w, http.StatusNotFound, "no_webhook", "Webhook belum diatur.")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": "wh_fake", "object": "webhook", "url": s.WebhookURL, "kind": "standard"})
			return
		}
		if len(parts) == 3 && parts[2] == "test" && r.Method == http.MethodPost {
			if s.ReadOnlyKey {
				fail(w, http.StatusForbidden, "read_only_key", "Kunci hanya-baca.")
				return
			}
			if s.WebhookURL == "" {
				fail(w, http.StatusConflict, "no_webhook", "Webhook belum diatur.")
				return
			}
			code := s.WebhookTestStatus
			if code == 0 {
				code = http.StatusOK
			}
			writeJSON(w, http.StatusCreated, map[string]any{"id": "evt_fake", "object": "event", "type": "webhook.test", "delivery": map[string]any{"last_status_code": code}})
			return
		}
		fail(w, http.StatusNotFound, "not_found", "Tidak ada.")
	default:
		fail(w, http.StatusNotFound, "not_found", "Tidak ada.")
	}
}

func (s *Server) replay(w http.ResponseWriter, r *http.Request, body []byte) (string, bool) {
	k := r.Header.Get("Idempotency-Key")
	if k == "" {
		fail(w, http.StatusBadRequest, "idempotency_key_required", "Idempotency-Key wajib.")
		return "", true
	}
	scope := r.Method + " " + r.URL.Path + " " + r.Header.Get("Piti-Merchant") + " " + k
	if prev, ok := s.idem[scope]; ok {
		if s.idemBody[scope] != string(body) {
			fail(w, http.StatusUnprocessableEntity, "idempotency_mismatch", "Kunci dipakai dengan isi lain.")
			return "", true
		}
		w.Header().Set("Idempotent-Replayed", "true")
		return prev, true
	}
	return scope, false
}

func (s *Server) payments_(w http.ResponseWriter, r *http.Request, rest []string, body []byte) {
	switch {
	case len(rest) == 0 && r.Method == http.MethodPost:
		scope, done := s.replay(w, r, body)
		if done {
			if scope != "" {
				writeJSON(w, http.StatusCreated, s.paymentJSON(s.payments[scope]))
			}
			return
		}
		var in struct {
			Amount    int64  `json:"amount"`
			Reference string `json:"reference"`
			Method    string `json:"method"`
			ExpiresIn int    `json:"expires_in"`
		}
		if err := json.Unmarshal(body, &in); err != nil || in.Reference == "" || len(in.Reference) > 64 {
			fail(w, http.StatusBadRequest, "invalid_request", "Isi tidak valid.")
			return
		}
		if in.Amount < 1000 || in.Amount > 10_000_000 {
			fail(w, http.StatusBadRequest, "invalid_amount", "Nominal QRIS 1.000 sampai 10.000.000.")
			return
		}
		now := s.Now().UTC()
		exp := in.ExpiresIn
		if exp == 0 {
			exp = 86400
		}
		p := &payment{ID: s.id("pay"), Merchant: r.Header.Get("Piti-Merchant"), Reference: in.Reference, Status: "pending", Amount: in.Amount,
			CreatedAt: now, ExpiresAt: now.Add(time.Duration(exp) * time.Second)}
		p.QR = "FAKE-PITI-QRIS|" + p.ID + "|" + strconv.FormatInt(in.Amount, 10)
		s.payments[p.ID] = p
		s.order = append(s.order, p.ID)
		s.idem[scope], s.idemBody[scope] = p.ID, string(body)
		writeJSON(w, http.StatusCreated, s.paymentJSON(p))
	case len(rest) == 0 && r.Method == http.MethodGet:
		s.listPayments(w, r)
	case len(rest) >= 1:
		p := s.payments[rest[0]]
		if p == nil || p.Merchant != r.Header.Get("Piti-Merchant") {
			fail(w, http.StatusNotFound, "not_found", "Pembayaran tidak ditemukan.")
			return
		}
		switch {
		case len(rest) == 1 && r.Method == http.MethodGet, len(rest) == 2 && rest[1] == "check" && r.Method == http.MethodPost:
			writeJSON(w, http.StatusOK, s.paymentJSON(p))
		case len(rest) == 2 && rest[1] == "qris" && r.Method == http.MethodPost:
			if p.Status != "pending" {
				fail(w, http.StatusConflict, "not_payable", "Tidak bisa dibayar.")
				return
			}
			p.Renewals++
			p.QR = "FAKE-PITI-QRIS|" + p.ID + "|" + strconv.FormatInt(p.Amount, 10) + "|r" + strconv.Itoa(p.Renewals)
			p.CreatedAt = s.Now().UTC() // the QR lives five minutes from now
			writeJSON(w, http.StatusOK, s.paymentJSON(p))
		case len(rest) == 2 && rest[1] == "simulate" && r.Method == http.MethodPost:
			if p.Status != "pending" {
				fail(w, http.StatusConflict, "not_payable", "Tidak bisa dibayar.")
				return
			}
			now := s.Now().UTC()
			p.Status, p.PaidAt = "paid", &now
			writeJSON(w, http.StatusOK, s.paymentJSON(p))
		case len(rest) == 2 && rest[1] == "refunds" && r.Method == http.MethodPost:
			s.refund(w, r, p, body)
		case len(rest) == 2 && rest[1] == "refunds" && r.Method == http.MethodGet:
			data := []map[string]any{}
			for _, rf := range s.refunds[p.ID] {
				data = append(data, refundJSON(rf))
			}
			writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data, "has_more": false})
		default:
			fail(w, http.StatusNotFound, "not_found", "Tidak ada.")
		}
	default:
		fail(w, http.StatusNotFound, "not_found", "Tidak ada.")
	}
}

func (s *Server) refund(w http.ResponseWriter, r *http.Request, p *payment, body []byte) {
	scope, done := s.replay(w, r, body)
	if done {
		if scope != "" {
			for _, rf := range s.refunds[p.ID] {
				if rf.ID == scope {
					writeJSON(w, http.StatusCreated, refundJSON(rf))
					return
				}
			}
		}
		return
	}
	var in struct {
		Amount int64  `json:"amount"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Reason == "" {
		fail(w, http.StatusBadRequest, "invalid_request", "reason wajib.")
		return
	}
	if p.Status != "paid" {
		fail(w, http.StatusConflict, "not_refundable", "Belum lunas.")
		return
	}
	if in.Amount == 0 {
		in.Amount = p.Amount - p.Refunded
	}
	if in.Amount < 1 || in.Amount > p.Amount-p.Refunded {
		fail(w, http.StatusUnprocessableEntity, "invalid_amount", "Nominal melebihi sisa.")
		return
	}
	status := "succeeded"
	if s.PendingRefunds {
		status = "pending"
	}
	p.Refunded += in.Amount
	rf := &refund{ID: s.id("rf"), PaymentID: p.ID, Reason: in.Reason, Status: status, Amount: in.Amount, CreatedAt: s.Now().UTC()}
	s.refunds[p.ID] = append(s.refunds[p.ID], rf)
	s.idem[scope], s.idemBody[scope] = rf.ID, string(body)
	writeJSON(w, http.StatusCreated, refundJSON(rf))
}

func refundJSON(r *refund) map[string]any {
	return map[string]any{"id": r.ID, "object": "refund", "payment_id": r.PaymentID, "mode": "test", "currency": "IDR", "amount": r.Amount,
		"reason": r.Reason, "status": r.Status, "created_at": r.CreatedAt, "completed_at": r.CreatedAt}
}

func (s *Server) listPayments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var data []map[string]any
	ids := append([]string(nil), s.order...)
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	for _, id := range ids {
		p := s.payments[id]
		if p.Merchant != r.Header.Get("Piti-Merchant") || (q.Get("status") != "" && p.Status != q.Get("status")) {
			continue
		}
		if g := q.Get("paid_gte"); g != "" {
			t, err := time.Parse(time.RFC3339, g)
			if err != nil || p.PaidAt == nil || p.PaidAt.Before(t) {
				continue
			}
		}
		if l := q.Get("paid_lt"); l != "" {
			t, err := time.Parse(time.RFC3339, l)
			if err != nil || p.PaidAt == nil || !p.PaidAt.Before(t) {
				continue
			}
		}
		data = append(data, s.paymentJSON(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data, "has_more": false})
}

// settlements_ serves one paid settlement holding every paid payment of the merchant. Fees are the numbers set with SetFee
// (negative in the API, as Piti has them).
func (s *Server) settlements_(w http.ResponseWriter, r *http.Request, rest []string) {
	m := r.Header.Get("Piti-Merchant")
	switch {
	case len(rest) == 0:
		day := s.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "has_more": false, "data": []map[string]any{
			{"id": "stl_fake", "object": "settlement", "status": "paid", "settle_date": day, "mode": "test"}}})
	case len(rest) == 2 && rest[1] == "payments":
		var data []map[string]any
		for _, id := range s.order {
			if p := s.payments[id]; p.Merchant == m && p.Status == "paid" {
				data = append(data, map[string]any{"object": "settlement_payment", "payment_id": p.ID, "reference": p.Reference, "method": "qris",
					"amount": p.Amount, "fee": -p.Fee, "refunded": -p.Refunded, "net": p.Amount - p.Fee - p.Refunded, "currency": "IDR"})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data, "has_more": false})
	default:
		fail(w, http.StatusNotFound, "not_found", "Tidak ada.")
	}
}

// SetMerchant changes a sub-merchant the way Piti's team does: status (sandbox, live, suspended), verification
// (draft, in_review, approved, rejected) and agreement (to_sign, signed). Empty arguments are left as they are.
func (s *Server) SetMerchant(id, status, verification, agreement string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.merchants[id]
	if m == nil {
		return
	}
	if status != "" {
		m.Status = status
	}
	if verification != "" {
		m.Verification = verification
	}
	if agreement != "" {
		m.Agreement = agreement
	}
}
