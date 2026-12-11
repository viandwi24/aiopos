//go:build integration

package main

// CORE-38 (ADR-0023): Piti as the default gateway and the own-keys module. Real Postgres as pos_app, a fake Piti
// server (pitifake) shaped like the docs. Platform: a business is a sub-merchant, the charge carries Piti-Merchant,
// the shared webhook marks it paid. Own keys: encrypted at rest, per-account webhook secret, and no business can
// use or see another's account.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/payments"
	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/provider/pitifake"
	"pos/api/internal/platform/secretbox"
	"pos/api/internal/platform/tenant"
)

const (
	pitiPlatformKey    = "lbp_test_platformkey0001"
	pitiPlatformSecret = "whsec_platform-secret-0123456789"
	pitiOwnKey         = "lbp_test_ownkeyofbusinessb"
	pitiOwnSecret      = "whsec_own-secret-of-business-b-0123"
)

type pitiWorld struct {
	*salesWorld
	svc      *payments.IntentService
	fake     *pitifake.Server
	platform *provider.Piti // template with the platform key: signs the shared webhook
	box      *secretbox.Box
	ownA     paymentsapi.Actor
	clock    *qrisClock
}

func newPitiWorld(t *testing.T) *pitiWorld {
	t.Helper()
	return newPitiWorldOn(t, newSalesWorld(t))
}

func newPitiWorldOn(t *testing.T, w *salesWorld) *pitiWorld {
	t.Helper()
	clock := &qrisClock{}
	fake := pitifake.New("")
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)
	box, err := secretbox.New("k1", secretbox.Key{ID: "k1", Bytes: bytes.Repeat([]byte{7}, secretbox.KeySize)})
	if err != nil {
		t.Fatal(err)
	}
	platform := provider.NewPiti(provider.PitiConfig{Code: provider.PitiCode, BaseURL: srv.URL, APIKey: pitiPlatformKey, WebhookSecret: pitiPlatformSecret})
	own := provider.NewPiti(provider.PitiConfig{Code: provider.PitiOwnCode, BaseURL: srv.URL})
	run := tenant.New(w.d.App)
	svc := payments.NewIntents(run, payments.IntentOptions{Provider: provider.Mock{Secret: []byte(qrisSecret)}, Providers: []provider.Provider{platform, own},
		Simulator: true, Secrets: box, PublicBaseURL: "https://api.example.test", Now: clock.now})
	enableQRIS(t, w, w.a)
	enableQRIS(t, w, w.b)
	return &pitiWorld{salesWorld: w, svc: svc, fake: fake, platform: platform, box: box, clock: clock,
		ownA: paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: w.a.cashier, Valid: true}}}
}

// actor is a signed-in owner of the shop with a verified email (registering at Piti needs one, CORE-38 review 10).
func (p *pitiWorld) actor(sh tenantShop) paymentsapi.Actor {
	return paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: sh.cashier, Valid: true}, UserID: uuid.NullUUID{UUID: p.user(sh, true), Valid: true}}
}

// user returns the user account that owns the shop in tests, creating it with or without a verified email.
func (p *pitiWorld) user(sh tenantShop, verified bool) uuid.UUID {
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("piti-owner-"+sh.biz.String()))
	var at any
	if verified {
		at = time.Now()
	}
	if _, err := p.d.Owner.Exec(context.Background(), `insert into users (id, email, password_hash, full_name, email_verified_at) values ($1, $2, 'x', 'Pemilik', $3)
		on conflict (id) do update set email_verified_at = excluded.email_verified_at`, id, id.String()+"@example.test", at); err != nil {
		panic(err)
	}
	return id
}

func (p *pitiWorld) route(t *testing.T, sh tenantShop, code string) error {
	t.Helper()
	_, err := p.svc.SetRoute(context.Background(), sh.biz, "qris", paymentsapi.RouteSet{Primary: code}, p.actor(sh))
	return err
}

