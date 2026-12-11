// Own gateway keys of a business (module payments.piti_own, ADR-0023): the owner enters the API key and the webhook
// secret of their own Piti account. Both are sealed with AES-256-GCM under the master key before they reach the
// database; the API shows only the last 4 characters of the API key; nothing logs a key.

package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/tenant"
)

// ownWebhookPath is the address the owner pastes into the Piti dashboard (the server adds its public origin).
func ownWebhookPath(id uuid.UUID) string { return "/v1/webhooks/payments/piti/" + id.String() }

// requireOwnModule refuses (409 module_not_active) when the module is off for the business.
func (s *IntentService) requireOwnModule(ctx context.Context, businessID uuid.UUID) error {
	if s.opt.Modules == nil {
		return nil
	}
	return s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.opt.Modules.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
		if err != nil {
			return err
		}
		if !on[api.ModulePitiOwn] {
			return api.ErrPitiModuleOff
		}
		return nil
	})
}

func (s *IntentService) ownView(a store.PaymentProviderAccount, found bool, conn *api.Connection) api.OwnAccount {
	v := api.OwnAccount{Enabled: s.opt.Secrets.Enabled(), Connection: conn}
	if !found {
		return v
	}
	v.Exists, v.AccountID, v.Status = true, a.ID, a.Status
	v.KeyConfigured = len(a.CredentialsCiphertext) > 0
	v.APIKeyLast4, v.Mode, v.SecretSet = a.ApiKeyLast4.String, a.Mode.String, len(a.WebhookSecretCiphertext) > 0
	v.WebhookPath = ownWebhookPath(a.ID)
	return v
}

// Own implements api.PitiAccounts.
func (s *IntentService) Own(ctx context.Context, businessID uuid.UUID) (api.OwnAccount, error) {
	if err := s.requireOwnModule(ctx, businessID); err != nil {
		return api.OwnAccount{}, err
	}
	a, found, err := s.loadAccount(ctx, businessID, provider.PitiOwnCode)
	if err != nil {
		return api.OwnAccount{}, err
	}
	return s.ownView(a, found, nil), nil
}

// EnsureOwn implements api.PitiAccounts: creates the account row so its webhook address exists before the keys do
// (Piti shows the signing secret when the URL is saved, so the owner needs the address first).
func (s *IntentService) EnsureOwn(ctx context.Context, businessID uuid.UUID) (api.OwnAccount, error) {
	if err := s.requireOwnModule(ctx, businessID); err != nil {
		return api.OwnAccount{}, err
	}
	if !s.opt.Secrets.Enabled() {
		return api.OwnAccount{}, api.ErrPitiOff.WithDetail("Server ini belum bisa menyimpan kunci milik usaha.")
	}
	var a store.PaymentProviderAccount
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		id, _ := uuid.NewV7()
		var err error
		a, err = store.New(tx).UpsertAccount(ctx, store.UpsertAccountParams{ID: id, BusinessID: businessID, ProviderCode: provider.PitiOwnCode})
		return err
	})
	if err != nil {
		return api.OwnAccount{}, fmt.Errorf("prepare own account: %w", err)
	}
	return s.ownView(a, true, nil), nil
}

