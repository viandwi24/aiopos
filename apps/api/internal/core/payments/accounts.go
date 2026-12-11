// Piti sub-merchant onboarding for a business (CORE-38, ADR-0023): the business becomes a sub-merchant under the
// platform account, fills in the verification, and QRIS routes to it once Piti has approved it. Piti calls run
// outside any transaction; a retry of "create" names the same merchant (a stable Idempotency-Key per account).

package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
)

var _ api.PitiAccounts = (*IntentService)(nil)

// pitiCallTimeout bounds one call to Piti from the admin (the till's charge has its own, shorter limit).
const pitiCallTimeout = 20 * time.Second

// pitiNearLimit: at this many sub-merchants (90% of Piti's documented 100) a warning is logged (ADR-0023 point 6).
const pitiNearLimit = 90

// platformPiti returns the platform instance, or ErrPitiOff when this server has no platform key.
func (s *IntentService) platformPiti() (*provider.Piti, error) {
	p, ok := s.reg.get(provider.PitiCode).(*provider.Piti)
	if !ok || p == nil {
		return nil, api.ErrPitiOff
	}
	return p, nil
}

func (s *IntentService) merchants() (*provider.PitiMerchants, *provider.Piti, error) {
	p, err := s.platformPiti()
	if err != nil {
		return nil, nil, err
	}
	m, err := p.Merchants()
	if err != nil {
		return nil, nil, api.ErrPitiOff
	}
	return m, p, nil
}

// pitiError turns a failed call to Piti into the problem the owner sees. Piti's own message is passed on for a
// refusal (it says what is wrong with the data); a key or network problem is ours and is not detailed.
func (s *IntentService) pitiError(op string, err error) error {
	var pe *provider.PitiError
	if errors.As(err, &pe) {
		switch {
		case pe.Status == http.StatusUnauthorized || pe.Status == http.StatusForbidden:
			s.opt.Log.Error("piti refused our key", "op", op, "status", pe.Status, "code", pe.Code)
			return api.ErrPitiOff.WithDetail("Server tidak bisa masuk ke Piti. Hubungi admin platform.")
		case pe.Status == http.StatusConflict && pe.Code == "payout_account_dashboard":
			return api.ErrPitiRejected.WithDetail("Rekening pencairan yang sudah terverifikasi hanya bisa diubah lewat dashboard Piti.")
		case pe.Status >= 400 && pe.Status < 500 && pe.Status != http.StatusTooManyRequests:
			s.opt.Log.Info("piti refused a request", "op", op, "status", pe.Status, "code", pe.Code)
			detail := pe.Message
			if detail == "" {
				detail = "Piti menolak permintaan (" + pe.Code + ")."
			}
			return api.ErrPitiRejected.WithDetail("%s", detail)
		}
	}
	s.opt.Log.Warn("piti call failed", "op", op, "err", err)
	return api.ErrPitiUnreachable
}

func toMerchant(configured bool, a store.PaymentProviderAccount) api.Merchant {
	m := api.Merchant{Configured: configured, Registered: a.MerchantRef.Valid, AccountID: a.ID, AccountStatus: a.Status, MerchantRef: a.MerchantRef.String,
		Kind: a.MerchantKind.String, MerchantStatus: a.MerchantStatus.String, VerificationStatus: a.VerificationStatus.String,
		AgreementStatus: a.AgreementStatus.String, NMID: a.Nmid.String, Mode: a.Mode.String, LastSyncedAt: a.LastSyncedAt}
	return m
}

func (s *IntentService) loadAccount(ctx context.Context, businessID uuid.UUID, code string) (store.PaymentProviderAccount, bool, error) {
	var a store.PaymentProviderAccount
	found := false
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		r, err := store.New(tx).GetAccount(ctx, store.GetAccountParams{BusinessID: businessID, ProviderCode: code})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		a, found = r, err == nil
		return err
	})
	return a, found, err
}

