// Package http wires the HTTP surface: routes from the OpenAPI contract (gen), operational
// endpoints and the shared middleware chain. Handlers stay thin: decode, call a domain api, encode.
package http

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	billing "pos/api/internal/core/billing/api"
	catalog "pos/api/internal/core/catalog/api"
	customers "pos/api/internal/core/customers/api"
	devices "pos/api/internal/core/devices/api"
	payments "pos/api/internal/core/payments/api"
	platform "pos/api/internal/core/platform/api"
	receipts "pos/api/internal/core/receipts/api"
	reports "pos/api/internal/core/reports/api"
	sales "pos/api/internal/core/sales/api"
	staff "pos/api/internal/core/staff/api"
	stock "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	tenancy "pos/api/internal/core/tenancy/api"
	"pos/api/internal/http/gen"
	accounting "pos/api/internal/modules/accounting/api"
	attendance "pos/api/internal/modules/attendance/api"
	broadcast "pos/api/internal/modules/broadcast/api"
	bundles "pos/api/internal/modules/bundles/api"
	commission "pos/api/internal/modules/commission/api"
	tally "pos/api/internal/modules/dailytally/api"
	fnbqr "pos/api/internal/modules/fnbqrorder/api"
	fnbtables "pos/api/internal/modules/fnbtables/api"
	imei "pos/api/internal/modules/imei/api"
	kitchen "pos/api/internal/modules/kitchen/api"
	loyalty "pos/api/internal/modules/loyalty/api"
	marketplace "pos/api/internal/modules/marketplace/api"
	onlineorders "pos/api/internal/modules/onlineorders/api"
	pricetypes "pos/api/internal/modules/pricetypes/api"
	purchasing "pos/api/internal/modules/purchasing/api"
	recipes "pos/api/internal/modules/recipes/api"
	storefront "pos/api/internal/modules/storefront/api"
	units "pos/api/internal/modules/units/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/buildinfo"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/metrics"
	"pos/api/internal/platform/stream"
)

// MaxBodyBytes is the default request body limit. Routes that take files raise it themselves.
const MaxBodyBytes = 2 << 20