// SaveOwnKeys implements api.PitiAccounts: seals and stores the keys, then tests them. The account becomes
// active only when the test passes and a webhook secret is stored (without it a payment is never confirmed).
func (s *IntentService) SaveOwnKeys(ctx context.Context, businessID uuid.UUID, keys api.OwnKeys, by api.Actor) (api.OwnAccount, error) {
	if err := s.requireOwnModule(ctx, businessID); err != nil {
		return api.OwnAccount{}, err
	}
	if !s.opt.Secrets.Enabled() {
		return api.OwnAccount{}, api.ErrPitiOff.WithDetail("Server ini belum bisa menyimpan kunci milik usaha.")
	}
	keys.APIKey, keys.WebhookSecret = strings.TrimSpace(keys.APIKey), strings.TrimSpace(keys.WebhookSecret)
	mode, ok := provider.PitiKeyMode(keys.APIKey)
	if !ok || len(keys.APIKey) > 200 {
		return api.OwnAccount{}, api.ErrPitiBadKeys.WithField("api_key", "invalid", "Kunci API Piti diawali lbp_test_ atau lbp_live_.")
	}
	if keys.WebhookSecret != "" && (!strings.HasPrefix(keys.WebhookSecret, "whsec_") || len(keys.WebhookSecret) > 200) {
		return api.OwnAccount{}, api.ErrPitiBadKeys.WithField("webhook_secret", "invalid", "Rahasia webhook Piti diawali whsec_.")
	}

	var saved store.PaymentProviderAccount
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		id, _ := uuid.NewV7()
		cur, err := q.UpsertAccount(ctx, store.UpsertAccountParams{ID: id, BusinessID: businessID, ProviderCode: provider.PitiOwnCode})
		if err != nil {
			return err
		}
		secret := []byte(keys.WebhookSecret)
		if len(secret) == 0 && len(cur.WebhookSecretCiphertext) > 0 && cur.CredentialsKeyID.Valid {
			// Keep the stored secret: re-seal it under the active key together with the new API key.
			if secret, err = s.opt.Secrets.Open(cur.CredentialsKeyID.String, cur.WebhookSecretCiphertext, secretContext(cur.BusinessID, cur.ID, colWebhookSecret)); err != nil {
				return fmt.Errorf("reseal webhook secret: %w", err)
			}
		}
		keyID, apiCT, err := s.opt.Secrets.Seal([]byte(keys.APIKey), secretContext(cur.BusinessID, cur.ID, colAPIKey))
		if err != nil {
			return fmt.Errorf("seal api key: %w", err)
		}
		prm := store.SetAccountCredentialsParams{BusinessID: businessID, ProviderCode: provider.PitiOwnCode, CredentialsCiphertext: apiCT,
			CredentialsKeyID: pgtype.Text{String: keyID, Valid: true}, ApiKeyLast4: pgtype.Text{String: keys.APIKey[len(keys.APIKey)-4:], Valid: true},
			Mode: pgtype.Text{String: mode, Valid: true}, Status: api.AccountPending}
		if len(secret) > 0 {
			_, sec, err := s.opt.Secrets.Seal(secret, secretContext(cur.BusinessID, cur.ID, colWebhookSecret)) // same active key id as the API key
			if err != nil {
				return fmt.Errorf("seal webhook secret: %w", err)
			}
			prm.WebhookSecretCiphertext = sec
		}
		if saved, err = q.SetAccountCredentials(ctx, prm); err != nil {
			return fmt.Errorf("store credentials: %w", err)
		}
		return s.auditAccount(ctx, q, businessID, by, api.AuditPitiKeysSaved, saved.ID, map[string]any{"mode": mode, "api_key_last4": saved.ApiKeyLast4.String, "secret_set": len(prm.WebhookSecretCiphertext) > 0})
	})
	if err != nil {
		return api.OwnAccount{}, err
	}
	return s.testOwn(ctx, businessID, saved)
}

// TestOwn implements api.PitiAccounts.
func (s *IntentService) TestOwn(ctx context.Context, businessID uuid.UUID) (api.OwnAccount, error) {
	if err := s.requireOwnModule(ctx, businessID); err != nil {
		return api.OwnAccount{}, err
	}
	a, found, err := s.loadAccount(ctx, businessID, provider.PitiOwnCode)
	if err != nil {
		return api.OwnAccount{}, err
	}
	if !found || len(a.CredentialsCiphertext) == 0 {
		return api.OwnAccount{}, api.ErrPitiBadKeys.WithDetail("Belum ada kunci yang disimpan.")
	}
	return s.testOwn(ctx, businessID, a)
}