// Merchant implements api.PitiAccounts: our row only, no call to Piti.
func (s *IntentService) Merchant(ctx context.Context, businessID uuid.UUID) (api.Merchant, error) {
	_, err := s.platformPiti()
	configured := err == nil
	a, found, err := s.loadAccount(ctx, businessID, provider.PitiCode)
	if err != nil {
		return api.Merchant{}, err
	}
	if !found {
		return api.Merchant{Configured: configured}, nil
	}
	return toMerchant(configured, a), nil
}

func validEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && len(e) <= 120
}

// CreateMerchant implements api.PitiAccounts. created is false when the business was already registered.
func (s *IntentService) CreateMerchant(ctx context.Context, businessID uuid.UUID, in api.NewMerchant, by api.Actor) (api.Merchant, bool, error) {
	mc, p, err := s.merchants()
	if err != nil {
		return api.Merchant{}, false, err
	}
	if in.Kind == "" {
		in.Kind = "mandiri" // ADR-0023: every business here is its own legal owner; "cabang" is for outlets of the parent account
	}
	in.Name, in.DisplayName = strings.TrimSpace(in.Name), strings.TrimSpace(in.DisplayName)
	in.OwnerName, in.OwnerEmail = strings.TrimSpace(in.OwnerName), strings.TrimSpace(in.OwnerEmail)
	if in.Kind != "mandiri" {
		return api.Merchant{}, false, api.ErrPitiBadInput.WithField("kind", "invalid", "Hanya jenis mandiri yang bisa didaftarkan dari aplikasi.")
	}
	switch {
	case len([]rune(in.Name)) < 2 || len([]rune(in.Name)) > 100:
		return api.Merchant{}, false, api.ErrPitiBadInput.WithField("name", "invalid", "Nama usaha 2 sampai 100 karakter.")
	case len([]rune(in.DisplayName)) > 100:
		return api.Merchant{}, false, api.ErrPitiBadInput.WithField("display_name", "invalid", "Nama tampilan paling banyak 100 karakter.")
	case len([]rune(in.OwnerName)) < 2 || len([]rune(in.OwnerName)) > 120:
		return api.Merchant{}, false, api.ErrPitiBadInput.WithField("owner_name", "invalid", "Nama penanda tangan perjanjian 2 sampai 120 karakter.")
	case !validEmail(in.OwnerEmail):
		return api.Merchant{}, false, api.ErrPitiBadInput.WithField("owner_email", "invalid", "Email penanda tangan tidak valid.")
	}

	// The platform account holds at most 100 sub-merchants (Piti): one person must not be able to use them up
	// (ADR-0023 consequences). Registering needs a person whose email or phone is verified, at most
	// maxRegistrationsPerUser businesses per user account, and a rate limit; everything is audited.
	var acct store.PaymentProviderAccount
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		id, _ := uuid.NewV7()
		var err error
		acct, err = store.New(tx).UpsertAccount(ctx, store.UpsertAccountParams{ID: id, BusinessID: businessID, ProviderCode: provider.PitiCode})
		return err
	})
	if err != nil {
		return api.Merchant{}, false, fmt.Errorf("prepare piti account: %w", err)
	}
	if acct.MerchantRef.Valid {
		return toMerchant(true, acct), false, nil
	}
	if err := s.checkRegistrationAllowed(ctx, businessID, by); err != nil {
		return api.Merchant{}, false, err
	}

	cctx, cancel := context.WithTimeout(ctx, pitiCallTimeout)
	defer cancel()
	// The key is stable per account: a retry after a crash between Piti's answer and our save names the same merchant.
	mch, err := mc.Create(cctx, "mch-"+acct.ID.String(), provider.PitiNewMerchant{Kind: in.Kind, Name: in.Name, DisplayName: in.DisplayName,
		OwnerName: in.OwnerName, OwnerEmail: in.OwnerEmail})
	if err != nil {
		return api.Merchant{}, false, s.pitiError("merchant.create", err)
	}
	out, err := s.storeMerchant(ctx, businessID, p, mch, by, api.AuditPitiMerchantCreated, map[string]any{"kind": mch.Kind, "merchant_ref": mch.ID})
	if err != nil {
		return api.Merchant{}, false, err
	}
	if by.UserID.Valid {
		if err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
			return store.New(tx).SetAccountRegisteredBy(ctx, store.SetAccountRegisteredByParams{UserID: by.UserID, BusinessID: businessID, ProviderCode: provider.PitiCode})
		}); err != nil {
			s.opt.Log.Warn("piti registration owner not stored", "err", err)
		}
	}
	s.warnNearLimit(ctx, mc)
	return out, true, nil
}

