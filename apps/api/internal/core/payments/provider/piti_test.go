package provider_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/provider/pitifake"
)

const (
	testKey    = "lbp_test_unittestkey"
	testSecret = "whsec_unit-test-secret-0123456789"
)

type pitiRig struct {
	fake *pitifake.Server
	srv  *httptest.Server
	base *provider.Piti
	p    provider.Provider
	now  time.Time
}

func newRig(t *testing.T) *pitiRig {
	t.Helper()
	r := &pitiRig{fake: pitifake.New(testKey), now: time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)}
	r.fake.Now = func() time.Time { return r.now }
	r.fake.AddMerchant("mch_a")
	r.srv = httptest.NewServer(r.fake.Handler())
	t.Cleanup(r.srv.Close)
	r.base = provider.NewPiti(provider.PitiConfig{Code: provider.PitiCode, BaseURL: r.srv.URL, APIKey: testKey, WebhookSecret: testSecret, Now: func() time.Time { return r.now }})
	p, err := r.base.ForAccount(provider.Account{MerchantRef: "mch_a"})
	if err != nil {
		t.Fatal(err)
	}
	r.p = p
	return r
}

func (r *pitiRig) charge(t *testing.T, id uuid.UUID, amount int64) (provider.Charge, error) {
	return r.p.CreateCharge(context.Background(), provider.ChargeRequest{IntentID: id, Amount: amount, ExpiresAt: r.now.Add(15 * time.Minute)})
}

func TestPitiUnboundRefusesToCharge(t *testing.T) {
	r := newRig(t)
	_, err := r.base.CreateCharge(context.Background(), provider.ChargeRequest{IntentID: uuid.New(), Amount: 5000, ExpiresAt: r.now.Add(time.Hour)})
	if !errors.Is(err, provider.ErrNotConfigured) || provider.Classify(err) != provider.OutcomeFailed {
		t.Fatalf("template must refuse: %v", err)
	}
	if _, err := r.base.ForAccount(provider.Account{}); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("no merchant: %v", err)
	}
	own := provider.NewPiti(provider.PitiConfig{Code: provider.PitiOwnCode, BaseURL: r.srv.URL})
	if _, err := own.ForAccount(provider.Account{}); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("no own key: %v", err)
	}
}