// Deps is everything the HTTP layer needs from the outside.
type Deps struct {
	Log *slog.Logger
	// Idempotency keeps Idempotency-Key results. Nil disables the middleware (never in production).
	Idempotency httpx.IdempotencyStore
	// IdempotencyKey keys the stored request fingerprint (HMAC) so bodies with a password in them
	// are not kept as a plain hash. Empty only in tests.
	IdempotencyKey []byte
	// Ready reports whether the instance can serve (database reachable, migrations applied).
	// Nil means always ready.
	Ready func(context.Context) error
	// API serves the /v1 operations. Domains replace methods of Unimplemented as they land.
	API gen.ServerInterface
	// Catalog serves categories, products and variants. Nil leaves them unimplemented.
	Catalog catalog.Service
	// Outlets serves GET /v1/outlets, the outlets a pairing code can be made for. Nil leaves it unimplemented.
	Outlets devices.OutletService
	// Tenancy serves businesses of an account, the preset and extra outlets. Nil leaves them unimplemented.
	Tenancy tenancy.Service
	// Staff serves the staff list and its changes. Nil leaves them unimplemented.
	Staff staff.Service
	// Auth serves /v1/auth/* and guards every other operation with the policy table
	// (routepolicy.go). Nil disables both and is for tests of other parts only: never in production.
	Auth *auth.Service
	// Sync serves push, pull and bootstrap for devices. Nil leaves them to API.
	Sync syncapi.Service
	// Devices serves pairing codes, pairing, the device list and revoke. Nil leaves them to API.
	Devices devices.Service
	// Roles serves the customer display feed and the queue board (PKG-02). Nil leaves them unimplemented.
	Roles devices.Roles
	// Settings serves GET and PATCH /v1/settings. Nil leaves them unimplemented.
	Settings platform.Settings
	// Onboarding serves /v1/onboarding (CORE-37). Nil leaves it unimplemented.
	Onboarding platform.Onboarding
	// PaymentMethods serves /v1/payment-methods (CORE-18). Nil leaves them unimplemented.
	PaymentMethods payments.Methods
	// DiscountPresets serves /v1/discount-presets (PAR-02). Nil leaves them unimplemented.
	DiscountPresets sales.Presets
	// PaymentIntents serves QRIS intents, the provider webhook and the orphan screen (CORE-17,
	// US-064). Nil leaves them unimplemented.
	PaymentIntents payments.Intents
	// PaymentRouting and PaymentReconcile serve the provider routes and the settlement and reconciliation
	// screens (PKG-03). Both are needed together; either nil leaves them unimplemented.
	PaymentRouting   payments.Routing
	PaymentReconcile payments.Reconciliation
	// PitiAccounts serves /v1/payments/piti/* (CORE-38): sub-merchant onboarding and own keys. Nil leaves them
	// unimplemented. PublicBaseURL prefixes the webhook address shown for an own-keys account.
	PitiAccounts  payments.PitiAccounts
	PublicBaseURL string
	// Customers serves /v1/customers and /v1/receivables (CORE-30, CORE-20). Nil leaves them unimplemented.
	Customers customers.Service
	// Modules serves the module switches and Tally the daily tally read path. Both are needed together;
	// either nil leaves them unimplemented.
	Modules platform.Modules
	Tally   tally.Service
	// FnbTables serves the floor plan of the module fnb.tables (MOD-01). Nil leaves it unimplemented.
	FnbTables fnbtables.Service
	// FnbQrPublic and FnbQrAdmin serve the module fnb.qr_order (MOD-04): the public order page and the
	// admin sheet. Both nil leaves them unimplemented.
	FnbQrPublic fnbqr.Public
	FnbQrAdmin  fnbqr.Admin
	// Recipes serves /v1/fnb/* of the module fnb.recipes (MOD-03). Nil leaves them unimplemented.
	Recipes recipes.Service
	// Accounting serves /v1/accounting/* of the module finance.accounting (MOD-09). Nil leaves them unimplemented.
	Accounting accounting.Service
	// Purchasing serves /v1/purchasing/* of the module inventory.purchasing (MOD-07). Nil leaves them unimplemented.
	Purchasing purchasing.Service
	// Attendance serves /v1/staff-attendance/* of the module staff.attendance (MOD-08). Nil leaves them unimplemented.
	Attendance attendance.Service
	// Commission serves /v1/commission/* of the module staff.commission (PAR-09). Nil leaves them unimplemented.
	Commission commission.Service
	// PriceTypes serves /v1/price-types/* of the module retail.price_types (PAR-07). Nil leaves them unimplemented.
	PriceTypes pricetypes.Service
	// Kitchen serves /v1/fnb/kitchen/* of the module fnb.kitchen (MOD-02). Nil leaves them unimplemented.
	Kitchen kitchen.Service
	// OnlineOrders serves /v1/online/* and the provider webhook of the module sales.online_orders (MOD-06). Nil leaves
	// them unimplemented.
	OnlineOrders onlineorders.Service
	// Broadcast serves /v1/broadcast/*, the provider webhook and the public consent pages of the module crm.broadcast
	// (MOD-10). Nil leaves them unserved.
	Broadcast broadcast.Service
	// Marketplace serves /v1/marketplace/* and the provider webhook of the module sales.marketplace (MOD-11). Nil
	// leaves them unimplemented.
	Marketplace marketplace.Service
	// Storefront serves /v1/public/store*, /v1/storefront/* and the courier webhook of the module sales.storefront (PAR-18).
	// Nil leaves them unimplemented.
	Storefront storefront.Service
	// Loyalty serves /v1/loyalty/* of the module loyalty.promo (MOD-05). Nil leaves them unimplemented.
	Loyalty loyalty.Service
	// Units serves /v1/units/* of the module retail.units (PAR-06). Nil leaves them unimplemented.
	Units units.Service
	// Bundles serves /v1/bundles/* of the module retail.bundles (PAR-17). Nil leaves them unimplemented.
	Bundles bundles.Service
	// Imei serves /v1/imei/* of the module retail.imei (PAR-20). Nil leaves them unimplemented.
	Imei imei.Service
	// Billing serves the Langganan screen and the billing webhook (docs/specs/billing.md). Nil leaves them
	// unimplemented.
	Billing billing.Service
	// Stream feeds GET /v1/stream (US-144). Nil leaves it unimplemented.
	Stream *stream.Hub
	// OpenOrders serves the holds of open bills (CORE-14 rule 5). Nil leaves them unimplemented.
	OpenOrders sales.OpenOrders
	// Audit, Exports and Support serve the audit viewer, full data export and support access
	// (CORE-35, CORE-36, US-152). All three are needed together; any nil leaves them unimplemented.
	Audit   platform.AuditLog
	Exports platform.Exports
	Support platform.SupportAccess
	// SignIns writes admin sign-in and sign-out into each business's audit log (CORE-35 rule 1).
	// Nil writes nothing.
	SignIns platform.SignInAudit
	// Reports serves the report reads (GET /v1/reports/sales-summary). Nil leaves them unimplemented.
	Reports reports.Service
	// Stock serves /v1/stock/* (CORE-28, CORE-29). Nil leaves them unimplemented.
	Stock stock.Service
	// Receipts serves the public digital receipt (CORE-22). Nil leaves it unimplemented.
	Receipts receipts.Service
	// Files serves uploaded images, the storage page and PUT /settings/logo (PAR-01), and the logo of the public
	// receipt. Nil leaves them unimplemented. UploadMaxBytes is the largest image (STORAGE_MAX_BYTES; 0 means the
	// default body limit); only POST /v1/files may carry a body that large.
	Files          platform.Files
	UploadMaxBytes int64
	// Integrations serves Pengaturan > Integrasi (API keys and webhooks) and checks the API keys of the public
	// API. With Catalog, Reports, Customers and Stock it also serves /v1/public-api/*. Nil leaves them unimplemented.
	Integrations integrationsService
	// Metrics, when set, records HTTP and sync metrics and serves them on GET /metrics for a scraper
	// that sends MetricsToken as a bearer token. An empty token keeps /metrics closed (404).
	Metrics      *metrics.Registry
	MetricsToken string
	// ProxyHops is how many reverse proxies stand in front of the API (see httpx.ClientIP).
	ProxyHops int
	// ClientIPHeader is the edge proxy's caller-address header, if any (see httpx.ClientIP).
	ClientIPHeader string
	// SecureCookies sets the Secure flag on the session cookies (PUBLIC_BASE_URL is https).
	SecureCookies bool
	// CORSAllowedOrigins are the browser origins that may call the API with the session cookie.
	// Empty turns CORS off.
	CORSAllowedOrigins []string
}

