//go:build integration

package main

// CORE-38 independent review (docs/qa/review-core38-piti.md): asking Piti about a payment whose webhook never came,
// renewing a QR that expired early, sub-merchant notifications, an intent whose record is late, registration limits.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
)

func TestPitiLostWebhookIsFoundByAsking(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	p.registerPlatform(t, p.a, "Warung A")
	if err := p.route(t, p.a, "piti"); err != nil {
		t.Fatal(err)
	}
	// One is found by the job, one by the till's own status poll; neither had a webhook.
	it1, err := p.charge(p.a, 12_000)
	if err != nil {
		t.Fatal(err)
	}
	it2, err := p.charge(p.a, 13_000)
	if err != nil {
		t.Fatal(err)
	}
	p.fake.Pay(it1.ProviderRef)
	p.fake.Pay(it2.ProviderRef)
	if n, err := p.svc.PollPending(ctx); err != nil || n != 0 {
		t.Fatalf("too young to ask about: %d %v", n, err)
	}
	p.clock.add(2 * time.Minute)
	if s := p.status(t, p.a, it2.ID); s != "captured" { // the poll endpoint asks Piti by itself
		t.Fatalf("status poll: %s", s)
	}
	if n, err := p.svc.PollPending(ctx); err != nil || n < 1 {
		t.Fatalf("job: %d %v", n, err)
	}
	if s := p.status(t, p.a, it1.ID); s != "captured" {
		t.Fatalf("job: %s", s)
	}
	// Idempotent: the webhook that arrives afterwards changes nothing.
	m, _ := p.svc.Merchant(ctx, p.a.biz)
	h, body := pitiEvent(t, p.platform, "evt_late", "payment.paid", it1.ProviderRef, m.MerchantRef, 12_000)
	if err := p.svc.HandleWebhook(ctx, "piti", h, body); err != nil {
		t.Fatal(err)
	}
	if n := p.count(t, p.a.biz, `select count(*) from payment_intents where status = 'captured'`); n != 2 {
		t.Fatalf("captured = %d", n)
	}
	// Piti is asked at most once per 5 seconds per payment.
	var checks int
	for _, c := range p.fake.Calls() {
		if strings.HasSuffix(c.Path, "/check") && strings.Contains(c.Path, it2.ProviderRef) {
			checks++
		}
	}
	if checks != 1 {
		t.Fatalf("checks of one payment = %d", checks)
	}
}

func TestPitiQRRenewal(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	p.registerPlatform(t, p.a, "Warung A")
	if err := p.route(t, p.a, "piti"); err != nil {
		t.Fatal(err)
	}
	it, err := p.charge(p.a, 20_000)
	if err != nil {
		t.Fatal(err)
	}
	if it.QRExpiresAt == nil || !it.QRExpiresAt.Before(it.ExpiresAt) {
		t.Fatalf("Piti's QR lives minutes, the intent longer: qr %v intent %v", it.QRExpiresAt, it.ExpiresAt)
	}
	renewed, err := p.svc.RenewQR(ctx, qrisDev(p.a), it.ID)
	if err != nil || renewed.QRPayload == it.QRPayload || renewed.QRPayload == "" || renewed.ExpiresAt != it.ExpiresAt || renewed.ID != it.ID {
		t.Fatalf("renewed: %+v %v", renewed, err)
	}
	if _, err := p.svc.RenewQR(ctx, qrisDev(p.b), it.ID); err == nil {
		t.Fatal("B renewed A's QR")
	}
	// Paid meanwhile: the answer says captured instead of a QR.
	p.fake.Pay(it.ProviderRef)
	after, err := p.svc.RenewQR(ctx, qrisDev(p.a), it.ID)
	if err != nil || after.Status != "captured" {
		t.Fatalf("renew after paid: %+v %v", after, err)
	}
	// A provider whose QR does not expire early (the mock) says so.
	if err := p.route(t, p.a, "mock"); err == nil {
		if m, err2 := p.charge(p.a, 5_000); err2 == nil {
			if _, err := p.svc.RenewQR(ctx, qrisDev(p.a), m.ID); !sameCode(err, paymentsapi.ErrQRNotRenewable) {
				t.Fatalf("mock renewal: %v", err)
			}
		}
	}
}

