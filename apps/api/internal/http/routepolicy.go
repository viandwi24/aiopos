package http

import (
	integrations "pos/api/internal/core/integrations/api"
	"pos/api/internal/platform/auth"
)

// who may call an operation.
type who uint8

const (
	byUser   who = 1 << iota // a signed-in account (cookie session)
	byDevice                 // a paired device (bearer token)
	byAnyone                 // no credential needed
	byKey                    // a third party with a public API key (bearer pak_...)
)

// routePolicy is the access rule of one operation. The table below is the single place to read or
// change who can call what; a test compares it with docs/architecture/openapi.yaml so an operation
// cannot be added to the contract and forgotten here (unlisted means refused, never open).
type routePolicy struct {
	Who who
	// Business: the call acts on one business. For a user it must name it in X-Business-Id and
	// the account must be an active member; a device always acts on its own business.
	Business bool
	// AnyOf: a user needs at least one of these permissions. Empty: membership is enough.
	AnyOf []auth.Permission
	// Sensitive: a user must have entered the password within the last 15 minutes
	// (auth-and-roles.md section 2), else 403 reauth_required.
	Sensitive bool
	// RevokedOK: a revoked device is let through (push only). Everything else refuses it with 401
	// device_revoked; the operation must then hold the data for review instead of applying it.
	RevokedOK bool
	// DeviceRoles: the roles of a paired device that may call this (PKG-02). Empty: the cashier only, so every
	// operation written before the roles existed stays closed to a display or a kiosk until it is listed here.
	DeviceRoles []string
	// Scope: the scope an API key needs (byKey routes only). The business comes from the key row.
	Scope string
}

// takesRole says whether a device of this role may call the operation. An empty role is refused (fail closed).
func (p routePolicy) takesRole(role string) bool {
	if role == "" {
		return false
	}
	if len(p.DeviceRoles) == 0 {
		return role == roleCashier
	}
	for _, r := range p.DeviceRoles {
		if r == role {
			return true
		}
	}
	return false
}

// Roles of a paired device (devices.role).
const (
	roleCashier         = "cashier"
	roleCustomerDisplay = "customer_display"
	roleQueueDisplay    = "queue_display"
	roleKiosk           = "kiosk"
)

var (
	public      = routePolicy{Who: byAnyone}
	accountOnly = routePolicy{Who: byUser} // any signed-in account, no business chosen
	deviceOnly  = routePolicy{Who: byDevice, Business: true}
	// devicePush is deviceOnly that also takes a revoked device (issue #72, CORE-04).
	devicePush = routePolicy{Who: byDevice, Business: true, RevokedOK: true}
)

// apiKey is a public API route: a key with the scope, nothing else (docs/specs/public-api.md).
func apiKey(scope string) routePolicy { return routePolicy{Who: byKey, Scope: scope} }

func member(perms ...auth.Permission) routePolicy {
	return routePolicy{Who: byUser, Business: true, AnyOf: perms}
}