func (p *pitiWorld) charge(sh tenantShop, amount int64) (paymentsapi.Intent, error) {
	it, _, err := p.svc.Create(context.Background(), qrisDev(sh), paymentsapi.CreateIntent{
		ID: uuid.Must(uuid.NewV7()), OrderID: uuid.New(), ActorID: sh.cashier, MethodCode: "qris", Amount: amount})
	return it, err
}

// event builds a signed Piti notification for a payment. signer is the provider whose secret signs.
func pitiEvent(t *testing.T, signer *provider.Piti, id, typ, payID, merchant string, amount int64) (http.Header, []byte) {
	t.Helper()
	now := time.Now().UTC()
	body, _ := json.Marshal(map[string]any{"id": id, "object": "event", "type": typ, "mode": "test", "created_at": now.Format(time.RFC3339),
		"data": map[string]any{"id": payID, "business_id": merchant, "status": "paid", "amount": amount, "fee": 0, "paid_at": now.Format(time.RFC3339)}})
	h := http.Header{}
	h.Set(provider.PitiSignatureHeader, signer.SignWebhook(body, now))
	return h, body
}

func (p *pitiWorld) status(t *testing.T, sh tenantShop, id uuid.UUID) string {
	t.Helper()
	it, err := p.svc.Get(context.Background(), qrisDev(sh), id)
	if err != nil {
		t.Fatal(err)
	}
	return it.Status
}

func (p *pitiWorld) registerPlatform(t *testing.T, sh tenantShop, name string) paymentsapi.Merchant {
	t.Helper()
	m, created, err := p.svc.CreateMerchant(context.Background(), sh.biz, paymentsapi.NewMerchant{Name: name, OwnerName: "Pemilik", OwnerEmail: "pemilik@example.test"}, p.actor(sh))
	if err != nil || !created || !m.Registered || m.Kind != "mandiri" || !strings.HasPrefix(m.MerchantRef, "mch_") {
		t.Fatalf("create merchant: %+v created=%v err=%v", m, created, err)
	}
	return m
}