// testOwn calls Piti (GET /v1/webhooks) with the stored keys and moves the account to active or pending.
func (s *IntentService) testOwn(ctx context.Context, businessID uuid.UUID, a store.PaymentProviderAccount) (api.OwnAccount, error) {
	base, ok := s.reg.get(provider.PitiOwnCode).(provider.AccountBound)
	if !ok {
		return api.OwnAccount{}, api.ErrPitiOff
	}
	acct, err := s.accountOf(a)
	if err != nil {
		s.opt.Log.Error("own keys cannot be opened", "business_id", businessID, "err", err)
		return api.OwnAccount{}, api.ErrPitiBadKeys.WithDetail("Kunci tersimpan tidak bisa dibuka. Masukkan ulang kunci Piti.")
	}
	bound, err := base.ForAccount(acct)
	if err != nil {
		return api.OwnAccount{}, api.ErrPitiBadKeys.WithDetail("Kunci API belum diisi.")
	}
	cctx, cancel := context.WithTimeout(ctx, pitiCallTimeout)
	defer cancel()
	conn := &api.Connection{TestedAt: time.Now().UTC()}
	piti := bound.(*provider.Piti)
	info, terr := piti.TestConnection(cctx)
	status := api.AccountPending
	switch {
	case terr == nil:
		conn.OK = true
		conn.WebhookURLSet = info.URL != ""
		conn.WebhookMatches = info.URL != "" && strings.HasSuffix(info.URL, ownWebhookPath(a.ID))
		conn.Message = "Kunci diterima Piti."
		if s.opt.SkipWebhookCheck { // the dev fake has no dashboard: it accepts any address and secret
			conn.WebhookURLSet, conn.WebhookMatches, conn.SecretVerified = true, true, len(a.WebhookSecretCiphertext) > 0
			if conn.SecretVerified {
				status = api.AccountActive
			} else {
				conn.Message = "Kunci diterima Piti, tetapi rahasia webhook belum diisi."
			}
			break
		}
		mode, _ := provider.PitiKeyMode(acct.APIKey)
		switch {
		case s.opt.Production && mode == "test":
			conn.Message = "Kunci uji tidak dipakai di produksi. Masukkan kunci live (lbp_live_...)."
		case !conn.WebhookURLSet:
			conn.Message = "Alamat webhook belum diisi di Piti. Tempel alamat webhook akun ini di dashboard Piti (Developer > Webhook), lalu uji lagi."
		case !conn.WebhookMatches:
			conn.Message = "Alamat webhook di Piti belum sama dengan alamat akun ini. Samakan dengan alamat yang tertera, lalu uji lagi."
		case len(a.WebhookSecretCiphertext) == 0:
			conn.Message = "Kunci diterima Piti, tetapi rahasia webhook belum diisi."
		default:
			// Piti sends a signed webhook.test to the saved address: what our endpoint answers proves the secret.
			res, werr := piti.TestWebhook(cctx)
			var pe *provider.PitiError
			switch {
			case werr == nil && res.StatusCode >= 200 && res.StatusCode < 300:
				conn.SecretVerified = true
				conn.Message = "Kunci, alamat webhook, dan rahasia cocok."
				status = api.AccountActive
			case werr == nil && res.StatusCode == http.StatusUnauthorized:
				conn.Message = "Rahasia webhook yang Anda isi tidak cocok dengan rahasia di Piti. Salin ulang rahasia whsec_ dari dashboard Piti."
			case werr == nil:
				conn.Message = "Piti tidak bisa menjangkau alamat webhook (server menjawab " + fmt.Sprint(res.StatusCode) + "). Periksa alamat dan coba lagi."
			case errors.As(werr, &pe) && pe.Code == "read_only_key":
				conn.Message = "Kunci ini hanya-baca. Buat kunci dengan izin tulis di dashboard Piti agar bisa membuat tagihan."
			case errors.As(werr, &pe) && pe.Code == "no_webhook":
				conn.WebhookURLSet, conn.WebhookMatches = false, false
				conn.Message = "Alamat webhook belum diisi di Piti."
			default:
				conn.Message = "Piti tidak bisa menguji webhook sekarang. Coba lagi nanti."
				status = a.Status // an outage proves nothing: leave the account as it was
			}
		}
	case errors.Is(terr, provider.ErrNotConfigured):
		conn.Message = "Piti menolak kunci ini. Periksa kunci API dan modenya."
	default:
		var pe *provider.PitiError
		if errors.As(terr, &pe) {
			conn.Message = "Piti menjawab " + fmt.Sprint(pe.Status) + ". Coba lagi nanti."
		} else {
			conn.Message = "Piti tidak terjangkau. Coba lagi nanti."
		}
		s.opt.Log.Warn("piti connection test failed", "business_id", businessID, "err", terr)
		status = a.Status // a Piti outage proves nothing about the keys: leave the account as it was
	}
	if err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		return store.New(tx).SetAccountStatus(ctx, store.SetAccountStatusParams{BusinessID: businessID, ProviderCode: provider.PitiOwnCode, Status: status})
	}); err != nil {
		return api.OwnAccount{}, err
	}
	a.Status = status
	return s.ownView(a, true, conn), nil
}