// warnNearLimit logs a warning when the platform account is close to Piti's documented ceiling of 100 sub-merchants.
// Best effort: a failure to count is not a failure to register.
func (s *IntentService) warnNearLimit(ctx context.Context, mc *provider.PitiMerchants) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pitiCallTimeout)
	defer cancel()
	n, err := mc.Count(cctx)
	if err != nil {
		s.opt.Log.Warn("piti sub-merchant count unavailable", "err", err)
		return
	}
	if n >= pitiNearLimit {
		s.opt.Log.Warn("piti sub-merchant limit is near", "count", n, "limit", provider.PitiMaxSubMerchants)
	}
}

// accountStatusFor decides whether QRIS may route to the sub-merchant: it is live, or it is a sandbox merchant
// under a test key (the demo and staging flow). Anything else waits for Piti's approval.
func accountStatusFor(m provider.PitiMerchant, p *provider.Piti) (status, mode string) {
	switch m.Status {
	case "live":
		return api.AccountActive, "live"
	case "sandbox":
		if p.KeyMode() == "test" {
			return api.AccountActive, "test"
		}
		return api.AccountPending, "test"
	case "suspended":
		return api.AccountSuspended, "live"
	}
	return api.AccountPending, "test"
}

// storeMerchant saves Piti's view of the sub-merchant and audits the change, in one transaction.
func (s *IntentService) storeMerchant(ctx context.Context, businessID uuid.UUID, p *provider.Piti, m provider.PitiMerchant, by api.Actor, action string, data map[string]any) (api.Merchant, error) {
	status, mode := accountStatusFor(m, p)
	var out store.PaymentProviderAccount
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		prm := store.SetAccountMerchantParams{BusinessID: businessID, ProviderCode: provider.PitiCode,
			MerchantRef: pgtype.Text{String: m.ID, Valid: true}, MerchantKind: pgtype.Text{String: m.Kind, Valid: true},
			MerchantStatus: pgtype.Text{String: m.Status, Valid: true}, VerificationStatus: pgtype.Text{String: m.VerificationStatus, Valid: true},
			Mode: pgtype.Text{String: mode, Valid: true}, Status: status}
		if m.Agreement != nil {
			prm.AgreementStatus = pgtype.Text{String: m.Agreement.Status, Valid: true}
		}
		if m.NMID != nil && *m.NMID != "" {
			prm.Nmid = pgtype.Text{String: *m.NMID, Valid: true}
		}
		prev, perr := q.GetAccountForUpdate(ctx, store.GetAccountForUpdateParams{BusinessID: businessID, ProviderCode: provider.PitiCode})
		var err error
		if out, err = q.SetAccountMerchant(ctx, prm); err != nil {
			return fmt.Errorf("store merchant: %w", err)
		}
		if action == "" {
			// A change Piti made on its side (approved, rejected, signed, live, suspended) is written down for the owner.
			if perr == nil && (prev.MerchantStatus != out.MerchantStatus || prev.VerificationStatus != out.VerificationStatus ||
				prev.AgreementStatus != out.AgreementStatus || prev.Status != out.Status) {
				return s.auditAccount(ctx, q, businessID, by, api.AuditPitiMerchantStatus, out.ID, map[string]any{
					"merchant_status": out.MerchantStatus.String, "verification_status": out.VerificationStatus.String,
					"agreement_status": out.AgreementStatus.String, "account_status": out.Status,
					"was_merchant_status": prev.MerchantStatus.String, "was_verification_status": prev.VerificationStatus.String,
					"was_agreement_status": prev.AgreementStatus.String, "was_account_status": prev.Status})
			}
			return nil
		}
		return s.auditAccount(ctx, q, businessID, by, action, out.ID, data)
	})
	if err != nil {
		return api.Merchant{}, err
	}
	return toMerchant(true, out), nil
}