func pitiMerchantEvent(t *testing.T, signer *provider.Piti, typ, merchant string) (http.Header, []byte) {
	t.Helper()
	now := time.Now().UTC()
	body, _ := json.Marshal(map[string]any{"id": "evt_" + uuid.NewString(), "object": "event", "type": typ, "mode": "test", "created_at": now.Format(time.RFC3339),
		"business_id": merchant, "data": map[string]any{"id": merchant}})
	h := http.Header{}
	h.Set(provider.PitiSignatureHeader, signer.SignWebhook(body, now))
	return h, body
}

func TestPitiMerchantEventRefreshesAndIsAudited(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	m := p.registerPlatform(t, p.a, "Warung A")
	p.fake.SetMerchant(m.MerchantRef, "live", "approved", "signed")
	h, body := pitiMerchantEvent(t, p.platform, "merchant.live", m.MerchantRef)
	if err := p.svc.HandleWebhook(ctx, "piti", h, body); err != nil {
		t.Fatal(err)
	}
	got, _ := p.svc.Merchant(ctx, p.a.biz)
	if got.MerchantStatus != "live" || got.VerificationStatus != "approved" || got.AgreementStatus != "signed" {
		t.Fatalf("after merchant.live: %+v", got)
	}
	if n := p.count(t, p.a.biz, `select count(*) from audit_log where action = 'payment.piti_merchant_status_changed' and business_id = $1`, p.a.biz); n != 1 {
		t.Fatalf("status change audit rows = %d", n)
	}
	// B is untouched by an event about A.
	if gb, _ := p.svc.Merchant(ctx, p.b.biz); gb.Registered {
		t.Fatalf("B: %+v", gb)
	}
	// The safety net: without the notification, the periodic refresh reads the merchant.
	m2 := p.registerPlatform(t, p.b, "Warung B")
	p.fake.SetMerchant(m2.MerchantRef, "", "rejected", "")
	p.clock.add(time.Hour)
	if n, err := p.svc.RefreshStaleMerchants(ctx); err != nil || n < 1 {
		t.Fatalf("refresh: %d %v", n, err)
	}
	if gb, _ := p.svc.Merchant(ctx, p.b.biz); gb.VerificationStatus != "rejected" {
		t.Fatalf("B after refresh: %+v", gb)
	}
}

