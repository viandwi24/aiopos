// The verification form, documents and payout account of a Piti sub-merchant. Field names and limits are the
// ones of the Piti API (docs/research/piti-gateway.md section 9, https://pay.piti.id/openapi.yaml); the server
// only whitelists and shape-checks them, Piti's team judges the content. No value is logged.

package payments

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
)

// verificationFields: the writable fields of PATCH /v1/merchants/{id}/verification and their kind.
var verificationFields = map[string]string{
	"business_type": "enum:individual,company", "legal_form": "text", "legal_name": "text", "owner_name": "text", "owner_nik": "nik",
	"birth_date": "date", "birth_place": "text", "gender": "enum:male,female", "occupation": "text", "position": "text",
	"id_address": "text", "bo_same": "bool", "bo_name": "text", "bo_nik": "nik", "description": "text", "website": "text",
	"phone": "text", "address": "text", "city": "text", "province": "text", "postal_code": "text", "npwp": "text", "nib": "text",
	"mcc": "text", "monthly_volume": "text", "annual_revenue": "text", "qris_name": "text", "methods": "methods",
	"contact_business_phone": "text", "contact_business_email": "text", "contact_it_phone": "text", "contact_it_email": "text",
	"contact_finance_phone": "text", "contact_finance_email": "text",
}

var nikPattern = regexp.MustCompile(`^[0-9]{16}$`)