// RemoveOwnKeys implements api.PitiAccounts: the keys are wiped and the account suspended, so routes stop using it.
// The row stays (its id is the webhook address, and old charges point at the provider code).
func (s *IntentService) RemoveOwnKeys(ctx context.Context, businessID uuid.UUID, by api.Actor) (api.OwnAccount, error) {
	if err := s.requireOwnModule(ctx, businessID); err != nil {
		return api.OwnAccount{}, err
	}
	var out store.PaymentProviderAccount
	found := false
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.GetAccountForUpdate(ctx, store.GetAccountForUpdateParams{BusinessID: businessID, ProviderCode: provider.PitiOwnCode}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		var err error
		if out, err = q.ClearAccountCredentials(ctx, store.ClearAccountCredentialsParams{BusinessID: businessID, ProviderCode: provider.PitiOwnCode}); err != nil {
			return err
		}
		found = true
		// A route that still names the account would leave every QRIS sale at the till refused: reset it, so the method
		// goes back to the server default, and say so in the audit log.
		methods, err := q.DeleteRoutesToProvider(ctx, store.DeleteRoutesToProviderParams{BusinessID: businessID, ProviderCode: provider.PitiOwnCode})
		if err != nil {
			return err
		}
		for _, m := range methods {
			raw, _ := json.Marshal(map[string]any{"method_code": m, "primary": "", "reason": "keys_removed", "was": provider.PitiOwnCode})
			if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID,
				Action: api.AuditRouteChanged, TargetType: pgtype.Text{String: "payment_method", Valid: true}, Data: raw}); err != nil {
				return err
			}
		}
		return s.auditAccount(ctx, q, businessID, by, api.AuditPitiKeysRemoved, out.ID, map[string]any{"routes_reset": len(methods)})
	})
	if err != nil {
		return api.OwnAccount{}, err
	}
	return s.ownView(out, found, nil), nil
}

// HandleAccountWebhook implements api.AccountWebhooks: the notification of one own-keys account, verified with that
// account's decrypted secret. The business is the account's, never the body's.
func (s *IntentService) HandleAccountWebhook(ctx context.Context, providerCode string, accountID uuid.UUID, h http.Header, body []byte) error {
	ab, ok := s.reg.get(providerCode).(provider.AccountBound)
	if !ok || providerCode != provider.PitiOwnCode {
		return api.ErrProviderUnknown
	}
	var acct store.PaymentProviderAccount
	err := s.run.LookupTx(ctx, tenant.Lookup{PaymentAccountID: accountID.String()}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		acct, err = store.New(tx).GetAccountForWebhook(ctx, store.GetAccountForWebhookParams{ID: accountID, ProviderCode: providerCode})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrInvalidSignature // the same answer as a bad signature: a stranger cannot tell which ids exist
	}
	if err != nil {
		return fmt.Errorf("webhook account: %w", err)
	}
	a, err := s.accountOf(acct)
	if err != nil {
		s.opt.Log.Error("own keys cannot be opened for a webhook", "account_id", accountID, "err", err)
		return api.ErrInvalidSignature
	}
	bound, err := ab.ForAccount(a)
	if err != nil {
		return api.ErrInvalidSignature // keys were removed: nothing can verify it
	}
	return s.handleWebhook(ctx, bound, providerCode, webhookScope{AccountID: accountID, BusinessID: acct.BusinessID}, h, body)
}

var _ api.AccountWebhooks = (*IntentService)(nil)
