// Binding account-aware providers to a business (CORE-38, ADR-0023): the registry holds one template per code;
// the charge flow calls the instance bound to the business's account.

package payments

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/tenant"
)

// moduleOf is the module that must be on for a provider code, when it is gated by one.
var moduleOf = map[string]string{provider.PitiOwnCode: api.ModulePitiOwn}

// accountReadyMessage is what the owner reads when QRIS cannot be routed to an account-bound provider.
func accountReadyMessage(code string) string {
	if code == provider.PitiOwnCode {
		return "QRIS belum bisa dipakai: kunci Piti milik sendiri belum aktif. Pakai metode lain, atau minta pemilik memeriksa Lainnya > Pembayaran digital."
	}
	return "QRIS belum bisa dipakai: pendaftaran Piti usaha ini belum aktif. Pakai metode lain, atau minta pemilik menyelesaikannya di Lainnya > Pembayaran digital."
}

// bind returns what to call for code in this business: the registered instance as it is, or, for an
// AccountBound provider, the instance bound to the business's active account. A nil provider comes with an error
// that says why (api.ErrAccountNotReady). Unregistered codes give (nil, nil): the usual "not registered" path.
func (s *IntentService) bind(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, code string) (provider.Provider, error) {
	base := s.reg.get(code)
	ab, ok := base.(provider.AccountBound)
	if !ok {
		return base, nil
	}
	notReady := api.ErrAccountNotReady.WithDetail("%s", accountReadyMessage(code))
	if key := moduleOf[code]; key != "" && s.opt.Modules != nil {
		on, err := s.opt.Modules.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
		if err != nil {
			return nil, fmt.Errorf("read modules: %w", err)
		}
		if !on[key] {
			return nil, notReady
		}
	}
	acct, err := store.New(tx).GetAccount(ctx, store.GetAccountParams{BusinessID: businessID, ProviderCode: code})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notReady
	}
	if err != nil {
		return nil, fmt.Errorf("read account: %w", err)
	}
	if acct.Status != api.AccountActive {
		return nil, notReady
	}
	a, err := s.accountOf(acct)
	if err != nil {
		s.opt.Log.Error("payment account credentials cannot be opened", "provider", code, "business_id", businessID, "err", err)
		return nil, notReady
	}
	bound, err := ab.ForAccount(a)
	if err != nil {
		return nil, notReady
	}
	return bound, nil
}

// accountOf builds the provider's view of an account row, decrypting its own keys when it has any.
func (s *IntentService) accountOf(acct store.PaymentProviderAccount) (provider.Account, error) {
	a := provider.Account{BusinessID: acct.BusinessID, ID: acct.ID, MerchantRef: acct.MerchantRef.String}
	if acct.CredentialsKeyID.Valid && len(acct.CredentialsCiphertext) > 0 {
		key, err := s.opt.Secrets.Open(acct.CredentialsKeyID.String, acct.CredentialsCiphertext, secretContext(acct.BusinessID, acct.ID, colAPIKey))
		if err != nil {
			return a, fmt.Errorf("api key: %w", err)
		}
		a.APIKey = string(key)
		if len(acct.WebhookSecretCiphertext) > 0 {
			sec, err := s.opt.Secrets.Open(acct.CredentialsKeyID.String, acct.WebhookSecretCiphertext, secretContext(acct.BusinessID, acct.ID, colWebhookSecret))
			if err != nil {
				return a, fmt.Errorf("webhook secret: %w", err)
			}
			a.WebhookSecret = string(sec)
		}
	}
	return a, nil
}

// The columns that hold sealed values, and what a seal is bound to (business, account, column): a ciphertext copied
// to another business, another account or the other column does not open (secretbox context).
const (
	colAPIKey        = "api_key"
	colWebhookSecret = "webhook_secret"
)

func secretContext(businessID, accountID uuid.UUID, column string) string {
	return businessID.String() + "|" + accountID.String() + "|" + column
}