func TestPitiPlatformChargeWebhookAndIsolation(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()

	// A business without an account cannot route QRIS to piti, and says why.
	err := p.route(t, p.a, "piti")
	if !sameCode(err, paymentsapi.ErrAccountNotReady) {
		t.Fatalf("route without account: %v", err)
	}
	v, _ := p.svc.Routes(ctx, p.a.biz)
	for _, pi := range v.Providers {
		if pi.Code == "piti" && (!pi.AccountBound || pi.AccountReady) {
			t.Fatalf("piti must be bound and not ready: %+v", pi)
		}
	}

	// Register A as a sub-merchant: a sandbox merchant under a test key is active. Registering again changes nothing.
	mA := p.registerPlatform(t, p.a, "Warung A")
	if mA.AccountStatus != "active" || mA.Mode != "test" || mA.VerificationStatus != "draft" {
		t.Fatalf("merchant: %+v", mA)
	}
	if again, created, err := p.svc.CreateMerchant(ctx, p.a.biz, paymentsapi.NewMerchant{Name: "Warung A", OwnerName: "Pemilik", OwnerEmail: "pemilik@example.test"}, p.actor(p.a)); err != nil || created || again.MerchantRef != mA.MerchantRef {
		t.Fatalf("second create: %+v created=%v err=%v", again, created, err)
	}
	if n := p.count(t, p.a.biz, `select count(*) from audit_log where action = 'payment.piti_merchant_created'`); n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
	if err := p.route(t, p.a, "piti"); err != nil {
		t.Fatal(err)
	}

	// Charge: the platform key acts for the merchant of A.
	it, err := p.charge(p.a, 25_000)
	if err != nil || it.ProviderCode != "piti" || !strings.HasPrefix(it.ProviderRef, "pay_") || !strings.HasPrefix(it.QRPayload, "FAKE-PITI-QRIS") || it.Status != "pending" {
		t.Fatalf("charge: %+v %v", it, err)
	}
	var create pitifake.Request
	for _, c := range p.fake.Calls() {
		if c.Method == http.MethodPost && c.Path == "/v1/payments" {
			create = c
		}
	}
	if create.Merchant != mA.MerchantRef || create.IdempotencyKey != it.ID.String() || create.Auth != "Bearer "+pitiPlatformKey {
		t.Fatalf("create request = %+v", create)
	}
	// A resend of the same intent does not make a second payment (the charge exists).
	if again, _, err := p.svc.Create(ctx, qrisDev(p.a), paymentsapi.CreateIntent{ID: it.ID, OrderID: it.OrderID, ActorID: p.a.cashier, MethodCode: "qris", Amount: 25_000}); err != nil || again.ProviderRef != it.ProviderRef {
		t.Fatalf("resend: %+v %v", again, err)
	}

	// Webhooks: tampered or wrongly signed first, then a notification naming another merchant (stored, not applied).
	h, body := pitiEvent(t, p.platform, "evt_1", "payment.paid", it.ProviderRef, mA.MerchantRef, 25_000)
	if err := p.svc.HandleWebhook(ctx, "piti", h, bytes.Replace(body, []byte("25000"), []byte("99000"), 1)); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("tampered: %v", err)
	}
	stranger := provider.NewPiti(provider.PitiConfig{Code: provider.PitiCode, WebhookSecret: "whsec_not-the-platform-secret-xx"})
	h2, body2 := pitiEvent(t, stranger, "evt_1", "payment.paid", it.ProviderRef, mA.MerchantRef, 25_000)
	if err := p.svc.HandleWebhook(ctx, "piti", h2, body2); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("wrong secret: %v", err)
	}
	hm, bodym := pitiEvent(t, p.platform, "evt_other", "payment.paid", it.ProviderRef, "mch_someoneelse", 25_000)
	if err := p.svc.HandleWebhook(ctx, "piti", hm, bodym); err != nil {
		t.Fatal(err)
	}
	if s := p.status(t, p.a, it.ID); s != "pending" {
		t.Fatalf("a notification of another merchant must not pay the intent, status %s", s)
	}

	// The real one marks it paid; a duplicate changes nothing; non-QRIS events are acknowledged and stored.
	if err := p.svc.HandleWebhook(ctx, "piti", h, body); err != nil {
		t.Fatal(err)
	}
	got, _ := p.svc.Get(ctx, qrisDev(p.a), it.ID)
	if got.Status != "captured" || got.CapturedAmount == nil || *got.CapturedAmount != 25_000 {
		t.Fatalf("captured: %+v", got)
	}
	if err := p.svc.HandleWebhook(ctx, "piti", h, body); err != nil {
		t.Fatalf("duplicate: %v", err)
	}
	hr, br := pitiEvent(t, p.platform, "evt_refund", "refund.succeeded", it.ProviderRef, mA.MerchantRef, 0)
	if err := p.svc.HandleWebhook(ctx, "piti", hr, br); err != nil {
		t.Fatalf("ignored event: %v", err)
	}

	// Business B has no account: its intents never reach piti, whatever a stored route says.
	p.exec(t, p.b.biz, `insert into payment_routes (business_id, outlet_id, method_code, provider_code, priority, enabled, fallback_on)
		values ($1, null, 'qris', 'piti', 1, true, 'failure')`, p.b.biz)
	if _, err := p.charge(p.b, 10_000); !sameCode(err, paymentsapi.ErrAccountNotReady) {
		t.Fatalf("B charge without account: %v", err)
	}
	for _, c := range p.fake.Calls() {
		if c.Method == http.MethodPost && c.Path == "/v1/payments" && c.Merchant != mA.MerchantRef {
			t.Fatalf("a charge reached Piti for another merchant: %+v", c)
		}
	}
	// B cannot see A's account row (RLS as pos_app).
	run := tenant.New(p.d.App)
	var seen int
	if err := run.ReadTx(ctx, p.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from payment_provider_accounts`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatalf("B sees %d accounts: %v", seen, err)
	}
	// The webhook lookup policy shows nothing without the account id the handler sets.
	if err := run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from payment_provider_accounts`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatalf("global tx sees %d accounts: %v", seen, err)
	}
}