func TestPitiCreateChargeAndIdempotentReplay(t *testing.T) {
	r := newRig(t)
	id := uuid.New()
	ch, err := r.charge(t, id, 25_000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ch.ProviderRef, "pay_") || !strings.HasPrefix(ch.QRPayload, "FAKE-PITI-QRIS") {
		t.Fatalf("charge = %+v", ch)
	}
	again, err := r.charge(t, id, 25_000)
	if err != nil || again.ProviderRef != ch.ProviderRef {
		t.Fatalf("replay must return the same payment: %+v %v", again, err)
	}
	calls := r.fake.Calls()
	last := calls[len(calls)-1]
	if last.Merchant != "mch_a" || last.IdempotencyKey != id.String() || last.Auth != "Bearer "+testKey {
		t.Fatalf("headers = %+v", last)
	}
	if !strings.Contains(string(last.Body), `"reference":"`+id.String()+`"`) || !strings.Contains(string(last.Body), `"method":"qris"`) {
		t.Fatalf("body = %s", last.Body)
	}
	if _, ok := any(r.p).(provider.RefDeriver); ok {
		t.Fatal("piti ids are not derivable: it must not be a RefDeriver")
	}
	if c := r.p.Capabilities(); c.Cancel || c.CancelTombstone || !c.Refund || !c.QRISDynamic {
		t.Fatalf("capabilities = %+v", c)
	}
	if err := r.p.CancelCharge(context.Background(), ch.ProviderRef); !errors.Is(err, provider.ErrUnsupported) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestPitiAmountLimitsRefusedBeforeSending(t *testing.T) {
	r := newRig(t)
	for _, amt := range []int64{999, 10_000_001} {
		_, err := r.charge(t, uuid.New(), amt)
		if !errors.Is(err, provider.ErrRejected) {
			t.Fatalf("amount %d: %v", amt, err)
		}
	}
	if n := len(r.fake.Calls()); n != 0 {
		t.Fatalf("out-of-range amounts must not be sent, saw %d calls", n)
	}
}

func TestPitiErrorMapping(t *testing.T) {
	r := newRig(t)
	cases := []struct {
		status  int
		code    string
		want    error
		outcome provider.Outcome
	}{
		{401, "unauthorized", provider.ErrNotConfigured, provider.OutcomeFailed},
		{403, "live_not_enabled", provider.ErrNotConfigured, provider.OutcomeFailed},
		{422, "method_unavailable", provider.ErrRejected, provider.OutcomeFailed},
		{400, "invalid_amount", provider.ErrRejected, provider.OutcomeFailed},
		{502, "payment_unavailable", provider.ErrRejected, provider.OutcomeFailed},
		{409, "idempotency_in_progress", nil, provider.OutcomeUnknown},
		{500, "internal_error", nil, provider.OutcomeUnknown},
	}
	var cur struct {
		status int
		code   string
	}
	r.fake.Hook = func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(cur.status)
		_, _ = w.Write([]byte(`{"error":{"code":"` + cur.code + `","message":"x"}}`))
		return true
	}
	for _, c := range cases {
		cur.status, cur.code = c.status, c.code
		_, err := r.charge(t, uuid.New(), 5000)
		if err == nil {
			t.Fatalf("%d: no error", c.status)
		}
		if c.want != nil && !errors.Is(err, c.want) {
			t.Fatalf("%d %s: %v is not %v", c.status, c.code, err, c.want)
		}
		if got := provider.Classify(err); got != c.outcome {
			t.Fatalf("%d %s: outcome %v, want %v", c.status, c.code, got, c.outcome)
		}
		var pe *provider.PitiError
		if !errors.As(err, &pe) || pe.Code != c.code {
			t.Fatalf("%d: no PitiError: %v", c.status, err)
		}
	}
}

func TestPitiTimeoutIsUnknown(t *testing.T) {
	r := newRig(t)
	r.fake.Hook = func(_ http.ResponseWriter, req *http.Request) bool {
		<-req.Context().Done()
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := r.p.CreateCharge(ctx, provider.ChargeRequest{IntentID: uuid.New(), Amount: 5000, ExpiresAt: r.now.Add(time.Hour)})
	if err == nil || provider.Classify(err) != provider.OutcomeUnknown {
		t.Fatalf("timeout must be unknown, got %v", err)
	}
}

func TestPitiRateLimitRetriesOnceAfterRetryAfter(t *testing.T) {
	r := newRig(t)
	var hits atomic.Int32
	r.fake.Hook = func(w http.ResponseWriter, _ *http.Request) bool {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"pelan"}}`))
			return true
		}
		return false
	}
	start := time.Now()
	if _, err := r.charge(t, uuid.New(), 5000); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 || time.Since(start) < 900*time.Millisecond {
		t.Fatalf("expected one retry after Retry-After, hits=%d elapsed=%v", hits.Load(), time.Since(start))
	}
	// A long Retry-After is not waited for: a definite failure (nothing was made), the fallback may run.
	r.fake.Hook = func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"pelan"}}`))
		return true
	}
	_, err := r.charge(t, uuid.New(), 5000)
	var pe *provider.PitiError
	if !errors.Is(err, provider.ErrRejected) || !errors.As(err, &pe) || pe.RetryAfter != 30*time.Second {
		t.Fatalf("long retry-after: %v", err)
	}
}

