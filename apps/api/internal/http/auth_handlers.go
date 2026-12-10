package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// authHandlers serves /v1/auth/*. Each handler decodes, calls the auth service and encodes.
type authHandlers struct {
	svc    *auth.Service
	secure bool // cookies get the Secure flag (https)
	// signIns writes auth.login and auth.logout into the audit log of each business of the
	// account (CORE-35 rule 1). Nil writes nothing (tests of other parts).
	signIns platform.SignInAudit
}

// auditSignIn records a sign-in or sign-out in every business of the account. It never fails the
// request: the session is already started or ended, so a failure is logged (without the contact,
// password, code or token) and the answer stays the same.
func (h *authHandlers) auditSignIn(r *http.Request, action string, userID uuid.UUID, method string) {
	if h.signIns == nil || userID == uuid.Nil {
		return
	}
	ctx := r.Context()
	ms, err := h.svc.Memberships(ctx, userID)
	if err == nil {
		members := make([]platform.SignInMember, 0, len(ms))
		for _, m := range ms {
			members = append(members, platform.SignInMember{BusinessID: m.BusinessID, MembershipID: m.ID})
		}
		err = h.signIns.Record(ctx, action, userID, method, members)
	}
	if err != nil {
		httpx.LoggerFrom(ctx).Error("sign-in audit failed", "action", action, "err", err)
	}
}

// apiWithAuth puts the auth handlers over the rest of the API: methods defined here shadow the
// embedded ServerInterface, so domains keep implementing only their own operations.
type apiWithAuth struct {
	gen.ServerInterface
	*authHandlers
}

func (a apiWithAuth) PostAuthRegister(w http.ResponseWriter, r *http.Request)       { a.register(w, r) }
func (a apiWithAuth) PostAuthOtpRequest(w http.ResponseWriter, r *http.Request)     { a.otpRequest(w, r) }
func (a apiWithAuth) PostAuthOtpVerify(w http.ResponseWriter, r *http.Request)      { a.otpVerify(w, r) }
func (a apiWithAuth) PostAuthLogin(w http.ResponseWriter, r *http.Request)          { a.login(w, r) }
func (a apiWithAuth) PostAuthLogout(w http.ResponseWriter, r *http.Request)         { a.logout(w, r) }
func (a apiWithAuth) GetAuthSession(w http.ResponseWriter, r *http.Request)         { a.session(w, r) }
func (a apiWithAuth) PostAuthReauth(w http.ResponseWriter, r *http.Request)         { a.reauth(w, r) }
func (a apiWithAuth) PostAuthPasswordForgot(w http.ResponseWriter, r *http.Request) { a.forgot(w, r) }
func (a apiWithAuth) PostAuthPasswordReset(w http.ResponseWriter, r *http.Request)  { a.reset(w, r) }

func decode(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return apperr.ErrBadRequest.WithDetail("Isi permintaan harus berupa JSON yang valid.")
	}
	return nil
}

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

func otpBody(s auth.OTPSent) gen.OtpSent {
	hint := s.ContactHint
	return gen.OtpSent{ContactHint: &hint, ExpiresInSeconds: s.ExpiresIn}
}

func (h *authHandlers) register(w http.ResponseWriter, r *http.Request) {
	var in gen.RegisterRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	ri := auth.RegisterInput{FullName: in.FullName, Password: in.Password}
	if in.Phone != nil {
		ri.Phone = *in.Phone
	}
	if in.Email != nil {
		ri.Email = string(*in.Email)
	}
	sent, err := h.svc.Register(r.Context(), ri)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, otpBody(sent))
}

func (h *authHandlers) otpRequest(w http.ResponseWriter, r *http.Request) {
	var in gen.LoginRef
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	sent, err := h.svc.RequestOTP(r.Context(), in.Login)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusAccepted, otpBody(sent))
}

func (h *authHandlers) forgot(w http.ResponseWriter, r *http.Request) {
	var in gen.LoginRef
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	sent, err := h.svc.ForgotPassword(r.Context(), in.Login)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusAccepted, otpBody(sent))
}

