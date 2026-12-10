package auth

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Kind is what authenticated the request.
type Kind int

const (
	KindUser   Kind = iota + 1 // a signed-in account (admin web)
	KindDevice                 // a paired tablet
	KindAPIKey                 // a third party with a public API key (docs/specs/public-api.md)
)

// Principal is who is calling, resolved by the middleware and read by handlers. It is built only
// from the session or device token and the membership table, never from the request body.
type Principal struct {
	Kind Kind

	// Account (KindUser).
	UserID       uuid.UUID
	SessionID    uuid.UUID
	ReauthAt     time.Time
	MembershipID uuid.UUID // zero until a business is chosen with X-Business-Id

	// Business of the request: from the membership (user) or the device itself.
	BusinessID uuid.UUID
	Role       Role // member role (user) or device role mapped by the pairing flow (device)
	Perms      PermissionSet
	// Scope: the outlets a member may read and change (issue #143). Set with the membership; the
	// zero value allows none. Devices have an OutletID instead.
	Scope OutletScope

	// API key (KindAPIKey): the key row decides the business and the scopes, never the request.
	APIKeyID uuid.UUID
	Scopes   []string
	// RateLimit and RateRemaining describe the key's window for this request (response headers).
	RateLimit, RateRemaining int

	// Device (KindDevice).
	DeviceID uuid.UUID
	// DeviceRole is the role of the paired device (cashier, customer_display, queue_display, kiosk; PKG-02).
	DeviceRole string
	// DeviceRevoked: the device was revoked and only push was allowed through (see routePolicy.RevokedOK).
	DeviceRevoked bool
	OutletID      uuid.UUID
}

// Can reports whether the principal holds p. Devices hold none themselves: their actions are
// checked against the actor of each mutation (sync layer).
func (p Principal) Can(perm Permission) bool { return p.Perms.Has(perm) }

type principalKey struct{}

// WithPrincipal stores the principal in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the principal set by the auth middleware.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
