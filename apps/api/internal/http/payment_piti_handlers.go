package http

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	payments "pos/api/internal/core/payments/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// paymentPitiHandlers serves the Piti sub-merchant onboarding and the own-keys screens (CORE-38, ADR-0023). Who may
// call is the route policy's (settings.manage); the module and the keys are the service's.
type paymentPitiHandlers struct {
	svc        payments.PitiAccounts
	publicBase string
}

type apiWithPitiAccounts struct {
	gen.ServerInterface
	*paymentPitiHandlers
}

// maxPitiDocBytes is the largest document Piti takes (the akta, 15 MB) plus the multipart envelope.
const maxPitiDocBytes = 15<<20 + 64<<10

func toGenMerchant(m payments.Merchant) gen.PitiMerchant {
	status := m.AccountStatus
	if status == "" {
		status = "none"
	}
	out := gen.PitiMerchant{Configured: m.Configured, Registered: m.Registered, AccountStatus: gen.PitiMerchantAccountStatus(status),
		MerchantRef: strOrNil(m.MerchantRef), Nmid: strOrNil(m.NMID), LastSyncedAt: m.LastSyncedAt}
	if m.AccountID != uuid.Nil {
		id := m.AccountID
		out.AccountId = &id
	}
	if m.Kind != "" {
		k := gen.PitiMerchantKind(m.Kind)
		out.Kind = &k
	}
	if m.MerchantStatus != "" {
		v := gen.PitiMerchantMerchantStatus(m.MerchantStatus)
		out.MerchantStatus = &v
	}
	if m.VerificationStatus != "" {
		v := gen.PitiMerchantVerificationStatus(m.VerificationStatus)
		out.VerificationStatus = &v
	}
	if m.AgreementStatus != "" {
		v := gen.PitiMerchantAgreementStatus(m.AgreementStatus)
		out.AgreementStatus = &v
	}
	if m.Mode != "" {
		v := gen.PitiMerchantMode(m.Mode)
		out.Mode = &v
	}
	return out
}

func toGenVerification(v payments.Verification) gen.PitiVerification {
	out := gen.PitiVerification{Status: gen.PitiVerificationStatus(v.Status), BusinessType: strOrNil(v.BusinessType), Missing: v.Missing,
		SubmittedAt: v.SubmittedAt, ReviewedAt: v.ReviewedAt, ReviewNote: strOrNil(v.ReviewNote)}
	out.Steps = make([]struct {
		Complete bool     `json:"complete"`
		FixNote  *string  `json:"fix_note"`
		Key      string   `json:"key"`
		Missing  []string `json:"missing"`
		Title    string   `json:"title"`
	}, 0, len(v.Steps))
	for _, st := range v.Steps {
		out.Steps = append(out.Steps, struct {
			Complete bool     `json:"complete"`
			FixNote  *string  `json:"fix_note"`
			Key      string   `json:"key"`
			Missing  []string `json:"missing"`
			Title    string   `json:"title"`
		}{Complete: st.Complete, FixNote: strOrNil(st.FixNote), Key: st.Key, Missing: st.Missing, Title: st.Title})
	}
	out.Documents = make([]struct {
		ContentType string    `json:"content_type"`
		CreatedAt   time.Time `json:"created_at"`
		Filename    string    `json:"filename"`
		Id          string    `json:"id"`
		Kind        string    `json:"kind"`
		Size        int64     `json:"size"`
	}, 0, len(v.Documents))
	for _, d := range v.Documents {
		out.Documents = append(out.Documents, struct {
			ContentType string    `json:"content_type"`
			CreatedAt   time.Time `json:"created_at"`
			Filename    string    `json:"filename"`
			Id          string    `json:"id"`
			Kind        string    `json:"kind"`
			Size        int64     `json:"size"`
		}{ContentType: d.ContentType, CreatedAt: d.CreatedAt, Filename: d.Filename, Id: d.ID, Kind: d.Kind, Size: d.Size})
	}
	out.ReviewItems = make([]struct {
		Note string `json:"note"`
		Step string `json:"step"`
	}, 0, len(v.ReviewItems))
	for _, it := range v.ReviewItems {
		out.ReviewItems = append(out.ReviewItems, struct {
			Note string `json:"note"`
			Step string `json:"step"`
		}{Note: it.Note, Step: it.Step})
	}
	if po := v.Payout; po != nil {
		st := gen.PitiVerificationPayoutAccountStatus(po.Status)
		out.PayoutAccount = &struct {
			AccountNumber *string                                  `json:"account_number,omitempty"`
			Bank          *string                                  `json:"bank,omitempty"`
			BankName      *string                                  `json:"bank_name,omitempty"`
			HolderName    *string                                  `json:"holder_name,omitempty"`
			Note          *string                                  `json:"note"`
			Status        *gen.PitiVerificationPayoutAccountStatus `json:"status,omitempty"`
		}{AccountNumber: &po.AccountNumber, Bank: &po.Bank, BankName: &po.BankName, HolderName: &po.HolderName, Note: strOrNil(po.Note), Status: &st}
	}
	return out
}