func TestPitiQueryStatusAndSimulateRoundTrip(t *testing.T) {
	r := newRig(t)
	ch, _ := r.charge(t, uuid.New(), 12_000)
	st, err := r.p.QueryStatus(context.Background(), ch.ProviderRef)
	if err != nil || st != provider.StatusPending {
		t.Fatalf("pending: %v %v", st, err)
	}
	r.fake.Pay(ch.ProviderRef)
	if st, err = r.p.QueryStatus(context.Background(), ch.ProviderRef); err != nil || st != provider.StatusPaid {
		t.Fatalf("paid: %v %v", st, err)
	}
	if _, err := r.p.QueryStatus(context.Background(), "pay_unknown"); err == nil {
		t.Fatal("unknown payment must fail")
	}
}

func TestPitiRefund(t *testing.T) {
	r := newRig(t)
	ch, _ := r.charge(t, uuid.New(), 50_000)
	rf := r.p.(provider.Refunder)
	rid := uuid.New()
	if _, err := rf.Refund(context.Background(), provider.RefundRequest{ProviderRef: ch.ProviderRef, RefundID: rid, Amount: 10_000, Reason: "x"}); err == nil {
		t.Fatal("refund of an unpaid payment must fail")
	}
	r.fake.Pay(ch.ProviderRef)
	res, err := rf.Refund(context.Background(), provider.RefundRequest{ProviderRef: ch.ProviderRef, RefundID: rid, Amount: 10_000, Reason: "salah pesan"})
	if err != nil || res.Status != provider.RefundSucceeded || res.Amount != 10_000 || !strings.HasPrefix(res.ProviderRefundID, "rf_") {
		t.Fatalf("refund = %+v %v", res, err)
	}
	again, err := rf.Refund(context.Background(), provider.RefundRequest{ProviderRef: ch.ProviderRef, RefundID: rid, Amount: 10_000, Reason: "salah pesan"})
	if err != nil || again.ProviderRefundID != res.ProviderRefundID {
		t.Fatalf("same refund id must replay: %+v %v", again, err)
	}
	if p := r.fake.Payment(ch.ProviderRef); p["refunded_amount"] != int64(10_000) {
		t.Fatalf("refunded twice? %v", p["refunded_amount"])
	}
	if _, err := rf.Refund(context.Background(), provider.RefundRequest{ProviderRef: ch.ProviderRef, RefundID: uuid.New(), Amount: 99_000, Reason: "x"}); !errors.Is(err, provider.ErrRejected) {
		t.Fatalf("over-refund: %v", err)
	}
	if _, err := rf.Refund(context.Background(), provider.RefundRequest{ProviderRef: ch.ProviderRef, RefundID: uuid.New(), Reason: " "}); !errors.Is(err, provider.ErrRejected) {
		t.Fatalf("empty reason: %v", err)
	}
}

func TestPitiFetchSettlementUsesPitiNumbers(t *testing.T) {
	r := newRig(t)
	a, _ := r.charge(t, uuid.New(), 100_000)
	b, _ := r.charge(t, uuid.New(), 50_000)
	_, _ = r.charge(t, uuid.New(), 20_000) // never paid: not in the settlement
	r.fake.Pay(a.ProviderRef)
	r.fake.Pay(b.ProviderRef)
	r.fake.SetFee(a.ProviderRef, 700)
	r.fake.SetFee(b.ProviderRef, 350)
	src := r.p.(provider.SettlementSource)
	lines, err := src.FetchSettlement(context.Background(), provider.SettlementRequest{From: r.now.Add(-time.Hour), To: r.now.Add(time.Hour)})
	if err != nil || len(lines) != 2 {
		t.Fatalf("lines = %+v %v", lines, err)
	}
	got := map[string]provider.SettlementLine{}
	for _, l := range lines {
		got[l.ProviderRef] = l
	}
	if l := got[a.ProviderRef]; l.Gross != 100_000 || l.Fee != 700 || l.Net != 99_300 || l.PaidAt.IsZero() || l.SettlementDate.IsZero() {
		t.Fatalf("line a = %+v", l)
	}
	if l := got[b.ProviderRef]; l.Gross != 50_000 || l.Fee != 350 || l.Net != 49_650 {
		t.Fatalf("line b = %+v", l)
	}
	empty, err := src.FetchSettlement(context.Background(), provider.SettlementRequest{From: r.now.Add(time.Hour), To: r.now.Add(2 * time.Hour)})
	if err != nil || len(empty) != 0 {
		t.Fatalf("outside the range: %+v %v", empty, err)
	}
}