func (s *IntentService) auditAccount(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, accountID uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID,
		Action: action, TargetType: pgtype.Text{String: "payment_provider_account", Valid: true}, TargetID: uuid.NullUUID{UUID: accountID, Valid: true}, Data: raw})
}

// merchantRef is the Piti id of the business's sub-merchant, or ErrPitiNoMerchant.
func (s *IntentService) merchantRef(ctx context.Context, businessID uuid.UUID) (string, error) {
	a, found, err := s.loadAccount(ctx, businessID, provider.PitiCode)
	if err != nil {
		return "", err
	}
	if !found || !a.MerchantRef.Valid {
		return "", api.ErrPitiNoMerchant
	}
	return a.MerchantRef.String, nil
}

// RefreshMerchant implements api.PitiAccounts: reads the merchant from Piti into our row.
func (s *IntentService) RefreshMerchant(ctx context.Context, businessID uuid.UUID) (api.Merchant, error) {
	mc, p, err := s.merchants()
	if err != nil {
		return api.Merchant{}, err
	}
	ref, err := s.merchantRef(ctx, businessID)
	if err != nil {
		return api.Merchant{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, pitiCallTimeout)
	defer cancel()
	m, err := mc.Get(cctx, ref)
	if err != nil {
		return api.Merchant{}, s.pitiError("merchant.get", err)
	}
	return s.storeMerchant(ctx, businessID, p, m, api.Actor{}, "", nil)
}

// MerchantVerification implements api.PitiAccounts.
func (s *IntentService) MerchantVerification(ctx context.Context, businessID uuid.UUID) (api.Verification, error) {
	return s.verificationCall(ctx, businessID, "verification.get", func(cctx context.Context, mc *provider.PitiMerchants, ref string) (provider.PitiVerification, error) {
		return mc.Verification(cctx, ref)
	})
}

func (s *IntentService) verificationCall(ctx context.Context, businessID uuid.UUID, op string,
	fn func(context.Context, *provider.PitiMerchants, string) (provider.PitiVerification, error)) (api.Verification, error) {
	mc, _, err := s.merchants()
	if err != nil {
		return api.Verification{}, err
	}
	ref, err := s.merchantRef(ctx, businessID)
	if err != nil {
		return api.Verification{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, pitiCallTimeout)
	defer cancel()
	v, err := fn(cctx, mc, ref)
	if err != nil {
		return api.Verification{}, s.pitiError(op, err)
	}
	return toVerification(v), nil
}

func toVerification(v provider.PitiVerification) api.Verification {
	out := api.Verification{Status: v.Status, Missing: v.Missing, SubmittedAt: v.SubmittedAt, ReviewedAt: v.ReviewedAt,
		Steps: []api.VerificationStep{}, Documents: []api.VerificationDocument{}, ReviewItems: []api.ReviewItem{}}
	if out.Missing == nil {
		out.Missing = []string{}
	}
	if v.BusinessType != nil {
		out.BusinessType = *v.BusinessType
	}
	if v.ReviewNote != nil {
		out.ReviewNote = *v.ReviewNote
	}
	for _, st := range v.Steps {
		step := api.VerificationStep{Key: st.Key, Title: st.Title, Complete: st.Complete, Missing: st.Missing}
		if step.Missing == nil {
			step.Missing = []string{}
		}
		if st.FixNote != nil {
			step.FixNote = *st.FixNote
		}
		out.Steps = append(out.Steps, step)
	}
	for _, d := range v.Documents {
		out.Documents = append(out.Documents, api.VerificationDocument{ID: d.ID, Kind: d.Kind, Filename: d.Filename, ContentType: d.ContentType, Size: d.Size, CreatedAt: d.CreatedAt})
	}
	if v.PayoutAccount != nil {
		po := &api.PayoutAccount{Bank: v.PayoutAccount.Bank, BankName: v.PayoutAccount.BankName, AccountNumber: v.PayoutAccount.AccountNumber,
			HolderName: v.PayoutAccount.HolderName, Status: v.PayoutAccount.Status}
		if v.PayoutAccount.Note != nil {
			po.Note = *v.PayoutAccount.Note
		}
		out.Payout = po
	}
	for _, it := range v.ReviewItems {
		out.ReviewItems = append(out.ReviewItems, api.ReviewItem{Step: it.Step, Note: it.Note})
	}
	return out
}

// auditOnly writes an audit row of the account in its own short transaction (the Piti call already happened).
func (s *IntentService) auditOnly(ctx context.Context, businessID uuid.UUID, by api.Actor, action string, data map[string]any) {
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		a, err := q.GetAccount(ctx, store.GetAccountParams{BusinessID: businessID, ProviderCode: provider.PitiCode})
		if err != nil {
			return err
		}
		return s.auditAccount(ctx, q, businessID, by, action, a.ID, data)
	})
	if err != nil {
		s.opt.Log.Warn("audit of a piti account change failed", "action", action, "err", err)
	}
}