func (a apiWithPitiAccounts) GetPaymentsPitiMerchant(w http.ResponseWriter, r *http.Request, _ gen.GetPaymentsPitiMerchantParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	m, err := a.svc.Merchant(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenMerchant(m))
}

func (a apiWithPitiAccounts) PostPaymentsPitiMerchant(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsPitiMerchantParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostPaymentsPitiMerchantJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	nm := payments.NewMerchant{Name: in.Name, OwnerName: in.OwnerName, OwnerEmail: string(in.OwnerEmail)}
	if in.Kind != nil {
		nm.Kind = string(*in.Kind)
	}
	if in.DisplayName != nil {
		nm.DisplayName = *in.DisplayName
	}
	m, created, err := a.svc.CreateMerchant(r.Context(), p.BusinessID, nm, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, toGenMerchant(m))
}

func (a apiWithPitiAccounts) PostPaymentsPitiMerchantRefresh(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsPitiMerchantRefreshParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	m, err := a.svc.RefreshMerchant(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenMerchant(m))
}

func (a apiWithPitiAccounts) GetPaymentsPitiMerchantVerification(w http.ResponseWriter, r *http.Request, _ gen.GetPaymentsPitiMerchantVerificationParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	v, err := a.svc.MerchantVerification(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenVerification(v))
}

func (a apiWithPitiAccounts) PatchPaymentsPitiMerchantVerification(w http.ResponseWriter, r *http.Request, _ gen.PatchPaymentsPitiMerchantVerificationParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	// A free map, not the generated struct: only the fields that were sent are forwarded, and the service whitelists them.
	var fields map[string]any
	if err := decode(r, &fields); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	v, err := a.svc.UpdateVerification(r.Context(), p.BusinessID, fields, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenVerification(v))
}

func (a apiWithPitiAccounts) PostPaymentsPitiMerchantDocuments(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsPitiMerchantDocumentsParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPitiDocBytes)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, apperr.ErrBodyTooLarge)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Kirim berkas sebagai multipart/form-data dengan kolom kind dan file."))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("file", "required", "Pilih berkas PDF, JPEG atau PNG."))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPitiDocBytes))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	v, err := a.svc.UploadDocument(r.Context(), p.BusinessID, payments.Document{Kind: strings.TrimSpace(r.FormValue("kind")), Filename: hdr.Filename, Data: data}, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenVerification(v))
}

func (a apiWithPitiAccounts) PutPaymentsPitiMerchantPayoutAccount(w http.ResponseWriter, r *http.Request, _ gen.PutPaymentsPitiMerchantPayoutAccountParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PutPaymentsPitiMerchantPayoutAccountJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	v, err := a.svc.SetPayoutAccount(r.Context(), p.BusinessID, in.Bank, in.AccountNumber, in.HolderName, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenVerification(v))
}

func (a apiWithPitiAccounts) PostPaymentsPitiMerchantSubmit(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsPitiMerchantSubmitParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	v, err := a.svc.SubmitVerification(r.Context(), p.BusinessID, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenVerification(v))
}

