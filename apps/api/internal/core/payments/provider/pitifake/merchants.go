package pitifake

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// MaxMerchants is the fake's own sub-merchant ceiling, like Piti's documented 100; tests lower it.
var MaxMerchants = 100

func (m *merchant) json(withAgreement bool) map[string]any {
	out := map[string]any{"object": "merchant", "id": m.ID, "parent_id": "bus_fakeparent", "kind": m.Kind, "name": m.Name, "display_name": m.Display,
		"status": m.Status, "verification_status": m.Verification, "nmid": nil, "owner": nil, "created_at": m.CreatedAt}
	if m.NMID != "" {
		out["nmid"] = m.NMID
	}
	if withAgreement {
		out["agreement"] = map[string]any{"number": "PKS-FAKE", "status": m.Agreement, "sent_at": m.CreatedAt, "signed_at": nil, "signer_email": nil,
			"link_sent_at": nil, "link_expires_at": nil}
	}
	return out
}

func (m *merchant) verificationJSON() map[string]any {
	missing := []string{}
	if m.Payout == nil {
		missing = append(missing, "payout_account")
	}
	if len(m.Docs) == 0 {
		missing = append(missing, "documents")
	}
	docs := m.Docs
	if docs == nil {
		docs = []map[string]any{}
	}
	return map[string]any{"object": "merchant_verification", "merchant_id": m.ID, "status": m.Verification, "business_type": m.Verif["business_type"],
		"missing": missing, "steps": []any{}, "documents": docs, "payout_account": m.Payout, "submitted_at": nil, "reviewed_at": nil,
		"review_note": nil, "review_items": []any{}}
}

func (s *Server) merchants_(w http.ResponseWriter, r *http.Request, rest []string, body []byte) {
	if r.Header.Get("Piti-Merchant") != "" {
		fail(w, http.StatusForbidden, "key_not_allowed", "Pakai kunci induk tanpa Piti-Merchant.")
		return
	}
	switch {
	case len(rest) == 0 && r.Method == http.MethodPost:
		scope, done := s.replay(w, r, body)
		if done {
			if scope != "" {
				writeJSON(w, http.StatusCreated, s.merchants[scope].json(false))
			}
			return
		}
		var in struct {
			Kind, Name, DisplayName string
			Owner                   *struct{ Name, Email string }
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(body, &raw); err != nil {
			fail(w, http.StatusBadRequest, "invalid_request", "Isi tidak valid.")
			return
		}
		_ = json.Unmarshal(raw["kind"], &in.Kind)
		_ = json.Unmarshal(raw["name"], &in.Name)
		_ = json.Unmarshal(raw["display_name"], &in.DisplayName)
		_ = json.Unmarshal(raw["owner"], &in.Owner)
		if (in.Kind != "mandiri" && in.Kind != "cabang") || in.Name == "" || (in.Kind == "mandiri") != (in.Owner != nil) {
			fail(w, http.StatusBadRequest, "invalid_request", "kind, name atau owner tidak sesuai.")
			return
		}
		if len(s.merchants) >= MaxMerchants {
			fail(w, http.StatusUnprocessableEntity, "merchant_limit", "Batas sub-merchant tercapai.")
			return
		}
		id := s.id("mch")
		mm := &merchant{ID: id, Kind: in.Kind, Name: in.Name, Display: in.DisplayName, Status: "sandbox", Verification: "draft", Agreement: "to_sign",
			Verif: map[string]any{}, CreatedAt: s.Now().UTC()}
		if mm.Display == "" {
			mm.Display = in.Name
		}
		s.merchants[id] = mm
		s.merchOrder = append(s.merchOrder, id)
		s.idem[scope], s.idemBody[scope] = id, string(body)
		writeJSON(w, http.StatusCreated, mm.json(false))
	case len(rest) == 0 && r.Method == http.MethodGet:
		data := []map[string]any{}
		for _, id := range s.merchOrder {
			data = append(data, s.merchants[id].json(false))
		}
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
	default:
		mm := s.merchants[rest[0]]
		if mm == nil {
			fail(w, http.StatusNotFound, "not_found", "Merchant tidak ditemukan.")
			return
		}
		if mm.Verif == nil {
			mm.Verif = map[string]any{}
		}
		action := strings.Join(rest[1:], "/")
		switch {
		case action == "" && r.Method == http.MethodGet:
			writeJSON(w, http.StatusOK, mm.json(true))
		case action == "verification" && r.Method == http.MethodGet:
			writeJSON(w, http.StatusOK, mm.verificationJSON())
		case action == "verification" && r.Method == http.MethodPatch:
			var in map[string]any
			if err := json.Unmarshal(body, &in); err != nil {
				fail(w, http.StatusBadRequest, "invalid_request", "Isi tidak valid.")
				return
			}
			for k, v := range in {
				mm.Verif[k] = v
			}
			writeJSON(w, http.StatusOK, mm.verificationJSON())
		case action == "verification/documents" && r.Method == http.MethodPost:
			kind := r.URL.Query().Get("kind")
			if kind == "" {
				fail(w, http.StatusBadRequest, "invalid_request", "kind wajib.")
				return
			}
			mm.Docs = append(mm.Docs, map[string]any{"id": s.id("doc"), "object": "kyc_document", "kind": kind, "filename": r.Header.Get("X-Filename"),
				"content_type": r.Header.Get("Content-Type"), "size": len(body), "created_at": time.Now().UTC()})
			writeJSON(w, http.StatusCreated, mm.verificationJSON())
		case action == "payout-account" && r.Method == http.MethodPut:
			var in struct{ Bank, AccountNumber, HolderName string }
			var raw map[string]string
			if err := json.Unmarshal(body, &raw); err != nil || raw["bank"] == "" || raw["account_number"] == "" || raw["holder_name"] == "" {
				fail(w, http.StatusBadRequest, "invalid_request", "bank, account_number, holder_name wajib.")
				return
			}
			in.Bank, in.AccountNumber, in.HolderName = raw["bank"], raw["account_number"], raw["holder_name"]
			masked := strings.Repeat("*", max(len(in.AccountNumber)-4, 0)) + in.AccountNumber[max(len(in.AccountNumber)-4, 0):]
			mm.Payout = map[string]any{"id": s.id("pa"), "bank": in.Bank, "bank_name": strings.ToUpper(in.Bank), "account_number": masked,
				"holder_name": in.HolderName, "status": "pending", "note": nil}
			writeJSON(w, http.StatusOK, mm.verificationJSON())
		case action == "verification/submit" && r.Method == http.MethodPost:
			if mm.Payout == nil {
				fail(w, http.StatusUnprocessableEntity, "verification_incomplete", "Data belum lengkap.")
				return
			}
			mm.Verification = "submitted"
			writeJSON(w, http.StatusOK, mm.verificationJSON())
		case action == "agreement/sign-link" && r.Method == http.MethodPost:
			writeJSON(w, http.StatusOK, mm.json(true))
		default:
			fail(w, http.StatusNotFound, "not_found", "Tidak ada.")
		}
	}
}

// Approve is the fake's stand-in for Piti's manual review: the merchant becomes live, verified and signed.
func (s *Server) Approve(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.merchants[id]
	if m == nil {
		return false
	}
	m.Verification, m.Status, m.Agreement, m.NMID = "approved", "live", "signed", "ID1234567890"
	return true
}

// MerchantIDs lists the sub-merchant ids in creation order.
func (s *Server) MerchantIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.merchOrder...)
}
