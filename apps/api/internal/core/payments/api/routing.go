package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// When the fallback provider may be used (payment_routes.fallback_on, docs/architecture/payments.md section 6).
const (
	FallbackOnFailure = "failure"            // only when the primary surely made no charge
	FallbackOnTimeout = "failure_or_timeout" // also after a timeout, when the first charge can be cancelled for certain
)

// Audit action of the route admin.
const AuditRouteChanged = "payment.route_changed"

// Attempt outcomes (payment_intent_attempts.outcome).
const (
	AttemptCharged          = "charged"
	AttemptFailed           = "failed"
	AttemptUnknown          = "unknown"
	AttemptUnknownCancelled = "unknown_cancelled"
)

// ProviderInfo is a provider registered in the server, as the route screen lists it.
type ProviderInfo struct {
	Code       string
	QRIS       bool // can make dynamic QRIS charges: the only kind a route may use
	Cancel     bool
	Settlement bool // can list its settlement through an API (pull)
	Default    bool // the server default (PAYMENT_PROVIDER), used when a method has no route
	// AccountBound: the provider works through the business's own account (Piti); AccountReady says whether
	// this business has an active one. A route to a provider that is not ready is refused.
	AccountBound bool
	AccountReady bool
}

// Route is the routing of one QRIS method of a business.
type Route struct {
	MethodCode, MethodName string
	MethodEnabled          bool
	Primary, Fallback      string // empty: none (no route row: the default provider serves)
	FallbackOn             string
	Effective              string // the provider that serves a new intent now
}

// RoutesView is the route screen: every registered provider and the route of every QRIS method.
type RoutesView struct {
	Providers       []ProviderInfo
	DefaultProvider string
	Routes          []Route
}

// RouteSet replaces the route of a method. An empty Primary removes the route.
type RouteSet struct {
	Primary, Fallback string
	FallbackOn        string
}

// Attempt is one try to make the charge of an intent.
type Attempt struct {
	Seq          int
	ProviderCode string
	Role         string
	Outcome      string
	Detail       string
}

// ErrRouteInvalid: the route names something the server cannot serve.
var ErrRouteInvalid = apperr.New(apperr.KindUnprocessable, "payment_route_invalid", "Rute penyedia tidak valid")

// Routing manages the provider routes of a business (PKG-03).
type Routing interface {
	Routes(ctx context.Context, businessID uuid.UUID) (RoutesView, error)
	// SetRoute replaces the route of a QRIS method; audit payment.route_changed in the same transaction.
	SetRoute(ctx context.Context, businessID uuid.UUID, methodCode string, in RouteSet, by Actor) (Route, error)
	// Attempts lists how the charge of an intent was tried (a device's own intent, any business admin).
	Attempts(ctx context.Context, businessID, intentID uuid.UUID) ([]Attempt, error)
}
