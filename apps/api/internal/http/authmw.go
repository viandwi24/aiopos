package http

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	integrations "pos/api/internal/core/integrations/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/tenant"
)

// Cookie and header names (auth-and-roles.md section 2, openapi securitySchemes).
const (
	SessionCookie  = "session"
	CSRFCookie     = "csrf_token"
	CSRFHeader     = "X-CSRF-Token"
	BusinessHeader = "X-Business-Id"
)

var (
	errCSRF       = apperr.New(apperr.KindForbidden, "csrf_invalid", "Token CSRF tidak cocok")
	errWrongKind  = apperr.New(apperr.KindForbidden, "wrong_credential_kind", "Jenis kredensial ini tidak boleh memanggil operasi ini")
	errWrongRole  = apperr.New(apperr.KindForbidden, "device_role_not_allowed", "Peran perangkat ini tidak boleh memanggil operasi ini")
	errNoBusiness = apperr.ErrBadRequest.WithDetail("Header X-Business-Id wajib berisi id usaha.")
)

// authenticate is the middleware that turns a credential into a Principal. It runs after routing
// (gen.StdHTTPServerOptions.Middlewares), so r.Pattern names the operation and the policy table
// decides everything:
//
//	public         -> pass through
//	device token   -> Authorization: Bearer pdv_...  (devices and the operations that allow them)
//	session cookie -> account; unsafe methods also need X-CSRF-Token; business operations need
//	                  X-Business-Id naming a business the account is an active member of
//
// Business ids come only from a membership or a device, never from a body or a query.
func authenticate(svc *auth.Service, keys integrations.Authenticator, ipHeader string, proxyHops int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pol, ok := policies[r.Pattern]
			if !ok {
				// Fail closed: an operation nobody classified is not served.
				httpx.LoggerFrom(r.Context()).Error("operation without access policy", "pattern", r.Pattern)
				httpx.WriteProblem(w, r, apperr.ErrInternal)
				return
			}
			if pol.Who&byAnyone != 0 {
				next.ServeHTTP(w, r)
				return
			}
			p, err := resolve(svc, keys, pol, r, httpx.ClientIP(r, ipHeader, proxyHops))
			if err != nil {
				httpx.WriteProblem(w, r, err)
				return
			}
			if p.Kind == auth.KindAPIKey {
				w.Header().Set("X-RateLimit-Limit", strconv.Itoa(p.RateLimit))
				w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(p.RateRemaining))
			}
			ctx := auth.WithPrincipal(r.Context(), p)
			if p.BusinessID != uuid.Nil {
				ctx = tenant.WithBusiness(ctx, p.BusinessID)
				device := ""
				if p.DeviceID != uuid.Nil {
					device = p.DeviceID.String()
				}
				httpx.SetActor(ctx, p.BusinessID.String(), device) // for the access log
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:]), true
	}
	return "", false
}

func isSafe(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func resolve(svc *auth.Service, keys integrations.Authenticator, pol routePolicy, r *http.Request, ip string) (auth.Principal, error) {
	ctx := r.Context()

	if token, ok := bearer(r); ok {
		if auth.IsAPIKey(token) || pol.Who&byKey != 0 {
			return resolveKey(integrations.WithClientIP(ctx, ip), keys, pol, token)
		}
		if pol.Who&byDevice == 0 {
			return auth.Principal{}, errWrongKind
		}
		d, err := svc.AuthenticateDevice(ctx, token, pol.RevokedOK)
		if err != nil {
			return auth.Principal{}, err
		}
		// A device has one business. Where the contract asks for X-Business-Id it must agree.
		if h := r.Header.Get(BusinessHeader); h != "" && h != d.BusinessID.String() {
			return auth.Principal{}, auth.ErrNotMember
		}
		// Which roles an operation takes is part of its policy: unlisted means the cashier only (PKG-02).
		if !pol.takesRole(d.Role) {
			return auth.Principal{}, errWrongRole
		}
		return auth.Principal{Kind: auth.KindDevice, DeviceID: d.ID, DeviceRole: d.Role, OutletID: d.OutletID, BusinessID: d.BusinessID, DeviceRevoked: d.Revoked}, nil
	}

	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return auth.Principal{}, apperr.ErrUnauthenticated.WithDetail("Masuk dulu untuk memakai ini.")
	}
	if pol.Who&byUser == 0 {
		return auth.Principal{}, errWrongKind
	}
	sess, err := svc.Authenticate(ctx, c.Value)
	if err != nil {
		return auth.Principal{}, err
	}
	// A cookie is sent by the browser on its own; a header is not. Requiring the header on every
	// request that changes data stops another site from using the visitor's session.
	if !isSafe(r.Method) && !svc.ValidCSRF(sess.ID, r.Header.Get(CSRFHeader)) {
		return auth.Principal{}, errCSRF
	}

	p := auth.Principal{Kind: auth.KindUser, UserID: sess.UserID, SessionID: sess.ID, ReauthAt: sess.ReauthAt}
	if !pol.Business {
		return p, nil
	}
	bid, err := uuid.Parse(r.Header.Get(BusinessHeader))
	if err != nil || bid == uuid.Nil {
		return auth.Principal{}, errNoBusiness
	}
	m, err := svc.Member(ctx, sess.UserID, bid)
	if err != nil {
		return auth.Principal{}, err
	}
	p.MembershipID, p.BusinessID, p.Role, p.Perms, p.Scope = m.ID, m.BusinessID, m.Role, m.Perms, m.Scope

	if len(pol.AnyOf) > 0 && !hasAny(p, pol.AnyOf) {
		return auth.Principal{}, apperr.ErrForbidden.WithDetail("Perananmu tidak punya izin untuk ini.")
	}
	// One rule for every admin list that narrows by ?outlet_id (devices, reports, insights): an
	// outlet outside the scope of the caller is refused here, before any handler runs (issue #143).
	if err := p.Scope.ScopeFromQuery(r); err != nil {
		return auth.Principal{}, err
	}
	if pol.Sensitive {
		if err := svc.RequireReauth(sess); err != nil {
			return auth.Principal{}, err
		}
	}
	return p, nil
}

// resolveKey turns a public API key into a Principal. Only byKey routes take a key, and byKey routes take
// nothing else; the business and the scopes come from the key row (docs/specs/public-api.md).
func resolveKey(ctx context.Context, keys integrations.Authenticator, pol routePolicy, token string) (auth.Principal, error) {
	if pol.Who&byKey == 0 || !auth.IsAPIKey(token) {
		return auth.Principal{}, errWrongKind
	}
	if keys == nil {
		return auth.Principal{}, integrations.ErrKeyInvalid
	}
	c, err := keys.Authenticate(ctx, token, pol.Scope)
	if err != nil {
		return auth.Principal{}, err
	}
	return auth.Principal{Kind: auth.KindAPIKey, APIKeyID: c.KeyID, BusinessID: c.BusinessID, Scopes: c.Scopes,
		RateLimit: c.Limit, RateRemaining: c.Remaining}, nil
}

func hasAny(p auth.Principal, perms []auth.Permission) bool {
	for _, perm := range perms {
		if p.Can(perm) {
			return true
		}
	}
	return false
}