// New builds the complete handler.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /health", health) // kept: deploy checks already use it
	mux.HandleFunc("GET /readyz", readiness(d.Ready))
	mux.HandleFunc("GET /metrics", metricsHandler(d.Metrics, d.MetricsToken))

	api := d.API
	if api == nil {
		api = gen.Unimplemented{}
	}
	opts := gen.StdHTTPServerOptions{
		BaseURL:          "/v1",
		BaseRouter:       mux,
		ErrorHandlerFunc: httpx.ErrorHandler,
	}
	if d.Catalog != nil {
		api = apiWithCatalog{ServerInterface: api, catalogHandlers: &catalogHandlers{svc: d.Catalog}}
	}
	if d.Devices != nil {
		api = apiWithDevices{ServerInterface: api, devicesHandlers: &devicesHandlers{svc: d.Devices, proxyHops: d.ProxyHops, clientIPHeader: d.ClientIPHeader}}
	}
	if d.Roles != nil {
		api = apiWithRoles{ServerInterface: api, rolesHandlers: &rolesHandlers{svc: d.Roles}}
	}
	if d.Outlets != nil {
		api = apiWithOutlets{ServerInterface: api, svc: d.Outlets}
	}
	if d.Tenancy != nil {
		api = apiWithTenancy{ServerInterface: api, svc: d.Tenancy}
	}
	if d.Staff != nil {
		api = apiWithStaff{ServerInterface: api, staffHandlers: &staffHandlers{svc: d.Staff}}
	}
	if d.Settings != nil {
		api = apiWithSettings{ServerInterface: api, settingsHandlers: &settingsHandlers{svc: d.Settings}}
	}
	if d.Onboarding != nil {
		api = apiWithOnboarding{ServerInterface: api, onboardingHandlers: newOnboardingHandlers(d.Onboarding)}
	}
	if d.PaymentMethods != nil {
		api = apiWithPaymentMethods{ServerInterface: api, paymentMethodsHandlers: &paymentMethodsHandlers{svc: d.PaymentMethods}}
	}
	if m, ok := d.PaymentMethods.(payments.Mdr); ok {
		api = apiWithMdrConfig{ServerInterface: api, svc: m}
	}
	if d.DiscountPresets != nil {
		api = apiWithDiscountPresets{ServerInterface: api, discountPresetsHandlers: &discountPresetsHandlers{svc: d.DiscountPresets}}
	}
	if d.PaymentIntents != nil {
		h := &paymentIntentsHandlers{
			svc: d.PaymentIntents, webhookLimit: newWindowLimiter(PaymentWebhookLimit, time.Minute, nil),
			proxyHops: d.ProxyHops, clientIPHeader: d.ClientIPHeader}
		h.accountWebhooks, _ = d.PaymentIntents.(payments.AccountWebhooks)
		h.platformLimit = newWindowLimiter(PaymentPlatformWebhookLimit, time.Minute, nil)
		api = apiWithPaymentIntents{ServerInterface: api, paymentIntentsHandlers: h}
	}
	if d.PitiAccounts != nil {
		api = apiWithPitiAccounts{ServerInterface: api, paymentPitiHandlers: &paymentPitiHandlers{svc: d.PitiAccounts, publicBase: d.PublicBaseURL}}
	}
	if d.PaymentRouting != nil && d.PaymentReconcile != nil {
		api = apiWithPaymentReconcile{ServerInterface: api, paymentReconcileHandlers: &paymentReconcileHandlers{routing: d.PaymentRouting, recon: d.PaymentReconcile}}
	}
	if d.Customers != nil {
		api = apiWithCustomers{ServerInterface: api, customersHandlers: &customersHandlers{svc: d.Customers}}
	}
	if d.Sync != nil {
		api = apiWithSync{ServerInterface: api, syncHandlers: &syncHandlers{svc: d.Sync, metrics: newSyncMetrics(d.Metrics)}}
	}
	if d.OnlineOrders != nil {
		api = apiWithOnlineOrders{ServerInterface: api, onlineOrdersHandlers: &onlineOrdersHandlers{
			svc: d.OnlineOrders, webhookLimit: newWindowLimiter(PaymentWebhookLimit, time.Minute, nil),
			proxyHops: d.ProxyHops, clientIPHeader: d.ClientIPHeader}}
	}
	if d.Broadcast != nil {
		api = apiWithBroadcast{ServerInterface: api, broadcastHandlers: &broadcastHandlers{
			svc: d.Broadcast, webhookLimit: newWindowLimiter(PaymentWebhookLimit, time.Minute, nil),
			publicLimit: newWindowLimiter(PublicBroadcastLimit, time.Minute, nil),
			proxyHops:   d.ProxyHops, clientIPHeader: d.ClientIPHeader}}
	}
	if d.Marketplace != nil {
		api = apiWithMarketplace{ServerInterface: api, marketplaceHandlers: &marketplaceHandlers{
			svc: d.Marketplace, webhookLimit: newWindowLimiter(PaymentWebhookLimit, time.Minute, nil),
			proxyHops: d.ProxyHops, clientIPHeader: d.ClientIPHeader}}
	}
	if d.Storefront != nil {
		api = apiWithStorefront{ServerInterface: api, storefrontHandlers: newStorefrontHandlers(d.Storefront, d.ProxyHops, d.ClientIPHeader)}
	}
	if d.Loyalty != nil {
		api = apiWithLoyalty{ServerInterface: api, loyaltyHandlers: &loyaltyHandlers{svc: d.Loyalty, render: tableRenderer(d.Reports)}}
	}
	if d.Modules != nil && d.Tally != nil {
		api = apiWithModules{ServerInterface: api, modulesHandlers: &modulesHandlers{modules: d.Modules, tally: d.Tally}}
	}
	if d.Billing != nil {
		api = apiWithBilling{ServerInterface: api, billingHandlers: &billingHandlers{
			svc: d.Billing, webhookLimit: newWindowLimiter(PaymentWebhookLimit, time.Minute, nil),
			proxyHops: d.ProxyHops, clientIPHeader: d.ClientIPHeader}}
	}
	if d.Purchasing != nil {
		api = apiWithPurchasing{ServerInterface: api, purchasingHandlers: &purchasingHandlers{svc: d.Purchasing}}
	}
	if d.Attendance != nil {
		api = apiWithAttendance{ServerInterface: api, attendanceHandlers: &attendanceHandlers{svc: d.Attendance}}
	}
	if d.Commission != nil {
		api = apiWithCommission{ServerInterface: api, commissionHandlers: &commissionHandlers{svc: d.Commission}}
	}
	if d.Units != nil {
		api = apiWithUnits{ServerInterface: api, unitsHandlers: &unitsHandlers{svc: d.Units}}
	}
	if d.Bundles != nil {
		api = apiWithBundles{ServerInterface: api, bundlesHandlers: &bundlesHandlers{svc: d.Bundles}}
	}
	if d.Imei != nil {
		api = apiWithImei{ServerInterface: api, imeiHandlers: &imeiHandlers{svc: d.Imei}}
	}
	if d.PriceTypes != nil {
		api = apiWithPriceTypes{ServerInterface: api, priceTypesHandlers: &priceTypesHandlers{svc: d.PriceTypes}}
	}
	if d.Kitchen != nil {
		api = apiWithKitchen{ServerInterface: api, kitchenHandlers: &kitchenHandlers{svc: d.Kitchen}}
	}
	if d.Accounting != nil {
		api = apiWithAccounting{ServerInterface: api, accountingHandlers: &accountingHandlers{svc: d.Accounting}}
	}
	if d.Recipes != nil {
		api = apiWithRecipes{ServerInterface: api, recipesHandlers: &recipesHandlers{svc: d.Recipes}}
	}
	if d.FnbTables != nil {
		api = apiWithFnbTables{ServerInterface: api, fnbTablesHandlers: &fnbTablesHandlers{svc: d.FnbTables}}
	}
	if d.FnbQrPublic != nil && d.FnbQrAdmin != nil {
		api = apiWithFnbQr{ServerInterface: api, fnbQrHandlers: newFnbQrHandlers(d.FnbQrPublic, d.FnbQrAdmin, d.ProxyHops, d.ClientIPHeader)}
	}
	if d.Stream != nil {
		api = apiWithStream{ServerInterface: api, streamHandlers: &streamHandlers{hub: d.Stream}}
	}
	if d.OpenOrders != nil {
		api = apiWithOpenOrders{ServerInterface: api, openOrdersHandlers: &openOrdersHandlers{svc: d.OpenOrders}}
	}
	if d.Stock != nil {
		api = apiWithStock{ServerInterface: api, stockHandlers: &stockHandlers{svc: d.Stock}}
	}
	if m, ok := d.Reports.(reports.Mdr); ok {
		api = apiWithMdrReport{ServerInterface: api, svc: m}
	}
	if d.Reports != nil {
		api = apiWithReports{ServerInterface: api, reportsHandlers: &reportsHandlers{svc: d.Reports}}
	}
	if d.Files != nil {
		api = apiWithFiles{ServerInterface: api, filesHandlers: &filesHandlers{svc: d.Files, maxBytes: max(d.UploadMaxBytes, MaxBodyBytes)}}
	}
	if d.Receipts != nil {
		api = apiWithReceipts{ServerInterface: api, receiptsHandlers: &receiptsHandlers{
			files: d.Files,
			svc:   d.Receipts, limit: newWindowLimiter(PublicReceiptLimit, time.Minute, nil),
			reviewLimit: newWindowLimiter(PublicReviewLimit, time.Hour, nil),
			proxyHops:   d.ProxyHops, clientIPHeader: d.ClientIPHeader}}
	}
	if d.Audit != nil && d.Exports != nil && d.Support != nil {
		api = apiWithData{ServerInterface: api, dataHandlers: &dataHandlers{audit: d.Audit, exports: d.Exports, support: d.Support}}
	}
	if d.Integrations != nil {
		api = apiWithIntegrations{ServerInterface: api, integrationsHandlers: &integrationsHandlers{svc: d.Integrations}}
		if d.Catalog != nil && d.Reports != nil && d.Customers != nil && d.Stock != nil {
			api = apiWithPublicAPI{ServerInterface: api, publicAPIHandlers: &publicAPIHandlers{catalog: d.Catalog, reports: d.Reports, customers: d.Customers, stock: d.Stock}}
		}
	}
	if d.Auth != nil {
		api = apiWithAuth{ServerInterface: api, authHandlers: &authHandlers{svc: d.Auth, secure: d.SecureCookies, signIns: d.SignIns}}
		opts.Middlewares = []gen.MiddlewareFunc{authenticate(d.Auth, d.Integrations, d.ClientIPHeader, d.ProxyHops)}
	}
	gen.HandlerWithOptions(api, opts)
	mux.HandleFunc("/", httpx.NotFound)

	mws := []httpx.Middleware{
		httpx.RequestID(d.Log),
		httpx.AccessLog(),
		httpx.Recover(),
	}
	if d.Metrics != nil {
		mws = append(mws, httpx.HTTPMetrics(d.Metrics))
	}
	mws = append(mws,
		httpx.CORS(d.CORSAllowedOrigins),
		secureHeaders(d.SecureCookies),
		bodyLimit(MaxBodyBytes, d.UploadMaxBytes),
	)
	if d.Idempotency != nil {
		idem := httpx.Idempotency(httpx.IdempotencyOptions{Store: d.Idempotency, FingerprintKey: d.IdempotencyKey})
		mws = append(mws, skipPublic(idem))
	}
	return httpx.Chain(mux, mws...)
}

// secureHeaders sets the headers every API answer carries. The API only serves JSON and text, so
// the content policy forbids loading or framing anything; HSTS is sent only when the public URL is
// https (docs/architecture/security.md section 3: TLS 1.2+, HSTS).
func secureHeaders(https bool) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			if https {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func health(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, r, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": buildinfo.Version,
		"commit":  buildinfo.Commit,
	})
}

// skipPublic keeps a middleware off the credential-free /v1/public/ routes. The idempotency store is a
// database write per request; an anonymous caller must not be able to reach it before the route's own
// rate limit and token check run (the public routes are idempotent by their own ids).
func skipPublic(mw httpx.Middleware) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		with := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/public/") {
				next.ServeHTTP(w, r)
				return
			}
			with.ServeHTTP(w, r)
		})
	}
}