func (h *authHandlers) otpVerify(w http.ResponseWriter, r *http.Request) {
	var in gen.PostAuthOtpVerifyJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	sess, err := h.svc.VerifyOTP(r.Context(), in.Login, in.Code, r.UserAgent())
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.auditSignIn(r, platform.ActionAuthLogin, sess.UserID, platform.SignInOTP)
	h.startSession(w, sess)
	w.WriteHeader(http.StatusNoContent)
}

func (h *authHandlers) login(w http.ResponseWriter, r *http.Request) {
	var in gen.PostAuthLoginJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	sess, err := h.svc.Login(r.Context(), in.Login, in.Password, r.UserAgent())
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.auditSignIn(r, platform.ActionAuthLogin, sess.UserID, platform.SignInPassword)
	h.startSession(w, sess)
	w.WriteHeader(http.StatusNoContent)
}

func (h *authHandlers) reset(w http.ResponseWriter, r *http.Request) {
	var in gen.PostAuthPasswordResetJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := h.svc.ResetPassword(r.Context(), in.Login, in.Code, in.NewPassword); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.WriteHeader(http.StatusNoContent)
}

func principal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

func (h *authHandlers) logout(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	if err := h.svc.Logout(r.Context(), p.SessionID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.auditSignIn(r, platform.ActionAuthLogout, p.UserID, "")
	h.endSession(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *authHandlers) reauth(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	var in gen.PostAuthReauthJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := h.svc.Reauth(r.Context(), auth.SessionInfo{ID: p.SessionID, UserID: p.UserID, ReauthAt: p.ReauthAt}, in.Password); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.WriteHeader(http.StatusNoContent)
}

type sessionBusiness = struct {
	Id          openapi_types.UUID            `json:"id"`
	MemberId    *openapi_types.UUID           `json:"member_id,omitempty"`
	Name        string                        `json:"name"`
	Permissions []string                      `json:"permissions"`
	Role        gen.SessionInfoBusinessesRole `json:"role"`
}

// permissionNames is the member's effective permissions (role + added - removed), sorted, for the
// web to decide which buttons to draw. The server still checks every call.
func permissionNames(set auth.PermissionSet) []string {
	sorted := set.Sorted()
	out := make([]string, 0, len(sorted))
	for _, p := range sorted {
		out = append(out, string(p))
	}
	return out
}

func (h *authHandlers) session(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	u, err := h.svc.User(r.Context(), p.UserID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	ms, err := h.svc.Memberships(r.Context(), p.UserID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var out gen.SessionInfo
	out.CsrfToken = h.svc.CSRF(p.SessionID)
	reauth := h.svc.RequireReauth(auth.SessionInfo{ID: p.SessionID, ReauthAt: p.ReauthAt}) != nil
	out.ReauthRequired = &reauth
	out.User.Id, out.User.FullName, out.User.Phone = u.ID, u.FullName, u.Phone
	if u.Email != nil {
		e := openapi_types.Email(*u.Email)
		out.User.Email = &e
	}
	out.Businesses = []sessionBusiness{}
	for _, m := range ms {
		memberID := m.ID
		out.Businesses = append(out.Businesses, sessionBusiness{Id: m.BusinessID, MemberId: &memberID, Name: m.BusinessName, Permissions: permissionNames(m.Perms), Role: gen.SessionInfoBusinessesRole(m.Role)})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

// startSession sets the two cookies: the HttpOnly session, and a readable csrf_token the web app
// copies into X-CSRF-Token.
func (h *authHandlers) startSession(w http.ResponseWriter, s auth.Session) {
	maxAge := int(time.Until(s.ExpiresAt).Seconds())
	if maxAge < 1 {
		maxAge = int(h.svc.SessionLifetime().Seconds())
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: s.Token, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode})
	http.SetCookie(w, &http.Cookie{Name: CSRFCookie, Value: h.svc.CSRF(s.ID), Path: "/", MaxAge: maxAge, HttpOnly: false, Secure: h.secure, SameSite: http.SameSiteLaxMode})
	noStore(w)
}

func (h *authHandlers) endSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode})
	http.SetCookie(w, &http.Cookie{Name: CSRFCookie, Value: "", Path: "/", MaxAge: -1, Secure: h.secure, SameSite: http.SameSiteLaxMode})
	noStore(w)
}