func TestPitiSimulatorAndSettlementPull(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()
	p.registerPlatform(t, p.a, "Warung A")
	if err := p.route(t, p.a, "piti"); err != nil {
		t.Fatal(err)
	}
	it, err := p.charge(p.a, 40_000)
	if err != nil {
		t.Fatal(err)
	}
	// The dev simulator signs a Piti-shaped event as the business's account and posts it through the real path.
	sim, err := p.svc.Simulate(ctx, p.a.biz, it.ID, "paid", nil)
	if err != nil || sim.Status != "captured" {
		t.Fatalf("simulate: %+v %v", sim, err)
	}
	// Settlement pull: Piti's own numbers, never computed here.
	// The intent was paid through the signed notification only: mark the fake's own payment paid, with Piti's fee.
	p.fake.Pay(it.ProviderRef)
	p.fake.SetFee(it.ProviderRef, 280)
	today := time.Now().UTC()
	res, err := p.svc.Pull(ctx, p.a.biz, paymentsapi.SettlementPull{ProviderCode: "piti", From: today.AddDate(0, 0, -1), To: today.AddDate(0, 0, 1)}, p.actor(p.a))
	if err != nil || res.Inserted != 1 {
		t.Fatalf("pull: %+v %v", res, err)
	}
	if n := p.count(t, p.a.biz, `select count(*) from payment_settlement_lines where provider_code = 'piti' and provider_ref = $1 and gross = 40000 and fee = 280 and net = 39720`, it.ProviderRef); n != 1 {
		t.Fatalf("settlement line with Piti's fee: %d", n)
	}
	if res2, err := p.svc.Pull(ctx, p.a.biz, paymentsapi.SettlementPull{ProviderCode: "piti", From: today.AddDate(0, 0, -1), To: today.AddDate(0, 0, 1)}, p.actor(p.a)); err != nil || res2.Inserted != 0 || res2.Duplicates != 1 {
		t.Fatalf("second pull: %+v %v", res2, err)
	}
}