// policies is keyed by the mux pattern of the operation: "METHOD /v1/path/{param}".
var policies = map[string]routePolicy{
	// Integrations (docs/specs/public-api.md): the owner's keys and webhooks. Whatever shows a secret once
	// or opens a new road to the data asks for a recent password.
	"GET /v1/integrations/options":                                  member(auth.IntegrationManage),
	"GET /v1/integrations/api-keys":                                 member(auth.IntegrationManage),
	"POST /v1/integrations/api-keys":                                {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.IntegrationManage}, Sensitive: true},
	"POST /v1/integrations/api-keys/{key_id}/revoke":                member(auth.IntegrationManage),
	"GET /v1/integrations/webhooks":                                 member(auth.IntegrationManage),
	"POST /v1/integrations/webhooks":                                {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.IntegrationManage}, Sensitive: true},
	"PATCH /v1/integrations/webhooks/{webhook_id}":                  member(auth.IntegrationManage),
	"POST /v1/integrations/webhooks/{webhook_id}/rotate-secret":     {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.IntegrationManage}, Sensitive: true},
	"POST /v1/integrations/webhooks/{webhook_id}/test":              member(auth.IntegrationManage),
	"GET /v1/integrations/webhooks/{webhook_id}/deliveries":         member(auth.IntegrationManage),
	"POST /v1/integrations/webhook-deliveries/{delivery_id}/resend": member(auth.IntegrationManage),

	// Public API: a third party with an API key; the key's scope is the permission.
	"GET /v1/public-api/products":            apiKey(integrations.ScopeCatalogRead),
	"GET /v1/public-api/orders":              apiKey(integrations.ScopeOrdersRead),
	"GET /v1/public-api/orders/{order_id}":   apiKey(integrations.ScopeOrdersRead),
	"GET /v1/public-api/customers":           apiKey(integrations.ScopeCustomersRead),
	"GET /v1/public-api/stock/levels":        apiKey(integrations.ScopeStockRead),
	"GET /v1/public-api/reports/daily-sales": apiKey(integrations.ScopeReportsRead),

	// Authentication itself.
	"POST /v1/auth/register":        public,
	"POST /v1/auth/otp/request":     public,
	"POST /v1/auth/otp/verify":      public,
	"POST /v1/auth/login":           public,
	"POST /v1/auth/password/forgot": public,
	"POST /v1/auth/password/reset":  public,
	"POST /v1/auth/logout":          accountOnly,
	"GET /v1/auth/session":          accountOnly,
	"POST /v1/auth/reauth":          accountOnly,
	// Account changes of a signed-in person (PAR-19). The password change takes the old password itself; a new
	// phone or email also asks for a recent password entry (checked in the handler: no business is chosen here).
	"POST /v1/auth/password/change":        accountOnly,
	"GET /v1/auth/profile":                 accountOnly,
	"PATCH /v1/auth/profile":               accountOnly,
	"POST /v1/auth/contact/request":        accountOnly,
	"POST /v1/auth/contact/verify":         accountOnly,
	"POST /v1/auth/sessions/revoke-others": accountOnly,

	// Businesses: an account creates and lists its own, so no membership is needed yet.
	"GET /v1/businesses":  accountOnly,
	"POST /v1/businesses": accountOnly,

	// Devices.
	"GET /v1/devices":                member(auth.DeviceManage),
	"GET /v1/outlets":                member(auth.DeviceManage), // the pairing screen picks an outlet from it
	"POST /v1/devices/pairing-codes": member(auth.DeviceManage),
	"POST /v1/devices/enroll":        member(auth.DeviceManage), // the owner's own tablet, first device of an outlet
	"POST /v1/outlets":               member(auth.SettingsManage),
	"PUT /v1/settings/preset":        member(auth.SettingsManage),
	// Quick setup (CORE-37): the owner only. Progress and analytics events; no money moves here.
	"GET /v1/onboarding":           member(auth.SettingsManage),
	"PUT /v1/onboarding":           member(auth.SettingsManage),
	"POST /v1/onboarding/complete": member(auth.SettingsManage),
	"POST /v1/onboarding/events":   member(auth.SettingsManage),
	// Outlets: editing is the owner's; archiving cuts devices off, so it asks for a recent password.
	"PATCH /v1/outlets/{outlet_id}":        member(auth.SettingsManage),
	"POST /v1/outlets/{outlet_id}/archive": {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.SettingsManage}, Sensitive: true},
	"POST /v1/outlets/{outlet_id}/restore": member(auth.SettingsManage),
	// The time zone moves the day boundaries of every report, so this is sensitive like PATCH /settings.
	"PATCH /v1/settings/business":                         {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.SettingsManage}, Sensitive: true},
	"POST /v1/devices/pair":                               public, // the pairing code is the credential; rate limited per address
	"POST /v1/devices/{device_id}/revoke":                 member(auth.DeviceManage),
	"GET /v1/devices/{device_id}/held-mutations":          member(auth.DeviceManage),
	"POST /v1/devices/{device_id}/held-mutations/resolve": member(auth.DeviceManage),
	// "Perlu ditinjau" (US-143): the same right as deciding held mutations.
	"GET /v1/sync/reviews":                        member(auth.DeviceManage),
	"GET /v1/sync/reviews/{mutation_id}":          member(auth.DeviceManage),
	"POST /v1/sync/reviews/{mutation_id}/resolve": member(auth.DeviceManage),

	// Staff: changing roles and permissions is sensitive.
	"GET /v1/staff":  member(auth.StaffManage),
	"POST /v1/staff": {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.StaffManage}, Sensitive: true},
	// Changes role, PIN, status and permissions: sensitive too.
	"PATCH /v1/staff/{staff_id}": {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.StaffManage}, Sensitive: true},

	// Business settings: the owner only (settings.manage). Tablets do not read them here; they get
	// them through sync.
	"GET /v1/settings": member(auth.SettingsManage),
	// Tax rate and receipt settings change money, so a recent password is required (auth-and-roles.md section 2).
	"PATCH /v1/settings": {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.SettingsManage}, Sensitive: true},

	// Audit log (CORE-35): owner and manager, read only. Data export (CORE-36): the owner; asking for
	// one is sensitive, reading its state and downloading the zip within its expiry is not.
	// Support access (US-152): the owner; granting is sensitive.
	"GET /v1/audit-log":                         member(auth.AuditView),
	"GET /v1/exports":                           member(auth.DataExport),
	"POST /v1/exports":                          {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.DataExport}, Sensitive: true},
	"GET /v1/exports/{export_id}":               member(auth.DataExport),
	"GET /v1/exports/{export_id}/download":      member(auth.DataExport),
	"GET /v1/support-access":                    member(auth.SettingsManage),
	"POST /v1/support-access":                   {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.SettingsManage}, Sensitive: true},
	"POST /v1/support-access/{grant_id}/revoke": member(auth.SettingsManage),

	// Payment methods (CORE-18): the owner's settings. Not sensitive: no amount changes with them.
	// Stock (CORE-28, CORE-29): reading for whoever adjusts stock or reads reports; changes need stock.adjust.
	"GET /v1/stock/levels":                          member(auth.StockAdjust, auth.ReportView),
	"GET /v1/stock/movements":                       member(auth.StockAdjust, auth.ReportView),
	"POST /v1/stock/adjustments":                    member(auth.StockAdjust),
	"POST /v1/stock/imports":                        member(auth.StockAdjust),
	"GET /v1/stock/imports/template":                member(auth.StockAdjust),
	"PUT /v1/stock/variants/{variant_id}/min-stock": member(auth.StockAdjust),
	"GET /v1/stock/counts":                          member(auth.StockAdjust),
	"POST /v1/stock/counts":                         member(auth.StockAdjust),
	"GET /v1/stock/counts/{count_id}":               member(auth.StockAdjust),
	"PUT /v1/stock/counts/{count_id}/lines":         member(auth.StockAdjust),
	"POST /v1/stock/counts/{count_id}/finish":       member(auth.StockAdjust),
	"POST /v1/stock/counts/{count_id}/cancel":       member(auth.StockAdjust),
	// Transfers between outlets (PKG-01): reads for whoever transfers or reads reports; writes need stock.transfer.
	"GET /v1/stock/transfers":                             member(auth.StockTransfer, auth.ReportView),
	"POST /v1/stock/transfers":                            member(auth.StockTransfer),
	"GET /v1/stock/transfers/{transfer_id}":               member(auth.StockTransfer, auth.ReportView),
	"PUT /v1/stock/transfers/{transfer_id}/lines":         member(auth.StockTransfer),
	"POST /v1/stock/transfers/{transfer_id}/send":         member(auth.StockTransfer),
	"POST /v1/stock/transfers/{transfer_id}/receive":      member(auth.StockTransfer),
	"POST /v1/stock/transfers/{transfer_id}/send-receive": member(auth.StockTransfer),
	"POST /v1/stock/transfers/{transfer_id}/cancel":       member(auth.StockTransfer),
	// Price per outlet (PKG-01) and the outlet comparison report.
	"GET /v1/products/{product_id}/outlet-prices":                                      member(auth.CatalogManage),
	"PUT /v1/products/{product_id}/variants/{variant_id}/outlet-prices/{outlet_id}":    member(auth.CatalogManage),
	"DELETE /v1/products/{product_id}/variants/{variant_id}/outlet-prices/{outlet_id}": member(auth.CatalogManage),
	"GET /v1/reports/outlet-comparison":                                                member(auth.ReportView),

	// Customers and kasbon (CORE-30, CORE-20). Reads also for report viewers; the limit and the
	// write-off are checked again by the service (receivable.over_limit, receivable.write_off).
	"GET /v1/customers":                            member(auth.CustomerManage, auth.ReportView),
	"POST /v1/customers":                           member(auth.CustomerManage),
	"GET /v1/customers/{customer_id}":              member(auth.CustomerManage, auth.ReportView),
	"PATCH /v1/customers/{customer_id}":            member(auth.CustomerManage),
	"POST /v1/customers/{customer_id}/archive":     member(auth.CustomerManage),
	"POST /v1/customers/{customer_id}/phone/take":  member(auth.CustomerManage),
	"PUT /v1/customers/{customer_id}/address":      member(auth.CustomerManage),
	"POST /v1/customers/{customer_id}/member-card": member(auth.CustomerManage),
	// Excel import and export of customers (PAR-04).
	"POST /v1/customers/imports":                     member(auth.CustomerManage),
	"GET /v1/customers/imports/template":             member(auth.CustomerManage),
	"GET /v1/customers/export":                       member(auth.CustomerManage),
	"GET /v1/receivables":                            member(auth.CustomerManage, auth.ReportView),
	"GET /v1/receivables/{receivable_id}":            member(auth.CustomerManage, auth.ReportView),
	"POST /v1/receivables/{receivable_id}/payments":  member(auth.CustomerManage),
	"POST /v1/receivables/{receivable_id}/write-off": member(auth.ReceivableWriteOff),

	"GET /v1/payment-methods": member(auth.SettingsManage),
	// The owner's manual MDR table (PAR-23): anyone who reads reports sees it, only settings.manage types a rate.
	"GET /v1/payment-mdr":  member(auth.ReportView, auth.SettingsManage),
	"POST /v1/payment-mdr": member(auth.SettingsManage),
	// Names only, for whoever reads transactions, shifts and reports (CORE-18, CORE-34).
	"GET /v1/payment-methods/names":           member(auth.SettingsManage, auth.ReportView, auth.ReportViewOwnShift),
	"POST /v1/payment-methods":                member(auth.SettingsManage),
	"PUT /v1/payment-methods/order":           member(auth.SettingsManage),
	"PATCH /v1/payment-methods/{method_code}": member(auth.SettingsManage),

	// Ready-made discounts (PAR-02): kept by whoever holds discount.manage; the till reads them through sync.
	"GET /v1/discount-presets":                      member(auth.DiscountManage),
	"POST /v1/discount-presets":                     member(auth.DiscountManage),
	"PUT /v1/discount-presets/order":                member(auth.DiscountManage),
	"PATCH /v1/discount-presets/{preset_id}":        member(auth.DiscountManage),
	"POST /v1/discount-presets/{preset_id}/archive": member(auth.DiscountManage),

	// Uploaded images (PAR-01). The upload takes catalog.manage (photo) or settings.manage (logo), and the handler
	// checks the one that fits the kind. Reading is for the admin and the cashier of the owning business; the file
	// id of another business is a plain 404 (RLS). The logo of a public receipt is authenticated by the receipt token.
	"POST /v1/files":                       member(auth.CatalogManage, auth.SettingsManage),
	"GET /v1/files/{file_id}":              {Who: byUser | byDevice, Business: true},
	"GET /v1/files/{file_id}/thumb":        {Who: byUser | byDevice, Business: true},
	"GET /v1/storage/usage":                member(auth.SettingsManage),
	"PUT /v1/settings/logo":                member(auth.SettingsManage),
	"GET /v1/public/receipts/{token}/logo": public,

	// Receipt reviews (PAR-10): the buyer's POST is public (the receipt token is the credential, rate limited); the
	// owner reads with report.view, hides with review.manage and switches the feature with settings.manage.
	"POST /v1/public/receipts/{token}/review": public,
	"GET /v1/reviews":                         member(auth.ReportView),
	"PUT /v1/reviews/settings":                member(auth.SettingsManage),
	"POST /v1/reviews/{review_id}/hide":       member(auth.ReviewManage),

	// Catalog: any member reads (a cashier's tablet reads through sync, the admin web here).
	"GET /v1/products":                                         {Who: byUser | byDevice, Business: true},
	"POST /v1/products":                                        member(auth.CatalogManage),
	"POST /v1/products/imports":                                member(auth.CatalogManage),
	"GET /v1/products/export":                                  member(auth.CatalogManage),
	"POST /v1/products/bulk":                                   member(auth.CatalogManage),
	"GET /v1/products/{product_id}":                            {Who: byUser | byDevice, Business: true},
	"PATCH /v1/products/{product_id}":                          member(auth.CatalogManage),
	"POST /v1/products/{product_id}/variants":                  member(auth.CatalogManage),
	"PATCH /v1/products/{product_id}/variants/{variant_id}":    member(auth.CatalogManage),
	"GET /v1/categories":                                       {Who: byUser | byDevice, Business: true},
	"POST /v1/categories":                                      member(auth.CatalogManage),
	"PATCH /v1/categories/{category_id}":                       member(auth.CatalogManage),
	"GET /v1/products/imports/template":                        member(auth.CatalogManage),
	"PUT /v1/products/{product_id}/modifier-groups":            member(auth.CatalogManage),
	"GET /v1/modifier-groups":                                  {Who: byUser | byDevice, Business: true},
	"GET /v1/modifier-groups/{group_id}":                       {Who: byUser | byDevice, Business: true},
	"POST /v1/modifier-groups":                                 member(auth.CatalogManage),
	"PATCH /v1/modifier-groups/{group_id}":                     member(auth.CatalogManage),
	"POST /v1/modifier-groups/{group_id}/options":              member(auth.CatalogManage),
	"PATCH /v1/modifier-groups/{group_id}/options/{option_id}": member(auth.CatalogManage),

	// Sync and live updates belong to devices.
	// The kiosk syncs too, but core/sync cuts it down to its entities and its one mutation (PKG-02).
	// The stream carries signals only (an entity name), so every role may listen to it.
	"GET /v1/sync/bootstrap": {Who: byDevice, Business: true, DeviceRoles: []string{roleCashier, roleKiosk}},
	"POST /v1/sync/push":     {Who: byDevice, Business: true, RevokedOK: true, DeviceRoles: []string{roleCashier, roleKiosk}},
	"GET /v1/sync/pull":      {Who: byDevice, Business: true, DeviceRoles: []string{roleCashier, roleKiosk}},
	"GET /v1/stream":         {Who: byDevice, Business: true, DeviceRoles: []string{roleCashier, roleCustomerDisplay, roleQueueDisplay, roleKiosk}},

	// Device roles (PKG-02): the cashier publishes what the customer display shows (nothing is stored), a display
	// asks for it again when it starts, and the queue screen reads the board.
	"PUT /v1/display/state":  {Who: byDevice, Business: true, DeviceRoles: []string{roleCashier}},
	"POST /v1/display/hello": {Who: byDevice, Business: true, DeviceRoles: []string{roleCustomerDisplay}},
	"GET /v1/queue":          {Who: byDevice, Business: true, DeviceRoles: []string{roleQueueDisplay, roleCashier}},

	// Open bills: the "sedang dibuka" hold is online only (CORE-14 rule 5).
	"POST /v1/open-orders/{order_id}/claim":   deviceOnly,
	"DELETE /v1/open-orders/{order_id}/claim": deviceOnly,

	// Payments from the till.
	"POST /v1/payment-intents":                      deviceOnly,
	"GET /v1/payment-intents/{intent_id}":           deviceOnly,
	"POST /v1/payment-intents/{intent_id}/cancel":   deviceOnly,
	"POST /v1/payment-intents/{intent_id}/renew-qr": deviceOnly,
	"POST /v1/webhooks/payments/{provider}":         public, // authenticated by the provider's signature in the handler
	// Piti own-keys webhook (CORE-38): authenticated by the signature with the account's own secret.
	"POST /v1/webhooks/payments/piti/{account_id}": public,
	// Piti sub-merchant onboarding and own keys (CORE-38, ADR-0023). Same permission as the route admin; the own-keys
	// calls also need the module payments.piti_own on (checked by the service: 409 module_not_active). Storing or
	// removing a key asks for a recent password.
	"GET /v1/payments/piti/merchant":                 member(auth.SettingsManage),
	"POST /v1/payments/piti/merchant":                member(auth.SettingsManage),
	"POST /v1/payments/piti/merchant/refresh":        member(auth.SettingsManage),
	"GET /v1/payments/piti/merchant/verification":    member(auth.SettingsManage),
	"PATCH /v1/payments/piti/merchant/verification":  member(auth.SettingsManage),
	"POST /v1/payments/piti/merchant/documents":      member(auth.SettingsManage),
	"PUT /v1/payments/piti/merchant/payout-account":  {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.SettingsManage}, Sensitive: true},
	"POST /v1/payments/piti/merchant/submit":         member(auth.SettingsManage),
	"POST /v1/payments/piti/merchant/agreement-link": member(auth.SettingsManage),
	"GET /v1/payments/piti/own":                      member(auth.SettingsManage),
	"POST /v1/payments/piti/own":                     member(auth.SettingsManage),
	"DELETE /v1/payments/piti/own":                   {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.SettingsManage}, Sensitive: true},
	"PUT /v1/payments/piti/own/keys":                 {Who: byUser, Business: true, AnyOf: []auth.Permission{auth.SettingsManage}, Sensitive: true},
	"POST /v1/payments/piti/own/test":                member(auth.SettingsManage),
	// QRIS intents and orphan payments in the admin (CORE-17, US-064): reading is a report;
	// settling an orphan moves money records, so it is the owner's (settings.manage). The mock
	// simulator exists only with PAYMENT_PROVIDER=mock (404 otherwise).
	"GET /v1/payments/intents":                               member(auth.ReportView),
	"GET /v1/payments/orphans":                               member(auth.ReportView),
	"POST /v1/payments/orphans/{intent_id}/link":             member(auth.SettingsManage),
	"POST /v1/payments/orphans/{intent_id}/refunded-outside": member(auth.SettingsManage),
	"POST /v1/payments/mock/simulate":                        member(auth.SettingsManage),
	// Provider routes, settlement import and reconciliation (PKG-03). The settlement screens also need an
	// account that covers every outlet (the handler checks it).
	"GET /v1/payments/routes":                       member(auth.SettingsManage),
	"GET /v1/payments/provider-refunds":             member(auth.SettingsManage),
	"POST /v1/payments/provider-refunds/{id}/retry": member(auth.SettingsManage),
	"PUT /v1/payments/routes/{method_code}":         member(auth.SettingsManage),
	"GET /v1/payments/intents/{intent_id}/attempts": member(auth.ReportView),
	"POST /v1/payments/settlements/import":          member(auth.SettingsManage),
	"POST /v1/payments/settlements/pull":            member(auth.SettingsManage),
	"GET /v1/payments/settlements/batches":          member(auth.ReportView),
	"GET /v1/payments/reconciliation":               member(auth.ReportView),
	"GET /v1/payments/reconciliation/export":        member(auth.ReportView),
	"POST /v1/payments/reconciliation/notes":        member(auth.SettingsManage),
	"GET /v1/payments/settlement-report":            member(auth.ReportView),

	// Modules: every member may see which are on (the home page shows their cards); switching is
	// for module.manage. The tally is a sales report, so report.view.
	"GET /v1/modules":                       {Who: byUser, Business: true},
	"POST /v1/modules/{module_key}/enable":  member(auth.ModuleManage),
	"POST /v1/modules/{module_key}/disable": member(auth.ModuleManage),
	"GET /v1/insights/daily-tally":          member(auth.ReportView),

	// Billing (docs/specs/billing.md): the owner's Langganan screen. The webhook is public and proves itself
	// by the provider signature; the simulator exists only with BILLING_PROVIDER=mock.
	"GET /v1/billing":                                member(auth.BillingManage),
	"POST /v1/billing/plan/trial":                    member(auth.BillingManage),
	"POST /v1/billing/plan/checkout":                 member(auth.BillingManage),
	"POST /v1/billing/modules/{module_key}/checkout": member(auth.BillingManage),
	"GET /v1/billing/invoices":                       member(auth.BillingManage),
	"GET /v1/billing/invoices/{invoice_id}":          member(auth.BillingManage),
	"POST /v1/billing/invoices/{invoice_id}/void":    member(auth.BillingManage),
	"POST /v1/billing/mock/simulate":                 member(auth.BillingManage),
	"POST /v1/webhooks/billing/{provider}":           public, // authenticated by the provider's signature in the handler

	// Module retail.units (PAR-06): the unit setup of a variant is catalog work (catalog.manage); the module being on is
	// checked by the service (409 module_not_active).
	"GET /v1/units/variants":                 member(auth.CatalogManage),
	"GET /v1/units/variants/{variant_id}":    member(auth.CatalogManage),
	"PUT /v1/units/variants/{variant_id}":    member(auth.CatalogManage),
	"DELETE /v1/units/variants/{variant_id}": member(auth.CatalogManage),

	// Module retail.bundles (PAR-17): composing a bundle is catalog work (catalog.manage); the module being on is the
	// service's check.
	"GET /v1/bundles":                 member(auth.CatalogManage),
	"GET /v1/bundles/{product_id}":    member(auth.CatalogManage),
	"PUT /v1/bundles/{product_id}":    member(auth.CatalogManage),
	"DELETE /v1/bundles/{product_id}": member(auth.CatalogManage),

	// Module retail.imei (PAR-20): serialized variants, receiving numbers and the history of a unit are imei.manage; the
	// module being on is checked by the service (409 module_not_active).
	"GET /v1/imei/variants":                        member(auth.ImeiManage),
	"PUT /v1/imei/variants/{variant_id}":           member(auth.ImeiManage),
	"DELETE /v1/imei/variants/{variant_id}":        member(auth.ImeiManage),
	"GET /v1/imei/units":                           member(auth.ImeiManage),
	"POST /v1/imei/units":                          member(auth.ImeiManage),
	"GET /v1/imei/units/{unit_id}":                 member(auth.ImeiManage),
	"POST /v1/imei/units/{unit_id}/actions":        member(auth.ImeiManage),
	"GET /v1/imei/gap":                             member(auth.ImeiManage),
	"POST /v1/imei/imports":                        member(auth.ImeiManage),
	"GET /v1/imei/imports/template":                member(auth.ImeiManage),
	"POST /v1/imei/transfers":                      member(auth.ImeiManage),
	"POST /v1/imei/transfers/{transfer_id}/cancel": member(auth.SettingsManage), // the owner undoes a transfer stuck before the core stock step

	// Module loyalty.promo (MOD-05): the program, tiers, promos and member points are the admin's
	// (loyalty.manage); the module being on is checked by the service (409 module_not_active).
	"GET /v1/loyalty/settings":                      member(auth.LoyaltyManage),
	"PUT /v1/loyalty/settings":                      member(auth.LoyaltyManage),
	"GET /v1/loyalty/tiers":                         member(auth.LoyaltyManage),
	"POST /v1/loyalty/tiers":                        member(auth.LoyaltyManage),
	"PATCH /v1/loyalty/tiers/{tier_id}":             member(auth.LoyaltyManage),
	"GET /v1/loyalty/promos":                        member(auth.LoyaltyManage),
	"POST /v1/loyalty/promos":                       member(auth.LoyaltyManage),
	"PATCH /v1/loyalty/promos/{promo_id}":           member(auth.LoyaltyManage),
	"GET /v1/loyalty/members":                       member(auth.LoyaltyManage),
	"GET /v1/loyalty/members/{customer_id}":         member(auth.LoyaltyManage),
	"POST /v1/loyalty/members/{customer_id}/adjust": member(auth.LoyaltyManage),
	// Advanced loyalty (PAR-12): rules and rewards are the program's (loyalty.manage); bulk points work is its own code.
	"GET /v1/loyalty/point-rules":             member(auth.LoyaltyManage),
	"POST /v1/loyalty/point-rules":            member(auth.LoyaltyManage),
	"PATCH /v1/loyalty/point-rules/{rule_id}": member(auth.LoyaltyManage),
	"GET /v1/loyalty/rewards":                 member(auth.LoyaltyManage),
	"POST /v1/loyalty/rewards":                member(auth.LoyaltyManage),
	"PATCH /v1/loyalty/rewards/{reward_id}":   member(auth.LoyaltyManage),
	"POST /v1/loyalty/promos/import":          member(auth.LoyaltyManage),
	"GET /v1/loyalty/promos/import/template":  member(auth.LoyaltyManage),
	"GET /v1/loyalty/promos/export":           member(auth.LoyaltyManage),
	"POST /v1/loyalty/points/import":          member(auth.LoyaltyPointsBulk),
	"GET /v1/loyalty/points/import/template":  member(auth.LoyaltyPointsBulk),
	"POST /v1/loyalty/points/reset":           member(auth.LoyaltyPointsBulk),
	"POST /v1/loyalty/members/status":         member(auth.LoyaltyPointsBulk),

	// Module fnb.tables (MOD-01): managing the floor plan is tables.manage; reading it also serves the
	// cashiers' own account of the admin phone view.
	"GET /v1/fnb/floor":                      member(auth.TablesManage, auth.TablesMoveOrder),
	"POST /v1/fnb/areas":                     member(auth.TablesManage),
	"PATCH /v1/fnb/areas/{area_id}":          member(auth.TablesManage),
	"POST /v1/fnb/areas/{area_id}/archive":   member(auth.TablesManage),
	"POST /v1/fnb/tables":                    member(auth.TablesManage),
	"PATCH /v1/fnb/tables/{table_id}":        member(auth.TablesManage),
	"POST /v1/fnb/tables/{table_id}/archive": member(auth.TablesManage),
	// Module sales.online_orders (MOD-06): channels, prices and the simulator are online.manage; the report is
	// report.view. The webhook is public: the provider's signature is checked in the service.
	"GET /v1/online/channels":                     member(auth.OnlineManage),
	"POST /v1/online/channels":                    member(auth.OnlineManage),
	"POST /v1/online/channels/defaults":           member(auth.OnlineManage),
	"PATCH /v1/online/channels/{channel_id}":      member(auth.OnlineManage),
	"GET /v1/online/channels/{channel_id}/prices": member(auth.OnlineManage),
	"PUT /v1/online/channels/{channel_id}/prices": member(auth.OnlineManage),
	"GET /v1/online/report":                       member(auth.ReportView),
	"POST /v1/online/mock/simulate":               member(auth.OnlineManage),
	"POST /v1/webhooks/online-orders/{provider}":  public, // authenticated by the provider's signature in the service
	// Module crm.broadcast (MOD-10): campaigns, settings and the simulator are broadcast.manage; recording a
	// customer's consent is broadcast.consent (every staff role). The module being on is the service's.
	"GET /v1/broadcast/settings":                                                     member(auth.BroadcastManage),
	"PUT /v1/broadcast/settings":                                                     member(auth.BroadcastManage),
	"GET /v1/broadcast/summary":                                                      member(auth.BroadcastManage),
	"POST /v1/broadcast/segments/preview":                                            member(auth.BroadcastManage),
	"GET /v1/broadcast/campaigns":                                                    member(auth.BroadcastManage),
	"POST /v1/broadcast/campaigns":                                                   member(auth.BroadcastManage),
	"GET /v1/broadcast/campaigns/{campaign_id}":                                      member(auth.BroadcastManage),
	"POST /v1/broadcast/campaigns/{campaign_id}/send":                                member(auth.BroadcastManage),
	"POST /v1/broadcast/campaigns/{campaign_id}/cancel":                              member(auth.BroadcastManage),
	"GET /v1/broadcast/campaigns/{campaign_id}/recipients":                           member(auth.BroadcastManage),
	"GET /v1/broadcast/campaigns/{campaign_id}/recipients/{recipient_id}":            member(auth.BroadcastManage),
	"POST /v1/broadcast/campaigns/{campaign_id}/recipients/{recipient_id}/mark-sent": member(auth.BroadcastManage),
	"GET /v1/broadcast/customers/{customer_id}/consent":                              member(auth.BroadcastConsent),
	"POST /v1/broadcast/customers/{customer_id}/consent":                             member(auth.BroadcastConsent),
	"POST /v1/broadcast/mock/simulate":                                               member(auth.BroadcastManage),
	"POST /v1/webhooks/broadcast/{provider}":                                         public, // authenticated by the provider's signature in the service
	"GET /v1/public/broadcast/{token}":                                               public, // the signed link of one customer is the proof
	"POST /v1/public/broadcast/{token}":                                              public,
	// Module sales.marketplace (MOD-11): everything is marketplace.manage except the report (report.view). The module
	// being on is the service's; the webhook is proved by the provider's signature.
	"GET /v1/marketplace/shops":                              member(auth.MarketplaceManage),
	"POST /v1/marketplace/shops":                             member(auth.MarketplaceManage),
	"PATCH /v1/marketplace/shops/{shop_id}":                  member(auth.MarketplaceManage),
	"GET /v1/marketplace/shops/{shop_id}/listings":           member(auth.MarketplaceManage),
	"POST /v1/marketplace/shops/{shop_id}/listings":          member(auth.MarketplaceManage),
	"POST /v1/marketplace/shops/{shop_id}/listings/import":   member(auth.MarketplaceManage),
	"POST /v1/marketplace/shops/{shop_id}/listings/auto-map": member(auth.MarketplaceManage),
	"PATCH /v1/marketplace/listings/{listing_id}":            member(auth.MarketplaceManage),
	"PUT /v1/marketplace/listings/{listing_id}/mapping":      member(auth.MarketplaceManage),
	"POST /v1/marketplace/listings/{listing_id}/push":        member(auth.MarketplaceManage),
	"GET /v1/marketplace/listings/{listing_id}/pushes":       member(auth.MarketplaceManage),
	"GET /v1/marketplace/variants":                           member(auth.MarketplaceManage),
	"GET /v1/marketplace/orders":                             member(auth.MarketplaceManage),
	"GET /v1/marketplace/report":                             member(auth.ReportView),
	"POST /v1/marketplace/mock/simulate":                     member(auth.MarketplaceManage),
	"POST /v1/webhooks/marketplace/{provider}":               public, // authenticated by the provider's signature in the service

	// Module sales.storefront (PAR-18). The public pages need no credential (the slug, or the tracking token the buyer's
	// browser made, is the key; rate limited per address, per shop and per token); the admin side is storefront.manage and the
	// courier webhook is authenticated by the provider's signature in the service.
	"GET /v1/public/store/{slug}":                            public,
	"GET /v1/public/store/{slug}/photo/{product_id}":         public,
	"GET /v1/public/store/{slug}/links":                      public,
	"POST /v1/public/store/{slug}/links/{link_id}/click":     public,
	"POST /v1/public/store/{slug}/quote":                     public,
	"POST /v1/public/store/{slug}/orders":                    public,
	"GET /v1/public/store-orders/{token}":                    public,
	"POST /v1/public/store-orders/{token}/simulate-pay":      public,
	"GET /v1/storefront":                                     member(auth.StorefrontManage),
	"PUT /v1/storefront/settings":                            member(auth.StorefrontManage),
	"GET /v1/storefront/products":                            member(auth.StorefrontManage),
	"PUT /v1/storefront/products/{product_id}":               member(auth.StorefrontManage),
	"GET /v1/storefront/rates":                               member(auth.StorefrontManage),
	"POST /v1/storefront/rates":                              member(auth.StorefrontManage),
	"PUT /v1/storefront/rates/{rate_id}":                     member(auth.StorefrontManage),
	"DELETE /v1/storefront/rates/{rate_id}":                  member(auth.StorefrontManage),
	"GET /v1/storefront/orders":                              member(auth.StorefrontManage),
	"GET /v1/storefront/orders/{order_id}":                   member(auth.StorefrontManage),
	"POST /v1/storefront/orders/{order_id}/actions":          member(auth.StorefrontManage),
	"POST /v1/storefront/orders/{order_id}/simulate-courier": member(auth.StorefrontManage),
	"GET /v1/storefront/links":                               member(auth.StorefrontManage),
	"POST /v1/storefront/links":                              member(auth.StorefrontManage),
	"PUT /v1/storefront/links/{link_id}":                     member(auth.StorefrontManage),
	"DELETE /v1/storefront/links/{link_id}":                  member(auth.StorefrontManage),
	"POST /v1/webhooks/shipping/{provider}":                  public,

	// Module fnb.qr_order (MOD-04). The public order page needs no credential (the token in the QR is the
	// key; rate limited per address and per table); the QR sheet and the switch are qrorder.manage.
	"GET /v1/public/qr/{token}":                   public,
	"POST /v1/public/qr/{token}/orders":           public,
	"GET /v1/public/qr/{token}/orders/{order_id}": public,
	"GET /v1/fnb/qr":                              member(auth.QrOrderManage),
	"PUT /v1/fnb/qr/settings":                     member(auth.QrOrderManage),
	"POST /v1/fnb/qr/tables/{table_id}/rotate":    member(auth.QrOrderManage),
	"PUT /v1/fnb/qr/products/{product_id}":        member(auth.QrOrderAvailability),

	// PAR-11: the mock provider's "bayar" button on the guest page (404 unless PAYMENT_PROVIDER=mock with the simulator on).
	"POST /v1/public/qr/{token}/orders/{order_id}/simulate-pay": public,

	// Module fnb.recipes (MOD-03). Reads and movements: recipes.manage or stock.adjust (the cost is
	// shown only to recipes.manage); definitions and recipes: recipes.manage; HPP is profit data.
	"GET /v1/fnb/ingredients":                   member(auth.RecipesManage, auth.StockAdjust),
	"POST /v1/fnb/ingredients":                  member(auth.RecipesManage),
	"PATCH /v1/fnb/ingredients/{ingredient_id}": member(auth.RecipesManage),
	"GET /v1/fnb/ingredient-movements":          member(auth.RecipesManage, auth.StockAdjust),
	"POST /v1/fnb/ingredient-movements":         member(auth.RecipesManage, auth.StockAdjust),
	"GET /v1/fnb/recipes/{variant_id}":          member(auth.RecipesManage),
	"PUT /v1/fnb/recipes/{variant_id}":          member(auth.RecipesManage),
	// Module finance.accounting (MOD-09): reading the books is accounting.view, changing them (accounts,
	// manual entries, backfill) is accounting.manage; the module being on is checked by the service.
	"GET /v1/accounting/settings":                    member(auth.AccountingView),
	"GET /v1/accounting/accounts":                    member(auth.AccountingView),
	"POST /v1/accounting/accounts":                   member(auth.AccountingManage),
	"PATCH /v1/accounting/accounts/{account_id}":     member(auth.AccountingManage),
	"GET /v1/accounting/journal":                     member(auth.AccountingView),
	"POST /v1/accounting/journal":                    member(auth.AccountingManage),
	"POST /v1/accounting/journal/{entry_id}/reverse": member(auth.AccountingManage),
	"GET /v1/accounting/ledger":                      member(auth.AccountingView),
	"GET /v1/accounting/profit-loss":                 member(auth.AccountingView),
	"GET /v1/accounting/balance-sheet":               member(auth.AccountingView),
	"POST /v1/accounting/backfill":                   member(auth.AccountingManage),
	"GET /v1/accounting/export":                      member(auth.AccountingView),
	// External accounting connection (PAR-21): seeing the state is accounting.view, everything that changes it or
	// pushes is accounting.manage (owner). The key never leaves the server.
	"GET /v1/accounting/sync":                         member(auth.AccountingView),
	"PUT /v1/accounting/sync/connection":              member(auth.AccountingManage),
	"DELETE /v1/accounting/sync/connection":           member(auth.AccountingManage),
	"POST /v1/accounting/sync/connection/test":        member(auth.AccountingManage),
	"GET /v1/accounting/sync/mappings":                member(auth.AccountingView),
	"PUT /v1/accounting/sync/mappings":                member(auth.AccountingManage),
	"POST /v1/accounting/sync/simulate":               member(auth.AccountingManage),
	"POST /v1/accounting/sync/push":                   member(auth.AccountingManage),
	"GET /v1/accounting/sync/pushes":                  member(auth.AccountingView),
	"POST /v1/accounting/sync/pushes/retry":           member(auth.AccountingManage),
	"POST /v1/accounting/sync/pushes/{push_id}/retry": member(auth.AccountingManage),
	// Module inventory.purchasing (MOD-07): everything in the admin is purchasing.manage.
	"GET /v1/purchasing/suppliers":                  member(auth.PurchasingManage),
	"POST /v1/purchasing/suppliers":                 member(auth.PurchasingManage),
	"PATCH /v1/purchasing/suppliers/{supplier_id}":  member(auth.PurchasingManage),
	"GET /v1/purchasing/orders":                     member(auth.PurchasingManage),
	"POST /v1/purchasing/orders":                    member(auth.PurchasingManage),
	"GET /v1/purchasing/orders/{order_id}":          member(auth.PurchasingManage),
	"PUT /v1/purchasing/orders/{order_id}":          member(auth.PurchasingManage),
	"POST /v1/purchasing/orders/{order_id}/place":   member(auth.PurchasingManage),
	"POST /v1/purchasing/orders/{order_id}/receive": member(auth.PurchasingManage),
	"POST /v1/purchasing/orders/{order_id}/cancel":  member(auth.PurchasingManage),
	"POST /v1/purchasing/orders/{order_id}/close":   member(auth.PurchasingManage),
	"GET /v1/purchasing/bills":                      member(auth.PurchasingManage),
	"GET /v1/purchasing/bills/{bill_id}":            member(auth.PurchasingManage),
	"POST /v1/purchasing/bills/{bill_id}/payments":  member(auth.PurchasingManage),
	"GET /v1/purchasing/payables/summary":           member(auth.PurchasingManage),
	// PAR-13: returns, credit notes, cost method, supplier import and export, report.
	"GET /v1/purchasing/settings":                    member(auth.PurchasingManage),
	"PUT /v1/purchasing/settings":                    member(auth.PurchasingManage),
	"GET /v1/purchasing/returns":                     member(auth.PurchasingManage),
	"POST /v1/purchasing/returns":                    member(auth.PurchasingManage),
	"GET /v1/purchasing/returns/{return_id}":         member(auth.PurchasingManage),
	"PUT /v1/purchasing/returns/{return_id}":         member(auth.PurchasingManage),
	"POST /v1/purchasing/returns/{return_id}/send":   member(auth.PurchasingManage),
	"POST /v1/purchasing/returns/{return_id}/cancel": member(auth.PurchasingManage),
	"GET /v1/purchasing/credits":                     member(auth.PurchasingManage),
	"POST /v1/purchasing/bills/{bill_id}/credits":    member(auth.PurchasingManage),
	"POST /v1/purchasing/suppliers/imports":          member(auth.PurchasingManage),
	"GET /v1/purchasing/suppliers/imports/template":  member(auth.PurchasingManage),
	"GET /v1/purchasing/suppliers/export":            member(auth.PurchasingManage),
	"GET /v1/purchasing/report":                      member(auth.PurchasingManage),
	"GET /v1/purchasing/report/export":               member(auth.PurchasingManage),
	// PAR-22: invoice from a photo or PDF, read by the mock reader; reviewing never writes stock.
	"GET /v1/purchasing/invoice-scans/config":             member(auth.PurchasingInvoiceAI),
	"GET /v1/purchasing/invoice-scans":                    member(auth.PurchasingInvoiceAI),
	"POST /v1/purchasing/invoice-scans":                   member(auth.PurchasingInvoiceAI),
	"GET /v1/purchasing/invoice-scans/{scan_id}":          member(auth.PurchasingInvoiceAI),
	"PUT /v1/purchasing/invoice-scans/{scan_id}":          member(auth.PurchasingInvoiceAI),
	"GET /v1/purchasing/invoice-scans/{scan_id}/file":     member(auth.PurchasingInvoiceAI),
	"GET /v1/purchasing/invoice-scans/{scan_id}/thumb":    member(auth.PurchasingInvoiceAI),
	"POST /v1/purchasing/invoice-scans/{scan_id}/order":   member(auth.PurchasingInvoiceAI),
	"POST /v1/purchasing/invoice-scans/{scan_id}/discard": member(auth.PurchasingInvoiceAI),
	// Module staff.attendance (MOD-08): everything in the admin is attendance.manage; clocking in and out is a
	// device mutation (staff.attendance.clock), checked against the actor, not a route.
	"GET /v1/staff-attendance/settings":              member(auth.AttendanceManage),
	"PATCH /v1/staff-attendance/settings":            member(auth.AttendanceManage),
	"GET /v1/staff-attendance/schedule":              member(auth.AttendanceManage),
	"PUT /v1/staff-attendance/schedule":              member(auth.AttendanceManage),
	"POST /v1/staff-attendance/schedule/copy":        member(auth.AttendanceManage),
	"GET /v1/staff-attendance/days":                  member(auth.AttendanceManage),
	"POST /v1/staff-attendance/corrections":          member(auth.AttendanceManage),
	"GET /v1/staff-attendance/recap":                 member(auth.AttendanceManage),
	"GET /v1/staff-attendance/recap/export":          member(auth.AttendanceManage),
	"POST /v1/staff-attendance/schedules/bulk":       member(auth.AttendanceManage),
	"GET /v1/staff-attendance/locations":             member(auth.AttendanceManage),
	"PUT /v1/staff-attendance/locations/{outlet_id}": member(auth.AttendanceManage),

	// Module staff.commission (PAR-09): every route is commission.manage; the module being on is the service's check.
	"GET /v1/commission/groups":                               member(auth.CommissionManage),
	"POST /v1/commission/groups":                              member(auth.CommissionManage),
	"GET /v1/commission/groups/{group_id}":                    member(auth.CommissionManage),
	"PUT /v1/commission/groups/{group_id}":                    member(auth.CommissionManage),
	"PUT /v1/commission/groups/{group_id}/rules":              member(auth.CommissionManage),
	"DELETE /v1/commission/groups/{group_id}/rules/{rule_id}": member(auth.CommissionManage),
	"GET /v1/commission/members":                              member(auth.CommissionManage),
	"POST /v1/commission/members":                             member(auth.CommissionManage),
	"PUT /v1/commission/members/{member_id}":                  member(auth.CommissionManage),
	"DELETE /v1/commission/members/{member_id}":               member(auth.CommissionManage),
	"GET /v1/commission/report":                               member(auth.CommissionManage),
	"GET /v1/commission/report/export":                        member(auth.CommissionManage),
	"PUT /v1/commission/groups/{group_id}/tiers":              member(auth.CommissionManage),
	"GET /v1/commission/payable":                              member(auth.CommissionManage),
	"GET /v1/commission/payouts":                              member(auth.CommissionManage),
	"POST /v1/commission/payouts":                             member(auth.CommissionManage),
	// Module retail.price_types (PAR-07): types and prices are catalog.manage, a customer's type is customer.manage;
	// the module being on is the service's check (409 module_not_active).
	"GET /v1/price-types":                         member(auth.CatalogManage),
	"POST /v1/price-types":                        member(auth.CatalogManage),
	"PATCH /v1/price-types/{type_id}":             member(auth.CatalogManage),
	"GET /v1/price-types/prices":                  member(auth.CatalogManage),
	"PUT /v1/price-types/prices":                  member(auth.CatalogManage),
	"GET /v1/price-types/prices/export":           member(auth.CatalogManage),
	"POST /v1/price-types/prices/imports":         member(auth.CatalogManage),
	"GET /v1/price-types/customer-types":          member(auth.CustomerManage),
	"PUT /v1/price-types/customers/{customer_id}": member(auth.CustomerManage),
	"POST /v1/price-types/customers/imports":      member(auth.CustomerManage),
	// Module fnb.kitchen (MOD-02): stations and printers are kitchen.manage; the day's numbers are a report.
	"GET /v1/fnb/kitchen/stations":                member(auth.KitchenManage),
	"POST /v1/fnb/kitchen/stations":               member(auth.KitchenManage),
	"PATCH /v1/fnb/kitchen/stations/{station_id}": member(auth.KitchenManage),
	"GET /v1/fnb/kitchen/summary":                 member(auth.ReportView),
	"GET /v1/fnb/hpp":                             member(auth.ReportViewProfit),

	// Reports: the supervisor sees only the own shift (permission report.view_own_shift).
	"GET /v1/reports/sales-summary": member(auth.ReportView, auth.ReportViewOwnShift),
	// The other standard reports, their export and the owner's phone summary (CORE-31, CORE-32,
	// US-132): report.view, narrowed by the outlet scope in the handler. Gross profit also needs
	// report.view_profit and cash variances shift.view_expected (hidden, not refused).
	// Simple finance (PAR-03, docs/specs/finance.md): reading and the two reports are report.view (profit and
	// cost figures also report.view_profit, hidden not refused); writing is finance.manage.
	"GET /v1/reports/profit-loss":              member(auth.ReportView),
	"GET /v1/reports/stock-value":              member(auth.ReportView),
	"GET /v1/finance/categories":               member(auth.ReportView),
	"POST /v1/finance/categories":              member(auth.FinanceManage),
	"GET /v1/finance/entries":                  member(auth.ReportView),
	"POST /v1/finance/entries":                 member(auth.FinanceManage),
	"GET /v1/finance/entries/export":           member(auth.ReportView),
	"POST /v1/finance/entries/{entry_id}/void": member(auth.FinanceManage),
	"GET /v1/reports/sales-by-product":         member(auth.ReportView),
	"GET /v1/reports/payment-methods":          member(auth.ReportView),
	"GET /v1/reports/mdr":                      member(auth.ReportView),
	"GET /v1/reports/shifts-cashiers":          member(auth.ReportView),
	"GET /v1/reports/receivables":              member(auth.ReportView),
	"GET /v1/reports/customers":                member(auth.ReportView),
	"GET /v1/reports/customers/export":         member(auth.ReportView),
	"GET /v1/reports/owner-summary":            member(auth.ReportView),
	// Extra reports (PAR-08): the same report.view and outlet scope; the two loyalty reports also need the module on.
	"GET /v1/reports/sales-by-category":        member(auth.ReportView),
	"GET /v1/reports/sales-by-category/export": member(auth.ReportView),
	"GET /v1/reports/refunds-voids":            member(auth.ReportView),
	"GET /v1/reports/refunds-voids/export":     member(auth.ReportView),
	"GET /v1/reports/taxes":                    member(auth.ReportView),
	"GET /v1/reports/taxes/export":             member(auth.ReportView),
	"GET /v1/reports/fees":                     member(auth.ReportView),
	"GET /v1/reports/fees/export":              member(auth.ReportView),
	"GET /v1/reports/visitors":                 member(auth.ReportView),
	"GET /v1/reports/visitors/export":          member(auth.ReportView),
	"GET /v1/reports/loyalty-points":           member(auth.ReportView),
	"GET /v1/reports/loyalty-points/export":    member(auth.ReportView),
	"GET /v1/reports/promo-usage":              member(auth.ReportView),
	"GET /v1/reports/promo-usage/export":       member(auth.ReportView),
	"GET /v1/reports/{report}/export":          member(auth.ReportView),
	// Owner views of shifts and transactions (US-093, US-102): report.view sees the business (in its
	// outlet scope), report.view_own_shift only the shifts it opened or closed and their orders. The
	// expected cash goes only to shift.view_expected (checked in the handler).
	"GET /v1/shifts":            member(auth.ReportView, auth.ReportViewOwnShift),
	"GET /v1/shifts/{shift_id}": member(auth.ReportView, auth.ReportViewOwnShift),
	"GET /v1/orders":            member(auth.ReportView, auth.ReportViewOwnShift),
	"GET /v1/orders/{order_id}": member(auth.ReportView, auth.ReportViewOwnShift),

	// Public receipt link: the token in the URL is the credential.
	"GET /v1/public/receipts/{token}": public,
}