func TestPitiWebhookWithoutMerchantIsNotAppliedAndLateRecordIsAdopted(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	m := p.registerPlatform(t, p.a, "Warung A")
	if err := p.route(t, p.a, "piti"); err != nil {
		t.Fatal(err)
	}
	it, err := p.charge(p.a, 18_000)
	if err != nil {
		t.Fatal(err)
	}
	// A signed event that does not say which sub-merchant it is for is not applied (the shared address serves all).
	h, body := pitiEvent(t, p.platform, "evt_nomerchant", "payment.paid", it.ProviderRef, "", 18_000)
	_ = p.svc.HandleWebhook(ctx, "piti", h, body)
	if s := p.status(t, p.a, it.ID); s != "pending" {
		t.Fatalf("event without a merchant paid the intent: %s", s)
	}
	// Our record is late: the intent has no provider_ref yet, the event names it by its reference.
	for _, q := range []string{`alter table payment_intents disable trigger user`, `update payment_intents set provider_ref = null where id = '` + it.ID.String() + `'`, `alter table payment_intents enable trigger user`} {
		if _, err := p.d.Owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	raw, _ := json.Marshal(map[string]any{"id": "evt_ref", "object": "event", "type": "payment.paid", "mode": "test", "created_at": now.Format(time.RFC3339),
		"data": map[string]any{"id": it.ProviderRef, "reference": it.ID.String(), "business_id": m.MerchantRef, "status": "paid", "amount": 18_000, "fee": 0, "paid_at": now.Format(time.RFC3339)}})
	hr := http.Header{}
	hr.Set(provider.PitiSignatureHeader, p.platform.SignWebhook(raw, now))
	if err := p.svc.HandleWebhook(ctx, "piti", hr, raw); err != nil {
		t.Fatalf("adopt by reference: %v", err)
	}
	if s := p.status(t, p.a, it.ID); s != "captured" {
		t.Fatalf("adopted: %s", s)
	}
	// A charge nobody knows and that is older than the grace is answered 200 and kept, not retried for ever.
	old := time.Now().UTC().Add(-2 * time.Hour)
	raw2, _ := json.Marshal(map[string]any{"id": "evt_old", "object": "event", "type": "payment.paid", "mode": "test", "created_at": old.Format(time.RFC3339),
		"data": map[string]any{"id": "pay_nobody", "business_id": m.MerchantRef, "status": "paid", "amount": 1_000, "paid_at": old.Format(time.RFC3339)}})
	h2 := http.Header{}
	h2.Set(provider.PitiSignatureHeader, p.platform.SignWebhook(raw2, time.Now().UTC()))
	if err := p.svc.HandleWebhook(ctx, "piti", h2, raw2); err != nil {
		t.Fatalf("an old unknown charge is acknowledged: %v", err)
	}
}

func TestPitiRegistrationNeedsAVerifiedPerson(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	in := paymentsapi.NewMerchant{Name: "Warung A", OwnerName: "Pemilik", OwnerEmail: "pemilik@example.test"}
	if _, _, err := p.svc.CreateMerchant(ctx, p.a.biz, in, paymentsapi.Actor{}); !sameCode(err, paymentsapi.ErrPitiUnverified) {
		t.Fatalf("no user: %v", err)
	}
	u := p.user(p.b, false)
	if _, _, err := p.svc.CreateMerchant(ctx, p.b.biz, in, paymentsapi.Actor{UserID: uuid.NullUUID{UUID: u, Valid: true}}); !sameCode(err, paymentsapi.ErrPitiUnverified) {
		t.Fatalf("unverified user: %v", err)
	}
	if n := len(p.fake.Calls()); n != 0 {
		for _, c := range p.fake.Calls() {
			if c.Method == http.MethodPost && c.Path == "/v1/merchants" {
				t.Fatalf("a refused registration reached Piti: %d calls", n)
			}
		}
	}
	if _, created, err := p.svc.CreateMerchant(ctx, p.a.biz, in, p.actor(p.a)); err != nil || !created {
		t.Fatalf("verified user: %v", err)
	}
	if n := p.count(t, p.a.biz, `select count(*) from payment_provider_accounts where registered_by_user is not null and business_id = $1`, p.a.biz); n != 1 {
		t.Fatalf("registered_by_user not stored: %d", n)
	}
}

// Changing where the money goes asks for a recent password (CORE-38 review 9); the reauth gate runs before the handler.
func TestPitiPayoutAccountNeedsRecentPassword(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	hdr := []string{"X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf}
	body := `{"bank":"bca","account_number":"1234567890","holder_name":"Pemilik Usaha"}`
	w.clk.t = w.clk.t.Add(16 * time.Minute)
	r, o := owner.send("PUT", "/v1/payments/piti/merchant/payout-account", body, hdr...)
	owner.want(r, o, 403, "reauth_required")
	r, o = owner.send("POST", "/v1/auth/reauth", `{"password":"rahasia-owner"}`, "X-CSRF-Token", owner.csrf)
	owner.want(r, o, 204, "")
	r, o = owner.send("PUT", "/v1/payments/piti/merchant/payout-account", body, hdr...)
	if r.StatusCode == 403 && o["code"] == "reauth_required" {
		t.Fatalf("still asks for the password after reauth: %v", o)
	}
}

// One user account registers at most 3 sub-merchants over all its businesses and at most 5 attempts an hour.
func TestPitiRegistrationLimits(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	in := paymentsapi.NewMerchant{Name: "Warung", OwnerName: "Pemilik", OwnerEmail: "pemilik@example.test"}
	u := p.user(p.a, true)
	by := paymentsapi.Actor{UserID: uuid.NullUUID{UUID: u, Valid: true}}
	if _, created, err := p.svc.CreateMerchant(ctx, p.a.biz, in, by); err != nil || !created {
		t.Fatal(err)
	}
	if _, created, err := p.svc.CreateMerchant(ctx, p.b.biz, in, by); err != nil || !created {
		t.Fatal(err)
	}
	// A third registration of the same person, in a business created by hand (only two shops exist in the world).
	biz := uuid.New()
	if _, err := p.d.Owner.Exec(ctx, `insert into businesses (id, name, business_type, created_by) values ($1, 'Cabang', 'other', $2)`, biz, u); err != nil {
		t.Fatal(err)
	}
	if _, err := p.d.Owner.Exec(ctx, `insert into payment_provider_accounts (id, business_id, provider_code, status, merchant_ref, registered_by_user)
		values ($1, $2, 'piti', 'pending', 'mch_manual', $3)`, uuid.New(), biz, u); err != nil {
		t.Fatal(err)
	}
	// The 4th is refused with 422 and never reaches Piti.
	posts := func() (n int) {
		for _, c := range p.fake.Calls() {
			if c.Method == http.MethodPost && c.Path == "/v1/merchants" {
				n++
			}
		}
		return n
	}
	before := posts()
	p.fake.AddMerchant("mch_unused") // keep the fake's list non-empty; irrelevant to the check
	if _, _, err := p.svc.CreateMerchant(ctx, p.a.biz, paymentsapi.NewMerchant{Name: "Lagi", OwnerName: "Pemilik", OwnerEmail: "pemilik@example.test"}, by); err != nil {
		t.Fatalf("A is already registered and answers as it is: %v", err)
	}
	other := uuid.New()
	if _, err := p.d.Owner.Exec(ctx, `insert into businesses (id, name, business_type, created_by) values ($1, 'Ranting', 'other', $2)`, other, u); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.svc.CreateMerchant(ctx, other, in, by); !sameCode(err, paymentsapi.ErrPitiQuota) {
		t.Fatalf("4th registration: %v", err)
	}
	if posts() != before {
		t.Fatal("a refused registration reached Piti")
	}

	// The rate limit: attempts Piti refuses still count, five an hour.
	p2 := newPitiWorld(t)
	p2.fake.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/merchants" {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = rw.Write([]byte(`{"error":{"code":"invalid_request","message":"ditolak"}}`))
			return true
		}
		return false
	}
	by2 := p2.actor(p2.a)
	for i := 0; i < 5; i++ {
		if _, _, err := p2.svc.CreateMerchant(ctx, p2.a.biz, in, by2); !sameCode(err, paymentsapi.ErrPitiRejected) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	if _, _, err := p2.svc.CreateMerchant(ctx, p2.a.biz, in, by2); !sameCode(err, paymentsapi.ErrPitiQuota) {
		t.Fatalf("6th attempt in the hour: %v", err)
	}
}

// Piti says 403 account_suspended on a charge: the account is suspended at once, once, with an audit row.
func TestPitiChargeRefusedAsSuspendedSuspendsTheAccount(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	p.registerPlatform(t, p.a, "Warung A")
	if err := p.route(t, p.a, "piti"); err != nil {
		t.Fatal(err)
	}
	p.fake.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/payments" {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusForbidden)
			_, _ = rw.Write([]byte(`{"error":{"code":"account_suspended","message":"Akun ditangguhkan"}}`))
			return true
		}
		return false
	}
	for i := 0; i < 2; i++ {
		if _, err := p.charge(p.a, 10_000); err == nil {
			t.Fatal("a charge refused by Piti must fail")
		}
	}
	m, _ := p.svc.Merchant(ctx, p.a.biz)
	if m.AccountStatus != "suspended" {
		t.Fatalf("account: %+v", m)
	}
	if n := p.count(t, p.a.biz, `select count(*) from audit_log where action = 'payment.piti_merchant_status_changed' and data->>'reason' = 'charge_refused_account_suspended' and business_id = $1`, p.a.biz); n != 1 {
		t.Fatalf("audit rows = %d, want 1 (idempotent)", n)
	}
}