func TestPitiOwnKeysEncryptedWebhookAndIsolation(t *testing.T) {
	p := newPitiWorld(t)
	ctx := context.Background()

	// Before keys: the webhook address exists, nothing can be routed.
	own, err := p.svc.EnsureOwn(ctx, p.b.biz)
	if err != nil || !own.Exists || own.KeyConfigured || own.WebhookPath != "/v1/webhooks/payments/piti/"+own.AccountID.String() {
		t.Fatalf("ensure: %+v %v", own, err)
	}
	if err := p.route(t, p.b, "piti_own"); !sameCode(err, paymentsapi.ErrAccountNotReady) {
		t.Fatalf("route without keys: %v", err)
	}
	// Bad key shapes are refused before anything is stored.
	for _, k := range []paymentsapi.OwnKeys{{APIKey: "xnd_production_x"}, {APIKey: pitiOwnKey, WebhookSecret: "plain"}, {}} {
		if _, err := p.svc.SaveOwnKeys(ctx, p.b.biz, k, p.actor(p.b)); !sameCode(err, paymentsapi.ErrPitiBadKeys) {
			t.Fatalf("keys %+v: %v", k, err)
		}
	}
	// Keys without a webhook address in Piti: accepted but pending, with the reason (CORE-38 review 4).
	acct, err := p.svc.SaveOwnKeys(ctx, p.b.biz, paymentsapi.OwnKeys{APIKey: pitiOwnKey, WebhookSecret: pitiOwnSecret}, p.actor(p.b))
	if err != nil || acct.Status != "pending" || acct.Connection == nil || acct.Connection.WebhookURLSet || !strings.Contains(acct.Connection.Message, "Alamat webhook belum diisi") {
		t.Fatalf("no webhook url: %+v %v", acct, err)
	}
	// An address of another account: pending.
	p.fake.WebhookURL = "https://api.example.test/v1/webhooks/payments/piti/" + uuid.NewString()
	if acct, err = p.svc.SaveOwnKeys(ctx, p.b.biz, paymentsapi.OwnKeys{APIKey: pitiOwnKey}, p.actor(p.b)); err != nil || acct.Status != "pending" || acct.Connection.WebhookMatches {
		t.Fatalf("other url: %+v %v", acct, err)
	}
	p.fake.WebhookURL = "https://api.example.test" + own.WebhookPath
	// A secret Piti's test delivery was refused with (401 from our endpoint): pending, says the secret differs.
	p.fake.WebhookTestStatus = 401
	if acct, err = p.svc.SaveOwnKeys(ctx, p.b.biz, paymentsapi.OwnKeys{APIKey: pitiOwnKey}, p.actor(p.b)); err != nil || acct.Status != "pending" || acct.Connection.SecretVerified || !strings.Contains(acct.Connection.Message, "Rahasia webhook") {
		t.Fatalf("wrong secret: %+v %v", acct, err)
	}
	p.fake.WebhookTestStatus = 0
	// A read-only key: pending, says so.
	p.fake.ReadOnlyKey = true
	if acct, err = p.svc.SaveOwnKeys(ctx, p.b.biz, paymentsapi.OwnKeys{APIKey: pitiOwnKey}, p.actor(p.b)); err != nil || acct.Status != "pending" || !strings.Contains(acct.Connection.Message, "hanya-baca") {
		t.Fatalf("read-only: %+v %v", acct, err)
	}
	p.fake.ReadOnlyKey = false
	// Keys without a webhook secret: accepted by Piti but the account stays pending (a payment would never be confirmed).
	if _, err := p.svc.RemoveOwnKeys(ctx, p.b.biz, p.actor(p.b)); err != nil {
		t.Fatal(err)
	}
	acct, err = p.svc.SaveOwnKeys(ctx, p.b.biz, paymentsapi.OwnKeys{APIKey: pitiOwnKey}, p.actor(p.b))
	if err != nil || acct.Status != "pending" || acct.Connection == nil || !acct.Connection.OK || acct.SecretSet {
		t.Fatalf("keys only: %+v %v", acct, err)
	}
	acct, err = p.svc.SaveOwnKeys(ctx, p.b.biz, paymentsapi.OwnKeys{APIKey: pitiOwnKey, WebhookSecret: pitiOwnSecret}, p.actor(p.b))
	if err != nil || acct.Status != "active" || acct.APIKeyLast4 != pitiOwnKey[len(pitiOwnKey)-4:] || acct.Mode != "test" || !acct.SecretSet || !acct.KeyConfigured {
		t.Fatalf("keys saved: %+v %v", acct, err)
	}
	// Encrypted at rest: no plaintext in any column or in the audit log, and the master key opens it.
	var apiCT, secCT []byte
	var keyID, last4 string
	if err := p.d.Owner.QueryRow(ctx, `select credentials_ciphertext, webhook_secret_ciphertext, credentials_key_id, api_key_last4 from payment_provider_accounts where business_id = $1 and provider_code = 'piti_own'`, p.b.biz).Scan(&apiCT, &secCT, &keyID, &last4); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(apiCT, []byte(pitiOwnKey)) || bytes.Contains(secCT, []byte(pitiOwnSecret)) || keyID != "k1" || last4 != pitiOwnKey[len(pitiOwnKey)-4:] {
		t.Fatal("credentials are not sealed")
	}
	if plain, err := p.box.Open(keyID, apiCT, acct.AccountID.String()); err == nil {
		t.Fatalf("a ciphertext opened without its context: %q", plain)
	}
	ctxKey := p.b.biz.String() + "|" + acct.AccountID.String() + "|"
	if plain, err := p.box.Open(keyID, apiCT, ctxKey+"api_key"); err != nil || string(plain) != pitiOwnKey {
		t.Fatalf("open: %v", err)
	}
	// Copied to another column or another tenant's row, the ciphertext does not open (CORE-38 review 3).
	if _, err := p.box.Open(keyID, apiCT, ctxKey+"webhook_secret"); err == nil {
		t.Fatal("api key ciphertext opened as the webhook secret")
	}
	if _, err := p.box.Open(keyID, apiCT, p.a.biz.String()+"|"+acct.AccountID.String()+"|api_key"); err == nil {
		t.Fatal("ciphertext opened in another business")
	}
	var auditText string
	if err := p.d.Owner.QueryRow(ctx, `select coalesce(string_agg(data::text, ' '), '') from audit_log where business_id = $1`, p.b.biz).Scan(&auditText); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditText, pitiOwnKey) || strings.Contains(auditText, pitiOwnSecret) {
		t.Fatal("a key reached the audit log")
	}
	// Re-saving the key alone keeps the stored secret (re-sealed).
	if acct, err = p.svc.SaveOwnKeys(ctx, p.b.biz, paymentsapi.OwnKeys{APIKey: pitiOwnKey}, p.actor(p.b)); err != nil || !acct.SecretSet || acct.Status != "active" {
		t.Fatalf("resave: %+v %v", acct, err)
	}

	// Routes and charge: the business's own key, no sub-merchant header.
	if err := p.route(t, p.b, "piti_own"); err != nil {
		t.Fatal(err)
	}
	it, err := p.charge(p.b, 15_000)
	if err != nil || it.ProviderCode != "piti_own" || !strings.HasPrefix(it.ProviderRef, "pay_") {
		t.Fatalf("charge: %+v %v", it, err)
	}
	var create pitifake.Request
	for _, c := range p.fake.Calls() {
		if c.Method == http.MethodPost && c.Path == "/v1/payments" {
			create = c
		}
	}
	if create.Auth != "Bearer "+pitiOwnKey || create.Merchant != "" {
		t.Fatalf("own charge request = %+v", create)
	}

	// Business A: no own keys, cannot route, cannot read B's account.
	if err := p.route(t, p.a, "piti_own"); !sameCode(err, paymentsapi.ErrAccountNotReady) {
		t.Fatalf("A route to B's account: %v", err)
	}
	if oa, err := p.svc.Own(ctx, p.a.biz); err != nil || oa.Exists || oa.APIKeyLast4 != "" {
		t.Fatalf("A sees %+v %v", oa, err)
	}

	// Webhook: verified with B's own secret at B's address; the platform secret and a stranger's do not work.
	ownSigner, _ := provider.NewPiti(provider.PitiConfig{Code: provider.PitiOwnCode}).ForAccount(provider.Account{APIKey: pitiOwnKey, WebhookSecret: pitiOwnSecret})
	h, body := pitiEvent(t, ownSigner.(*provider.Piti), "evt_own_1", "payment.paid", it.ProviderRef, "bus_ownerb", 15_000)
	hp, bodyp := pitiEvent(t, p.platform, "evt_own_1", "payment.paid", it.ProviderRef, "bus_ownerb", 15_000)
	if err := p.svc.HandleAccountWebhook(ctx, "piti_own", acct.AccountID, hp, bodyp); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("platform secret at an own address: %v", err)
	}
	if err := p.svc.HandleAccountWebhook(ctx, "piti_own", uuid.New(), h, body); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("unknown account: %v", err)
	}
	if err := p.svc.HandleAccountWebhook(ctx, "piti_own", acct.AccountID, h, body); err != nil {
		t.Fatal(err)
	}
	if s := p.status(t, p.b, it.ID); s != "captured" {
		t.Fatalf("own webhook: status %s", s)
	}

	// Cross-tenant: A also has own keys and a charge; B's secret at B's address cannot pay A's intent. The charge
	// is not B's, so it is stored with its reason and applied to nobody.
	ownA, err := p.svc.EnsureOwn(ctx, p.a.biz)
	if err != nil {
		t.Fatal(err)
	}
	p.fake.WebhookURL = "https://api.example.test" + ownA.WebhookPath
	if _, err := p.svc.SaveOwnKeys(ctx, p.a.biz, paymentsapi.OwnKeys{APIKey: "lbp_test_ownkeyofbusinessa", WebhookSecret: "whsec_own-secret-of-business-a-0123"}, p.actor(p.a)); err != nil {
		t.Fatal(err)
	}
	if err := p.route(t, p.a, "piti_own"); err != nil {
		t.Fatal(err)
	}
	itA, err := p.charge(p.a, 22_000)
	if err != nil || itA.ProviderCode != "piti_own" {
		t.Fatalf("A own charge: %+v %v", itA, err)
	}
	hx, bodyx := pitiEvent(t, ownSigner.(*provider.Piti), "evt_cross", "payment.paid", itA.ProviderRef, "", 22_000)
	if err := p.svc.HandleAccountWebhook(ctx, "piti_own", acct.AccountID, hx, bodyx); err != nil {
		t.Fatalf("cross-tenant event is stored, not an error: %v", err)
	}
	if s := p.status(t, p.a, itA.ID); s != "pending" {
		t.Fatalf("B's address paid A's intent: %s", s)
	}
	if n := p.count(t, p.b.biz, `select count(*) from payment_webhook_inbox where provider_code = 'piti_own' and error like '%another business%'`); n != 1 {
		t.Fatalf("mismatch must be stored with its reason, rows = %d", n)
	}
	// A charge no account knows is a retry (it may beat our own record), never a payment.
	hu, bodyu := pitiEvent(t, ownSigner.(*provider.Piti), "evt_unknown", "payment.paid", "pay_unknown", "", 1_000)
	if err := p.svc.HandleAccountWebhook(ctx, "piti_own", acct.AccountID, hu, bodyu); !sameCode(err, paymentsapi.ErrProviderUnavailable) {
		t.Fatalf("unknown charge: %v", err)
	}

	// Removing the keys wipes them, suspends the account and stops routing; the old address answers 401.
	rem, err := p.svc.RemoveOwnKeys(ctx, p.b.biz, p.actor(p.b))
	if err != nil || rem.KeyConfigured || rem.SecretSet || rem.Status != "suspended" || rem.APIKeyLast4 != "" {
		t.Fatalf("remove: %+v %v", rem, err)
	}
	if err := p.svc.HandleAccountWebhook(ctx, "piti_own", acct.AccountID, h, body); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("webhook after removal: %v", err)
	}
	// The route to the removed account is deleted with an audit row, not left to fail at the till (CORE-38 review 5).
	if n := p.count(t, p.b.biz, `select count(*) from payment_routes where provider_code = 'piti_own' and business_id = $1`, p.b.biz); n != 0 {
		t.Fatalf("routes to the removed account: %d", n)
	}
	if n := p.count(t, p.b.biz, `select count(*) from audit_log where action = 'payment.route_changed' and data->>'reason' = 'keys_removed' and business_id = $1`, p.b.biz); n != 1 {
		t.Fatalf("route reset audit rows: %d", n)
	}
	if it, err := p.charge(p.b, 9_000); err == nil && it.ProviderCode == "piti_own" {
		t.Fatalf("charge after removal went to the removed account: %+v", it)
	}
}

func TestPitiOwnNeedsModuleAndMasterKey(t *testing.T) {
	w := newSalesWorld(t)
	run := tenant.New(w.d.App)
	svc := payments.NewIntents(run, payments.IntentOptions{Provider: provider.Mock{Secret: []byte(qrisSecret)}, Simulator: true,
		Providers: []provider.Provider{provider.NewPiti(provider.PitiConfig{Code: provider.PitiOwnCode})}})
	// No master key: own keys are off and say so; no platform key: onboarding is off.
	if _, err := svc.EnsureOwn(context.Background(), w.a.biz); !sameCode(err, paymentsapi.ErrPitiOff) {
		t.Fatalf("no master key: %v", err)
	}
	if _, _, err := svc.CreateMerchant(context.Background(), w.a.biz, paymentsapi.NewMerchant{Name: "X", OwnerName: "Yy", OwnerEmail: "a@example.test"}, paymentsapi.Actor{}); !sameCode(err, paymentsapi.ErrPitiOff) {
		t.Fatalf("no platform key: %v", err)
	}
	if m, err := svc.Merchant(context.Background(), w.a.biz); err != nil || m.Configured || m.Registered {
		t.Fatalf("merchant view: %+v %v", m, err)
	}
}