func checkVerificationField(name, kind string, v any) error {
	bad := func(msg string) error { return api.ErrPitiBadInput.WithField(name, "invalid", msg) }
	switch {
	case kind == "text":
		s, ok := v.(string)
		if !ok || len([]rune(s)) > 500 {
			return bad("Isi harus teks, paling banyak 500 karakter.")
		}
	case kind == "nik":
		if s, ok := v.(string); !ok || !nikPattern.MatchString(s) {
			return bad("NIK harus 16 angka.")
		}
	case kind == "bool":
		if _, ok := v.(bool); !ok {
			return bad("Isi harus ya atau tidak.")
		}
	case kind == "date":
		s, ok := v.(string)
		if _, err := time.Parse(time.DateOnly, s); !ok || err != nil {
			return bad("Tanggal harus berformat YYYY-MM-DD.")
		}
	case strings.HasPrefix(kind, "enum:"):
		s, ok := v.(string)
		allowed := strings.Split(strings.TrimPrefix(kind, "enum:"), ",")
		if !ok || !contains(allowed, s) {
			return bad("Pilihan harus salah satu dari: " + strings.Join(allowed, ", ") + ".")
		}
	case kind == "methods":
		list, ok := v.([]any)
		if !ok || len(list) > 3 {
			return bad("Metode harus daftar dari qris, va, card.")
		}
		for _, m := range list {
			if s, ok := m.(string); !ok || !contains([]string{"qris", "va", "card"}, s) {
				return bad("Metode harus daftar dari qris, va, card.")
			}
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// UpdateVerification implements api.PitiAccounts: only the whitelisted fields that are present are sent.
func (s *IntentService) UpdateVerification(ctx context.Context, businessID uuid.UUID, fields map[string]any, by api.Actor) (api.Verification, error) {
	if len(fields) == 0 {
		return api.Verification{}, api.ErrPitiBadInput.WithDetail("Tidak ada data yang diubah.")
	}
	names := make([]string, 0, len(fields))
	for k, v := range fields {
		kind, ok := verificationFields[k]
		if !ok {
			return api.Verification{}, api.ErrPitiBadInput.WithField(k, "unknown", "Kolom tidak dikenal.")
		}
		if err := checkVerificationField(k, kind, v); err != nil {
			return api.Verification{}, err
		}
		names = append(names, k)
	}
	v, err := s.verificationCall(ctx, businessID, "verification.patch", func(cctx context.Context, mc *provider.PitiMerchants, ref string) (provider.PitiVerification, error) {
		return mc.PatchVerification(cctx, ref, fields)
	})
	if err != nil {
		return v, err
	}
	s.auditOnly(ctx, businessID, by, api.AuditPitiMerchantUpdated, map[string]any{"fields": names}) // names only, never the values
	return v, nil
}

var (
	docKindPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	bankPattern    = regexp.MustCompile(`^[a-z0-9_]{2,20}$`)
	digitsPattern  = regexp.MustCompile(`^[0-9]{5,30}$`)
)

// UploadDocument implements api.PitiAccounts: PDF, JPEG or PNG, 5 MB (the akta 15 MB). The type is sniffed from
// the bytes, never trusted from the upload's header.
func (s *IntentService) UploadDocument(ctx context.Context, businessID uuid.UUID, doc api.Document, by api.Actor) (api.Verification, error) {
	if !docKindPattern.MatchString(doc.Kind) {
		return api.Verification{}, api.ErrPitiBadInput.WithField("kind", "invalid", "Jenis berkas tidak valid (ktp, npwp, nib, akta, sk_kemenkumham, bank_book).")
	}
	limit := provider.PitiDocMaxBytes
	if doc.Kind == "akta" {
		limit = provider.PitiDocAktaMaxBytes
	}
	if len(doc.Data) == 0 || len(doc.Data) > limit {
		return api.Verification{}, api.ErrPitiBadInput.WithField("file", "size", fmt.Sprintf("Berkas harus 1 byte sampai %d MB.", limit>>20))
	}
	ct := http.DetectContentType(doc.Data)
	if ct != "application/pdf" && ct != "image/jpeg" && ct != "image/png" {
		return api.Verification{}, api.ErrPitiBadInput.WithField("file", "type", "Berkas harus PDF, JPEG atau PNG.")
	}
	name := doc.Filename
	if len(name) > 120 {
		name = name[len(name)-120:]
	}
	v, err := s.verificationCall(ctx, businessID, "verification.document", func(cctx context.Context, mc *provider.PitiMerchants, ref string) (provider.PitiVerification, error) {
		return mc.UploadDocument(cctx, ref, doc.Kind, name, ct, doc.Data)
	})
	if err != nil {
		return v, err
	}
	s.auditOnly(ctx, businessID, by, api.AuditPitiMerchantUpdated, map[string]any{"document_kind": doc.Kind, "bytes": len(doc.Data)})
	return v, nil
}

// SetPayoutAccount implements api.PitiAccounts. The account number is sent to Piti and never stored or logged here.
func (s *IntentService) SetPayoutAccount(ctx context.Context, businessID uuid.UUID, bank, number, holder string, by api.Actor) (api.Verification, error) {
	bank, number, holder = strings.ToLower(strings.TrimSpace(bank)), strings.TrimSpace(number), strings.TrimSpace(holder)
	switch {
	case !bankPattern.MatchString(bank):
		return api.Verification{}, api.ErrPitiBadInput.WithField("bank", "invalid", "Kode bank tidak valid (contoh: bca, bni, bri, mandiri).")
	case !digitsPattern.MatchString(number):
		return api.Verification{}, api.ErrPitiBadInput.WithField("account_number", "invalid", "Nomor rekening harus 5 sampai 30 angka.")
	case len([]rune(holder)) < 2 || len([]rune(holder)) > 120:
		return api.Verification{}, api.ErrPitiBadInput.WithField("holder_name", "invalid", "Nama pemilik rekening 2 sampai 120 karakter, sesuai buku tabungan.")
	}
	v, err := s.verificationCall(ctx, businessID, "payout.set", func(cctx context.Context, mc *provider.PitiMerchants, ref string) (provider.PitiVerification, error) {
		return mc.SetPayoutAccount(cctx, ref, bank, number, holder)
	})
	if err != nil {
		return v, err
	}
	// A new payout account decides where the money goes: it is audited with the last digits only.
	last := number
	if len(last) > 4 {
		last = last[len(last)-4:]
	}
	s.auditOnly(ctx, businessID, by, api.AuditPitiPayoutChanged, map[string]any{"bank": bank, "account_last4": last})
	return v, nil
}