func TestPitiMerchantsAndConnection(t *testing.T) {
	r := newRig(t)
	m, err := r.base.Merchants()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	mc, err := m.Create(ctx, "idem-1", provider.PitiNewMerchant{Kind: "mandiri", Name: "Warung A", OwnerName: "Siti", OwnerEmail: "s@example.test"})
	if err != nil || mc.Kind != "mandiri" || mc.VerificationStatus != "draft" || !strings.HasPrefix(mc.ID, "mch_") {
		t.Fatalf("create = %+v %v", mc, err)
	}
	if again, _ := m.Create(ctx, "idem-1", provider.PitiNewMerchant{Kind: "mandiri", Name: "Warung A", OwnerName: "Siti", OwnerEmail: "s@example.test"}); again.ID != mc.ID {
		t.Fatalf("idempotent create made another merchant")
	}
	if n, err := m.Count(ctx); err != nil || n != 2 { // mch_a of the rig + the new one
		t.Fatalf("count = %d %v", n, err)
	}
	if _, err := m.Verification(ctx, "../x"); err == nil {
		t.Fatal("path injection accepted")
	}
	if _, err := m.PatchVerification(ctx, mc.ID, map[string]any{"business_type": "individual"}); err != nil {
		t.Fatal(err)
	}
	if v, err := m.UploadDocument(ctx, mc.ID, "ktp", "ktp.jpg", "image/jpeg", []byte("jpg")); err != nil || len(v.Documents) != 1 {
		t.Fatalf("doc = %+v %v", v, err)
	}
	if v, err := m.SetPayoutAccount(ctx, mc.ID, "bca", "1234567890", "Siti"); err != nil || v.PayoutAccount == nil || !strings.HasSuffix(v.PayoutAccount.AccountNumber, "7890") {
		t.Fatalf("payout = %+v %v", v, err)
	}
	if v, err := m.Submit(ctx, mc.ID); err != nil || v.Status != "submitted" {
		t.Fatalf("submit = %+v %v", v, err)
	}
	r.fake.Approve(mc.ID)
	if g, err := m.Get(ctx, mc.ID); err != nil || g.Status != "live" || g.Agreement == nil || g.Agreement.Status != "signed" || g.NMID == nil {
		t.Fatalf("get = %+v %v", g, err)
	}
	if _, err := r.p.(*provider.Piti).Merchants(); err != nil { // a bound instance has the same platform key
		t.Fatal(err)
	}
	own := provider.NewPiti(provider.PitiConfig{Code: provider.PitiOwnCode, BaseURL: r.srv.URL})
	if _, err := own.Merchants(); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("own-keys instance must have no onboarding client: %v", err)
	}
	// Own-keys connection test: a good key answers (no webhook set is fine), a wrong key is refused.
	good, _ := own.ForAccount(provider.Account{APIKey: testKey, WebhookSecret: testSecret})
	if _, err := good.(*provider.Piti).TestConnection(ctx); err != nil {
		t.Fatalf("good key: %v", err)
	}
	bad, _ := own.ForAccount(provider.Account{APIKey: "lbp_test_wrong"})
	if _, err := bad.(*provider.Piti).TestConnection(ctx); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("bad key: %v", err)
	}
}

func TestPitiKeyMode(t *testing.T) {
	for k, want := range map[string]string{"lbp_test_abc": "test", "lbp_live_abc": "live", "lbp_live_": "", "xnd_production_x": ""} {
		if m, ok := provider.PitiKeyMode(k); m != want || ok != (want != "") {
			t.Fatalf("%q = %q %v", k, m, ok)
		}
	}
}
