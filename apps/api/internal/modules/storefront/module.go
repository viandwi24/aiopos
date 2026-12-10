// Package storefront is the module sales.storefront (PAR-18 Toko online): a public shop page per business with a catalog of
// chosen products, a cart and a checkout for buyers without an account, payment (QRIS through the existing provider, manual
// transfer the owner confirms, or cash on delivery), delivery (a mock courier with example rates, the owner's own courier
// with a city table, pickup), a link page, and an order list for the owner. A confirmed order becomes an open bill at the
// till, so stock, reports and receipts use the core path. Spec: docs/specs/modules/sales-storefront.md.
package storefront

import (
	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Toko online",
			Version:     1,
			Permissions: []string{api.PermManage, api.PermLink},
			Subscribes:  []string{EventIntentCaptured, EventIntentClosed},
			UISlots: map[string]string{
				"cashier.bill_list": "StorefrontPendingList",
				"admin.nav":         "StorefrontAdmin",
			},
		},
		Subscriptions: []modules.Subscription{
			{Name: "intent_paid", Types: []string{EventIntentCaptured, EventIntentClosed}, Handle: handleIntent},
		},
	}
}
