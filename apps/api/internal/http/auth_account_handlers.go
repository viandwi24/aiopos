package http

import (
	"net/http"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// Account changes of a signed-in person (PAR-19): profile, password, phone or email, and ending the other
// sessions. Each success writes an entry in the audit log of every business of the account (data: only the
// kind of contact, never a password, code, name or contact value).

func (a apiWithAuth) PostAuthPasswordChange(w http.ResponseWriter, r *http.Request) {
	a.changePassword(w, r)
}
func (a apiWithAuth) GetAuthProfile(w http.ResponseWriter, r *http.Request)   { a.profile(w, r) }
func (a apiWithAuth) PatchAuthProfile(w http.ResponseWriter, r *http.Request) { a.updateProfile(w, r) }
func (a apiWithAuth) PostAuthContactRequest(w http.ResponseWriter, r *http.Request) {
	a.contactRequest(w, r)
}
func (a apiWithAuth) PostAuthContactVerify(w http.ResponseWriter, r *http.Request) {
	a.contactVerify(w, r)
}
func (a apiWithAuth) PostAuthSessionsRevokeOthers(w http.ResponseWriter, r *http.Request) {
	a.revokeOthers(w, r)
}

func sessionOf(p auth.Principal) auth.SessionInfo {
	return auth.SessionInfo{ID: p.SessionID, UserID: p.UserID, ReauthAt: p.ReauthAt}
}

func profileJSON(p auth.Profile) gen.AccountProfile {
	return gen.AccountProfile{Id: p.ID, FullName: p.FullName, Phone: p.Phone, Email: p.Email, PhoneVerified: p.PhoneVerified, EmailVerified: p.EmailVerified}
}

func (h *authHandlers) changePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	var in gen.PostAuthPasswordChangeJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	n, err := h.svc.ChangePassword(r.Context(), sessionOf(p), in.CurrentPassword, in.NewPassword)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.auditSignIn(r, platform.ActionAuthPasswordChanged, p.UserID, "")
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.SessionsRevoked{Revoked: n})
}

func (h *authHandlers) profile(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	pr, err := h.svc.Profile(r.Context(), p.UserID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, profileJSON(pr))
}

func (h *authHandlers) updateProfile(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	var in gen.PatchAuthProfileJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	pr, err := h.svc.UpdateName(r.Context(), p.UserID, in.FullName)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.auditSignIn(r, platform.ActionAuthProfileUpdated, p.UserID, "")
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, profileJSON(pr))
}

func (h *authHandlers) contactRequest(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	if err := h.svc.RequireReauth(sessionOf(p)); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var in gen.PostAuthContactRequestJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	sent, err := h.svc.RequestContactChange(r.Context(), p.UserID, auth.ContactKind(in.Kind), in.Value)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusAccepted, otpBody(sent))
}

func (h *authHandlers) contactVerify(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	if err := h.svc.RequireReauth(sessionOf(p)); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var in gen.PostAuthContactVerifyJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	pr, err := h.svc.VerifyContactChange(r.Context(), p.UserID, auth.ContactKind(in.Kind), in.Value, in.Code)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.auditSignIn(r, platform.ActionAuthContactChanged, p.UserID, string(in.Kind))
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, profileJSON(pr))
}

func (h *authHandlers) revokeOthers(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	n, err := h.svc.RevokeOtherSessions(r.Context(), sessionOf(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.auditSignIn(r, platform.ActionAuthSessionsRevoked, p.UserID, "")
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.SessionsRevoked{Revoked: n})
}