// SubmitVerification implements api.PitiAccounts: sends the verification to Piti's team, then refreshes our row.
func (s *IntentService) SubmitVerification(ctx context.Context, businessID uuid.UUID, by api.Actor) (api.Verification, error) {
	v, err := s.verificationCall(ctx, businessID, "verification.submit", func(cctx context.Context, mc *provider.PitiMerchants, ref string) (provider.PitiVerification, error) {
		return mc.Submit(cctx, ref)
	})
	if err != nil {
		return v, err
	}
	s.auditOnly(ctx, businessID, by, api.AuditPitiMerchantSubmit, map[string]any{"status": v.Status})
	if _, rerr := s.RefreshMerchant(ctx, businessID); rerr != nil {
		s.opt.Log.Warn("refresh after submit failed", "err", rerr)
	}
	return v, nil
}

// RequestAgreement implements api.PitiAccounts: Piti emails the agreement link (30 days, no account needed).
func (s *IntentService) RequestAgreement(ctx context.Context, businessID uuid.UUID, name, email string, by api.Actor) (api.MerchantAgreement, error) {
	mc, p, err := s.merchants()
	if err != nil {
		return api.MerchantAgreement{}, err
	}
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	if (email != "" && !validEmail(email)) || len([]rune(name)) > 120 {
		return api.MerchantAgreement{}, api.ErrPitiBadInput.WithField("email", "invalid", "Nama atau email penanda tangan tidak valid.")
	}
	ref, err := s.merchantRef(ctx, businessID)
	if err != nil {
		return api.MerchantAgreement{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, pitiCallTimeout)
	defer cancel()
	m, err := mc.SignLink(cctx, ref, name, email)
	if err != nil {
		return api.MerchantAgreement{}, s.pitiError("agreement.sign_link", err)
	}
	if _, err := s.storeMerchant(ctx, businessID, p, m, by, api.AuditPitiAgreementRequest, map[string]any{"merchant_ref": m.ID}); err != nil {
		return api.MerchantAgreement{}, err
	}
	out := api.MerchantAgreement{}
	if m.Agreement != nil {
		out = api.MerchantAgreement{Status: m.Agreement.Status, Number: m.Agreement.Number, LinkSentAt: m.Agreement.LinkSentAt, LinkExpiresAt: m.Agreement.LinkExpiresAt}
	}
	return out, nil
}