func (a apiWithPitiAccounts) PostPaymentsPitiMerchantAgreementLink(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsPitiMerchantAgreementLinkParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostPaymentsPitiMerchantAgreementLinkJSONRequestBody
	if r.ContentLength != 0 {
		if err := decode(r, &in); err != nil && !errors.Is(err, io.EOF) {
			httpx.WriteProblem(w, r, err)
			return
		}
	}
	name, email := "", ""
	if in.Name != nil {
		name = *in.Name
	}
	if in.Email != nil {
		email = string(*in.Email)
	}
	ag, err := a.svc.RequestAgreement(r.Context(), p.BusinessID, name, email, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.PitiAgreement{Status: gen.PitiAgreementStatus(ag.Status), Number: strOrNil(ag.Number),
		LinkSentAt: ag.LinkSentAt, LinkExpiresAt: ag.LinkExpiresAt})
}

func (a paymentPitiHandlers) toGenOwn(o payments.OwnAccount) gen.PitiOwnAccount {
	out := gen.PitiOwnAccount{Enabled: o.Enabled, Exists: o.Exists, KeyConfigured: o.KeyConfigured, SecretSet: o.SecretSet,
		ApiKeyLast4: strOrNil(o.APIKeyLast4)}
	if o.Exists {
		id := openapi_types.UUID(o.AccountID)
		out.AccountId = &id
		st := gen.PitiOwnAccountStatus(o.Status)
		out.Status = &st
		if o.WebhookPath != "" {
			u := strings.TrimRight(a.publicBase, "/") + o.WebhookPath
			out.WebhookUrl = &u
		}
	}
	if o.Mode != "" {
		m := gen.PitiOwnAccountMode(o.Mode)
		out.Mode = &m
	}
	if c := o.Connection; c != nil {
		out.Connection = &struct {
			Message        string    `json:"message"`
			Ok             bool      `json:"ok"`
			SecretVerified *bool     `json:"secret_verified,omitempty"`
			TestedAt       time.Time `json:"tested_at"`
			WebhookMatches bool      `json:"webhook_matches"`
			WebhookUrlSet  bool      `json:"webhook_url_set"`
		}{Message: c.Message, Ok: c.OK, SecretVerified: &c.SecretVerified, TestedAt: c.TestedAt, WebhookMatches: c.WebhookMatches, WebhookUrlSet: c.WebhookURLSet}
	}
	return out
}

func (a apiWithPitiAccounts) ownReply(w http.ResponseWriter, r *http.Request, o payments.OwnAccount, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, a.toGenOwn(o))
}

func (a apiWithPitiAccounts) GetPaymentsPitiOwn(w http.ResponseWriter, r *http.Request, _ gen.GetPaymentsPitiOwnParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	o, err := a.svc.Own(r.Context(), p.BusinessID)
	a.ownReply(w, r, o, err)
}

func (a apiWithPitiAccounts) PostPaymentsPitiOwn(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsPitiOwnParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	o, err := a.svc.EnsureOwn(r.Context(), p.BusinessID)
	a.ownReply(w, r, o, err)
}

func (a apiWithPitiAccounts) DeletePaymentsPitiOwn(w http.ResponseWriter, r *http.Request, _ gen.DeletePaymentsPitiOwnParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	o, err := a.svc.RemoveOwnKeys(r.Context(), p.BusinessID, paymentsActor(p))
	a.ownReply(w, r, o, err)
}

func (a apiWithPitiAccounts) PutPaymentsPitiOwnKeys(w http.ResponseWriter, r *http.Request, _ gen.PutPaymentsPitiOwnKeysParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PutPaymentsPitiOwnKeysJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	keys := payments.OwnKeys{}
	if in.ApiKey != nil {
		keys.APIKey = *in.ApiKey
	}
	if in.WebhookSecret != nil {
		keys.WebhookSecret = *in.WebhookSecret
	}
	o, err := a.svc.SaveOwnKeys(r.Context(), p.BusinessID, keys, paymentsActor(p))
	a.ownReply(w, r, o, err)
}

func (a apiWithPitiAccounts) PostPaymentsPitiOwnTest(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsPitiOwnTestParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	o, err := a.svc.TestOwn(r.Context(), p.BusinessID)
	a.ownReply(w, r, o, err)
}
