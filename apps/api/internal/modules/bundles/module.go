// Package bundles is the module retail.bundles (PAR-17 "Paket", docs/specs/modules/retail-bundles.md): a product sold
// as a bundle of several variants in fixed quantities at its own price.
//
// The cashier sells a bundle like any product (one line, one price); nothing of the module runs on the device. On
// order.paid the module copies what each bundle line is made of and takes the components from stock; on refund.created
// it gives them back in proportion. The core's own movement is untouched: a bundle's own stock is not tracked.
package bundles

import (
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/bundles/api"
	"pos/api/internal/platform/modules"
)

// Events of the core this module reads (events.md section 3).
const (
	evOrderPaid     = "order.paid"
	evRefundCreated = "refund.created"
)

// SubscriptionName is stored with each delivery: never rename it.
const SubscriptionName = "stock"

// Module is what main registers (cmd/api/modules.go).
func Module(rec stockapi.BundleStockRecorder) modules.Module {
	types := []string{evOrderPaid, evRefundCreated}
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Paket",
			Version:     1,
			Permissions: []string{},
			Subscribes:  types,
			UISlots:     map[string]string{"admin.nav": "BundlesAdmin"},
		},
		// One subscription for both events, so the dispatcher keeps the order of a sale and its refunds.
		Subscriptions: []modules.Subscription{{Name: SubscriptionName, Types: types, Handle: handler(rec)}},
	}
}
